package cli

import (
	"fmt"
	"strings"
	"testing"
)

func TestSupportedRefreshRates(t *testing.T) {
	t.Parallel()
	got := SupportedRefreshRates()
	want := []int{60, 180}
	if len(got) != len(want) {
		t.Fatalf("SupportedRefreshRates() = %v, want %v", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Errorf("SupportedRefreshRates()[%d] = %d, want %d", i, got[i], want[i])
		}
	}
}

// kscreenJSON builds `kscreen-doctor -j` output from output objects.
func kscreenJSON(outputs ...string) string {
	return `{"outputs":[` + strings.Join(outputs, ",") + `],"screen":{}}`
}

// kscreenOut is one output whose modes are 52 = 180 Hz and 53 = 60 Hz.
func kscreenOut(name string, enabled bool, current string, scale float64, rotation int) string {
	return fmt.Sprintf(`{"name":%q,"enabled":%t,"connected":true,"currentModeId":%q,"scale":%g,"rotation":%d,`+
		`"modes":[{"id":"52","name":"2560x1600@180","refreshRate":179.99},{"id":"53","name":"2560x1600@60","refreshRate":60.00}]}`,
		name, enabled, current, scale, rotation)
}

func TestParseInternalDisplay(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		out  string
		want InternalDisplayState
		ok   bool
	}{
		{"180 Hz", kscreenJSON(kscreenOut("eDP-1", true, "52", 1.5, 2)), InternalDisplayState{true, 180, 1.5, "left"}, true},
		{"60 Hz", kscreenJSON(kscreenOut("eDP-1", true, "53", 1.75, 1)), InternalDisplayState{true, 60, 1.75, "none"}, true},
		{"no current mode", kscreenJSON(kscreenOut("eDP-1", true, "", 1, 8)), InternalDisplayState{true, 0, 1, "right"}, true},
		{"picks eDP-1 only", kscreenJSON(kscreenOut("HDMI-A-1", true, "53", 1, 1), kscreenOut("eDP-1", false, "52", 2, 4)),
			InternalDisplayState{false, 180, 2, "inverted"}, true},
		{"no eDP-1", kscreenJSON(kscreenOut("HDMI-A-1", true, "53", 1, 1)), InternalDisplayState{}, false},
		{"empty", "", InternalDisplayState{}, false},
		{"not JSON", "Output: 1 eDP-1 abc\n", InternalDisplayState{}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, ok := parseInternalDisplay([]byte(tc.out))
			if got != tc.want || ok != tc.ok {
				t.Errorf("parseInternalDisplay() = %+v, %t; want %+v, %t", got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestApplyInternalDisplayUnsupported(t *testing.T) {
	t.Parallel()
	err := ApplyInternalDisplay(0, "", 144)
	if err == nil {
		t.Fatal("ApplyInternalDisplay(144 Hz) = nil, want error")
	}
}

func TestRefreshModeQuery(t *testing.T) {
	t.Parallel()
	mode := func(id string, w, h int, hz float64) string {
		return fmt.Sprintf(`{"id":%q,"refreshRate":%g,"size":{"width":%d,"height":%d}}`, id, hz, w, h)
	}
	panel := func(current string, modes ...string) string {
		return kscreenJSON(`{"name":"eDP-1","enabled":true,"currentModeId":"` + current + `","scale":1.5,"rotation":1,"modes":[` + strings.Join(modes, ",") + `]}`)
	}
	modes := []string{
		mode("52", 2560, 1600, 180), mode("53", 2560, 1600, 60),
		mode("54", 1920, 1200, 180), mode("68", 1920, 1200, 59.88), // rounds to the "@60" name
		mode("77", 1280, 720, 59.85),
	}
	cases := []struct {
		name string
		out  string
		hz   int
		want string
	}{
		{"keeps 1200p going to 60", panel("54", modes...), 60, "1920x1200@60"},
		{"keeps 1200p going to 180", panel("68", modes...), 180, "1920x1200@180"},
		{"keeps native", panel("53", modes...), 180, "2560x1600@180"},
		{"no mode at that rate falls back to native", panel("77", modes...), 180, "2560x1600@180"},
		{"no sizes falls back to native", kscreenOut("eDP-1", true, "52", 1.5, 1), 60, "2560x1600@60"},
		{"no eDP-1", kscreenOut("HDMI-A-1", true, "53", 1, 1), 60, "2560x1600@60"},
		{"unreadable", "", 60, "2560x1600@60"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := refreshModeQuery([]byte(tc.out), tc.hz); got != tc.want {
				t.Errorf("refreshModeQuery(%d Hz) = %q, want %q", tc.hz, got, tc.want)
			}
		})
	}
}

func TestSummarizeDisplays(t *testing.T) {
	t.Parallel()
	var (
		panelOn  = kscreenOut("eDP-1", true, "52", 1.5, 1)
		panelOff = kscreenOut("eDP-1", false, "52", 1.5, 1) // keeps its mode while disabled
		extOn    = kscreenOut("DP-8", true, "53", 1, 1)
		extOff   = kscreenOut("HDMI-A-1", false, "53", 1, 1)
	)
	cases := []struct {
		name    string
		outputs []string
		want    DisplaySummary
	}{
		{"built-in only", []string{panelOn}, DisplaySummary{Refresh: 180}},
		{"docked, panel off", []string{extOn, panelOff}, DisplaySummary{PanelOff: true, External: true}},
		{"second screen", []string{extOn, panelOn}, DisplaySummary{Refresh: 180, External: true}},
		{"two externals, one disabled", []string{extOff, extOn, panelOff}, DisplaySummary{PanelOff: true, External: true}},
		{"external connected but disabled", []string{extOff, panelOn}, DisplaySummary{Refresh: 180}},
		{"no eDP-1", []string{extOn}, DisplaySummary{External: true}},
		{"no outputs", nil, DisplaySummary{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := summarizeDisplays([]byte(kscreenJSON(tc.outputs...))); got != tc.want {
				t.Fatalf("summarizeDisplays() = %+v, want %+v", got, tc.want)
			}
		})
	}
	if got := summarizeDisplays(nil); got != (DisplaySummary{}) {
		t.Errorf("failed read = %+v, want zero", got)
	}
}
