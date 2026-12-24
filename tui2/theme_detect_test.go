package tui2

import (
	"image/color"
	"testing"

	tea "charm.land/bubbletea/v2"
)

var (
	whiteBg = tea.BackgroundColorMsg{Color: color.RGBA{0xff, 0xff, 0xff, 0xff}}
	blackBg = tea.BackgroundColorMsg{Color: color.RGBA{0x10, 0x10, 0x10, 0xff}}
)

func update(m Model, msg tea.Msg) (Model, tea.Cmd) {
	nm, cmd := m.Update(msg)
	return nm.(Model), cmd
}

func TestAutoThemeFollowsTerminalBackground(t *testing.T) {
	t.Cleanup(func() { ApplyTheme("dark") })
	m := Model{themeMode: "auto"}

	update(m, whiteBg)
	if ActiveThemeName != "light" {
		t.Errorf("white background: theme = %s, want light", ActiveThemeName)
	}
	update(m, blackBg)
	if ActiveThemeName != "dark" {
		t.Errorf("black background: theme = %s, want dark", ActiveThemeName)
	}
}

// An explicit choice must survive a background reply that was already in flight.
func TestExplicitThemeIgnoresBackgroundReply(t *testing.T) {
	t.Cleanup(func() { ApplyTheme("dark") })
	ApplyTheme("dark")
	update(Model{themeMode: "dark"}, whiteBg)
	if ActiveThemeName != "dark" {
		t.Errorf("theme = %s after white-background reply, want dark (explicit)", ActiveThemeName)
	}
}

func TestInitRequestsBackgroundOnlyWhenAuto(t *testing.T) {
	for mode, want := range map[string]bool{"auto": true, "": true, "light": false, "dark": false} {
		if got := (Model{themeMode: mode}).themeInitCmd() != nil; got != want {
			t.Errorf("mode %q: requests background = %v, want %v", mode, got, want)
		}
	}
}

// /theme auto asks the terminal again and reports what it answered.
func TestThemeAutoCommandRequestsAndReports(t *testing.T) {
	t.Cleanup(func() { ApplyTheme("dark") })
	m := Model{themeMode: "dark"}
	if cmd := m.cmdTheme("auto"); cmd == nil {
		t.Fatal("/theme auto returned no command")
	}
	m, _ = update(m, whiteBg)
	if m.statusMsg != "theme → light" {
		t.Errorf("status = %q, want %q", m.statusMsg, "theme → light")
	}
}
