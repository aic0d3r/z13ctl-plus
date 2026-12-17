package cmd

// setup_test.go — the shipped contrib files must match what `setup` generates
// for the default group; otherwise packages and `setup` grant different access.

import (
	"io"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/aic0d3r/z13ctl-plus/internal/cli"
)

// effectiveLines drops comments and blank lines so only behaviour is compared.
func effectiveLines(s string) []string {
	var lines []string
	for _, line := range strings.Split(s, "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			lines = append(lines, line)
		}
	}
	return lines
}

func TestSetupConfigRoundTrip(t *testing.T) {
	setupConfPath = t.TempDir() + "/z13ctl-plus/setup.conf"
	want := setupConfig{Group: "z13", Undervolt: true}
	if err := saveSetupConfig(want); err != nil {
		t.Fatal(err)
	}
	if got, saved := loadSetupConfig(); !saved || got != want {
		t.Fatalf("loadSetupConfig() = %+v, saved %t; want %+v", got, saved, want)
	}
}

func TestContribMatchesGeneratedSetupFiles(t *testing.T) {
	for _, tc := range []struct {
		name, path, generated string
	}{
		{"udev rules", "../contrib/udev/99-z13ctl-plus.rules", buildRulesContent("users", packagedBinary)},
		{"perms service", "../contrib/systemd/system/z13ctl-plus-perms.service", buildServiceContent(packagedBinary)},
	} {
		data, err := os.ReadFile(tc.path)
		if err != nil {
			t.Fatal(err)
		}
		got, want := effectiveLines(string(data)), effectiveLines(tc.generated)
		if len(got) != len(want) {
			t.Errorf("%s: %d effective lines in contrib, %d generated", tc.name, len(got), len(want))
			continue
		}
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("%s line %d differs:\n contrib:   %s\n generated: %s", tc.name, i+1, got[i], want[i])
			}
		}
	}
}

// --- platform_profile permission regression tests -----------------------------
//
// They reproduce the reported machine: no /sys/class/platform-profile/*/profile
// device, only the ACPI aggregate attribute at 0644 root:root. cli.SetProfile
// falls back to that path, so it has to be in permissionTargets() or setup,
// the boot service and doctor all silently skip it.

// fakeSysfs redirects both sysfs roots into a temp dir: permissionTargets()
// scans sysfsRoot, and cli's own discovery (camera) goes through
// cli.UseSysfsRoots. Nothing a test does can reach the real /sys.
func fakeSysfs(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	restoreCLI := cli.UseSysfsRoots(root)
	t.Cleanup(restoreCLI)
	old := sysfsRoot
	sysfsRoot = root
	t.Cleanup(func() { sysfsRoot = old })
	return root
}

// memberGroup returns the primary group of the test process. chgrp to it is
// allowed without privileges, so the apply test runs unskipped in CI.
func memberGroup(t *testing.T) (name string, gid int) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("sysfs group ownership is Linux-specific")
	}
	u, err := user.Current()
	if err != nil {
		t.Skipf("no current user: %v", err)
	}
	g, err := user.LookupGroupId(u.Gid)
	if err != nil {
		t.Skipf("cannot resolve primary group %s: %v", u.Gid, err)
	}
	primaryGID, _ := strconv.Atoi(g.Gid)
	return g.Name, primaryGID
}

// acpiProfileFile creates <root>/sys/firmware/acpi/platform_profile with the
// permissions the kernel gives it (0644) and returns its path.
func acpiProfileFile(t *testing.T, root string) string {
	t.Helper()
	dir := filepath.Join(root, "sys", "firmware", "acpi")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "platform_profile")
	if err := os.WriteFile(path, []byte("balanced\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestPermissionTargetsIncludeACPIProfileFallback(t *testing.T) {
	root := fakeSysfs(t)
	path := acpiProfileFile(t, root)

	for _, target := range permissionTargets(false) {
		if target.Path == path {
			return // granted; the bug was this target being absent
		}
	}
	t.Errorf("permissionTargets() omits %s, the path cli.FindProfilePath() returns "+
		"when no platform-profile class device exists; nothing then ever chgrps it", path)
}

// TestPermissionTargetsIncludeClassDeviceProfiles is the other half of the
// hardware matrix: kernels with the per-driver platform-profile class expose
// /sys/class/platform-profile/<dev>/profile instead, and that glob must keep
// working alongside the ACPI aggregate.
func TestPermissionTargetsIncludeClassDeviceProfiles(t *testing.T) {
	root := fakeSysfs(t)
	dir := filepath.Join(root, "sys", "class", "platform-profile", "asus-wmi")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	profile := filepath.Join(dir, "profile")
	if err := os.WriteFile(profile, []byte("balanced\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, target := range permissionTargets(false) {
		if target.Path == profile {
			return
		}
	}
	t.Errorf("permissionTargets() omits the class device profile %s", profile)
}

func TestApplySysfsPermsGrantsGroupWriteToACPIProfile(t *testing.T) {
	group, gid := memberGroup(t)
	root := fakeSysfs(t)
	path := acpiProfileFile(t, root)

	if err := applySysfsPerms(group, false, false); err != nil {
		t.Fatalf("applySysfsPerms(%q): %v", group, err)
	}

	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		t.Skipf("platform for Stat_t unavailable: %T", fi.Sys())
	}
	if int(st.Gid) != gid {
		t.Errorf("group = %d, want %d (%s)", st.Gid, gid, group)
	}
	if perm := fi.Mode().Perm(); perm&0o020 == 0 {
		t.Errorf("mode = %v, want group-write (g+w) set", perm)
	}
}

// TestApplySysfsPermsDryRunListsACPIProfile pins the user-visible symptom:
// "z13ctl-plus --dry-run setup" must preview the grant, otherwise the omission
// stays invisible to anyone diagnosing the problem.
func TestApplySysfsPermsDryRunListsACPIProfile(t *testing.T) {
	group, _ := memberGroup(t)
	root := fakeSysfs(t)
	path := acpiProfileFile(t, root)

	out := captureStdout(t, func() {
		if err := applySysfsPerms(group, false, true); err != nil {
			t.Errorf("dry run: %v", err)
		}
	})
	want := "chgrp " + group + " " + path + " && chmod g+w " + path
	if !strings.Contains(out, want) {
		t.Errorf("dry run output = %q,\nwant it to contain %q", out, want)
	}
}

// TestGrantDeviation covers both ways a file can fail the intended grant; the
// group mismatch needs a chgrp only root may perform, so it is checked here
// rather than end to end.
func TestGrantDeviation(t *testing.T) {
	const gid, other = 100, 101
	for _, tc := range []struct {
		name string
		info fs.FileInfo
		bits fs.FileMode
		want string
	}{
		{name: "granted", info: fakeStatInfo{perm: 0o660, gid: gid}, bits: 0o020},
		{name: "missing group-write", info: fakeStatInfo{perm: 0o644, gid: gid}, bits: 0o020, want: "(missing g+w)"},
		{name: "wrong group", info: fakeStatInfo{perm: 0o660, gid: other}, bits: 0o020, want: "(group 101"},
		{name: "missing group rw", info: fakeStatInfo{perm: 0o644, gid: gid}, bits: 0o060, want: "(missing g+rw)"},
		{name: "unreadable metadata", info: nonStatInfo{}, bits: 0o020, want: "(owner group unknown)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := grantDeviation(tc.info, gid, tc.bits); !strings.Contains(got, tc.want) {
				t.Errorf("grantDeviation() = %q, want it to contain %q", got, tc.want)
			}
		})
	}
}

