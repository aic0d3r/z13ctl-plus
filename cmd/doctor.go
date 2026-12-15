package cmd

// doctor.go — "doctor" subcommand: check the installation and print a fix for
// every problem (group, sysfs access, udev rules, boot service, daemon,
// upstream conflict, ryzen_smu, kernel features).

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/user"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/aic0d3r/z13ctl-plus/internal/cli"
	"github.com/dahui/z13ctl/api"

	"github.com/spf13/cobra"
)

var doctorCmd = &cobra.Command{
	Use:   "doctor",
	Short: "Check permissions, services, the daemon and kernel support; print fixes",
	Args:  cobra.NoArgs,
	RunE: func(_ *cobra.Command, _ []string) error {
		failed := runDoctor()
		if failed > 0 {
			return fmt.Errorf("%d problem(s) found", failed)
		}
		fmt.Println("\nEverything looks good.")
		return nil
	},
}

type doctor struct{ failed int }

func (d *doctor) ok(format string, args ...any) {
	fmt.Printf("  ok    "+format+"\n", args...)
}

func (d *doctor) warn(format string, args ...any) {
	fmt.Printf("  warn  "+format+"\n", args...)
}

// fail prints a problem and its fix.
func (d *doctor) fail(fix, format string, args ...any) {
	d.failed++
	fmt.Printf("  FAIL  "+format+"\n", args...)
	fmt.Printf("        fix: %s\n", fix)
}

func runDoctor() int {
	d := &doctor{}
	cfg, saved := loadSetupConfig()

	fmt.Println("Access")
	d.checkGroup(cfg.Group)
	d.checkWritable(cfg)
	if fileExists(rulesPath) || fileExists("/usr/lib/udev/rules.d/99-z13ctl-plus.rules") {
		d.ok("udev rules installed")
	} else {
		d.fail("sudo z13ctl-plus setup", "udev rules are not installed")
	}
	if out, _ := exec.Command("systemctl", "is-enabled", "z13ctl-plus-perms.service").Output(); strings.TrimSpace(string(out)) == "enabled" {
		d.ok("z13ctl-plus-perms.service enabled")
	} else {
		d.fail("sudo z13ctl-plus setup", "z13ctl-plus-perms.service is not enabled; permissions are lost at reboot")
	}
	if !saved {
		d.warn("no %s yet; run 'sudo z13ctl-plus setup' once to save the group", setupConfPath)
	}

	fmt.Println("Daemon")
	state := d.checkDaemon()

	fmt.Println("Hardware support")
	d.checkFeatures(cfg, state)

	return d.failed
}

func (d *doctor) checkGroup(group string) {
	g, err := user.LookupGroup(group)
	if err != nil {
		d.fail("sudo z13ctl-plus setup --group=<existing group>", "access group %q does not exist", group)
		return
	}
	me, err := user.Current()
	if err != nil {
		return
	}
	if me.Uid == "0" {
		d.warn("running as root; run doctor as your normal user to check its access")
		return
	}
	gids, _ := me.GroupIds()
	if !slices.Contains(gids, g.Gid) {
		d.fail(fmt.Sprintf("sudo usermod -aG %s %s, then log out and back in", group, me.Username),
			"user %s is not in group %s", me.Username, group)
		return
	}
	active, _ := os.Getgroups()
	gid, _ := strconv.Atoi(g.Gid)
	if !slices.Contains(active, gid) && os.Getgid() != gid {
		d.fail("log out and back in", "user %s was added to %s but this session predates it", me.Username, group)
		return
	}
	d.ok("user %s is in group %s", me.Username, group)
}

// checkWritable verifies every controlled file carries the intended grant: the
// configured group owns it and the group bits are set. It deliberately does not
// use access(2), which answers "can this process write right now" — always yes
// under sudo — and therefore hides a file the tool needs but setup never
// granted. Verifying ownership and mode instead reports the same problem for
// every user and needs no privileges.
func (d *doctor) checkWritable(cfg setupConfig) {
	g, err := user.LookupGroup(cfg.Group)
	if err != nil {
		// checkGroup already failed on the missing group. Say so here instead of
		// printing a grant count that was never verified.
		d.warn("write access not verified: group %q not found", cfg.Group)
		return
	}
	gid, err := strconv.Atoi(g.Gid)
	if err != nil {
		d.warn("write access not verified: group %q has non-numeric gid %q", cfg.Group, g.Gid)
		return
	}
	var problems []string
	targets := permissionTargets(cfg.Undervolt)
	checked := 0
	for _, t := range targets {
		fi, statErr := os.Stat(t.Path)
		if statErr != nil {
			continue // vanished since the scan, as in setup
		}
		checked++
		if reason := grantDeviation(fi, gid, t.Bits); reason != "" {
			problems = append(problems, t.Path+reason)
		}
	}
	switch {
	case len(problems) > 0:
		shown := problems[:min(len(problems), 5)]
		more := ""
		if len(problems) > len(shown) {
			more = fmt.Sprintf(" (+%d more)", len(problems)-len(shown))
		}
		d.fail("sudo z13ctl-plus setup --perms-only",
			"%d file(s) not granted to %s: %s%s", len(problems), cfg.Group, strings.Join(shown, ", "), more)
	case checked == 0:
		// Nothing on disk to compare: reporting "all 0 files are granted" would
		// read as success on a machine where setup granted nothing.
		d.warn("no controlled files present to check")
	default:
		d.ok("all %d controlled files are granted to %s", checked, cfg.Group)
	}
}

// grantDeviation reports why fi is not granted to gid with mode bits bits, or
// "" when it is. Metadata it cannot read counts as a problem, never as a pass.
func grantDeviation(fi fs.FileInfo, gid int, bits fs.FileMode) string {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return " (owner group unknown)"
	}
	if int(st.Gid) != gid {
		return fmt.Sprintf(" (group %d, want %s)", st.Gid, groupName(gid))
	}
	if fi.Mode().Perm()&bits != bits {
		return fmt.Sprintf(" (missing g+%s)", modeLetters(bits))
	}
	return ""
}

// groupName resolves a gid to a name for diagnostics, falling back to the
// number when the group is unknown.
func groupName(gid int) string {
	if g, err := user.LookupGroupId(strconv.Itoa(gid)); err == nil {
		return g.Name
	}
	return strconv.Itoa(gid)
}

func (d *doctor) checkDaemon() *api.State {
	if cli.UpstreamDaemonRunning() {
		d.fail("systemctl --user disable --now z13ctl.socket z13ctl.service",
			"the upstream z13ctl daemon is running; it fights z13ctl-plus over the hardware")
	}
	handled, state, err := api.SendGetState()
	switch {
	case err != nil:
		d.fail("check 'journalctl --user -u z13ctl-plus'", "daemon unreachable: %v", err)
		return nil
	case !handled:
		d.fail("systemctl --user enable --now z13ctl-plus.socket z13ctl-plus.service",
			"daemon not running; changes apply directly and are not restored after sleep or reboot")
		return nil
	}
	d.ok("daemon running (%s)", api.SocketPath())
	if state.TuningError != "" {
		d.fail("check 'journalctl --user -u z13ctl-plus'; the daemon keeps retrying",
			"saved overrides are not applied: %s", state.TuningError)
	}
	return state
}

func (d *doctor) checkFeatures(cfg setupConfig, state *api.State) {
	feature := func(present bool, name, fix string) {
		if present {
			d.ok("%s", name)
		} else {
			d.warn("%s missing (%s)", name, fix)
		}
	}
	feature(fileExists(cli.FindProfilePath()), "platform_profile", "asus-wmi not loaded?")
	feature(cli.FindFanCurveHwmonPath() != "", "custom fan curves (asus_custom_fan_curve hwmon)", "kernel without asus-wmi fan curve support")
	feature(cli.Unsupported("tdp") == "", "TDP (asus-nb-wmi ppt_*)", "kernel without asus-nb-wmi PPT attributes")
	feature(fileExists(cli.FindPanelOverdrivePath()), "asus-armoury firmware attributes", "Linux 6.19+ or the asus-armoury module")
	feature(fileExists(cli.FindBatteryThresholdPath()), "battery charge limit", "no charge_control_end_threshold")

	switch {
	case !cli.SMUAvailable():
		d.warn("ryzen_smu not loaded; undervolt unavailable (install the amkillam ryzen_smu fork)")
	case !cfg.Undervolt:
		d.warn("ryzen_smu loaded but undervolt access not granted (sudo z13ctl-plus setup --undervolt)")
	case state == nil:
		// The probe writes a Curve Optimizer command, so only the daemon runs it.
		d.warn("ryzen_smu loaded; fork support is checked by the daemon (not running)")
	case state.UndervoltAvailable:
		d.ok("undervolt (ryzen_smu Curve Optimizer works)")
	default:
		d.fail("install the amkillam ryzen_smu fork (the leogx9r fork does not support Strix Halo)",
			"ryzen_smu is loaded but rejects Curve Optimizer commands")
	}
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func init() {
	rootCmd.AddCommand(doctorCmd)
}