// fakeStatInfo is a minimal fs.FileInfo whose Sys() is a *syscall.Stat_t.
type fakeStatInfo struct {
	perm fs.FileMode
	gid  int
}

// nonStatInfo stands in for a platform or file whose metadata cannot be read.
type nonStatInfo struct{ fakeStatInfo }

func (nonStatInfo) Sys() any { return "not a syscall.Stat_t" }

func (f fakeStatInfo) Name() string       { return "platform_profile" }
func (f fakeStatInfo) Size() int64        { return 0 }
func (f fakeStatInfo) Mode() fs.FileMode  { return f.perm }
func (f fakeStatInfo) ModTime() time.Time { return time.Time{} }
func (f fakeStatInfo) IsDir() bool        { return false }
func (f fakeStatInfo) Sys() any           { return &syscall.Stat_t{Gid: uint32(f.gid)} }

func TestDoctorReportsUngrantedProfileFile(t *testing.T) {
	group, _ := memberGroup(t)
	root := fakeSysfs(t)
	path := acpiProfileFile(t, root)
	cfg := setupConfig{Group: group}

	out := captureStdout(t, func() {
		d := &doctor{}
		d.checkWritable(cfg)
		if d.failed != 1 {
			t.Errorf("failed = %d, want 1 for a 0644 root-owned attribute", d.failed)
		}
	})
	if !strings.Contains(out, filepath.Base(path)) || !strings.Contains(out, "missing g+w") {
		t.Errorf("doctor output = %q, want the path and the missing g+w reason", out)
	}

	// After setup grants it, doctor must agree.
	if err := applySysfsPerms(group, false, false); err != nil {
		t.Fatal(err)
	}
	out = captureStdout(t, func() {
		d := &doctor{}
		d.checkWritable(cfg)
		if d.failed != 0 {
			t.Errorf("failed = %d after setup, want 0", d.failed)
		}
	})
	if !strings.Contains(out, "ok") {
		t.Errorf("doctor output = %q, want an ok line", out)
	}
}

// A group that does not exist must not produce a grant claim: checkGroup fails
// on it, and checkWritable has to stay silent about "granted" rather than print
// a count it never verified.
func TestDoctorWithoutGroupMakesNoGrantClaim(t *testing.T) {
	fakeSysfs(t)
	out := captureStdout(t, func() {
		d := &doctor{}
		d.checkWritable(setupConfig{Group: "z13ctl-no-such-group"})
		if d.failed != 0 {
			t.Errorf("failed = %d, want 0 (checkGroup reports the missing group)", d.failed)
		}
	})
	if strings.Contains(out, "granted to") {
		t.Errorf("doctor output = %q, must not claim files are granted when the group is missing", out)
	}
	if !strings.Contains(out, "not verified") {
		t.Errorf("doctor output = %q, want a 'not verified' warning", out)
	}
}

// A target that vanishes between the scan and the check is skipped, not counted
// as granted and not panicked on.
func TestDoctorSkipsVanishedTargets(t *testing.T) {
	root := fakeSysfs(t)
	path := acpiProfileFile(t, root)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	group, _ := memberGroup(t)
	out := captureStdout(t, func() {
		d := &doctor{}
		d.checkWritable(setupConfig{Group: group})
		if d.failed != 0 {
			t.Errorf("failed = %d, want 0 for an absent target", d.failed)
		}
	})
	if !strings.Contains(out, "no controlled files present") {
		t.Errorf("doctor output = %q, want a warning instead of a success line", out)
	}
}

func captureStdout(t *testing.T, f func()) string {
	t.Helper()
	orig := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	f()
	_ = w.Close()
	os.Stdout = orig
	data, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	_ = r.Close()
	return string(data)
}
