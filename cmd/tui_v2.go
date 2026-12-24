//go:build tuiv2

package cmd

import (
	"errors"
	"fmt"
	"log/slog"

	tea "charm.land/bubbletea/v2"

	"github.com/jrniemiec/arc/config"
	"github.com/jrniemiec/arc/service"
	arctui "github.com/jrniemiec/arc/tui2"
)

// launchTUI runs the bubbletea v2 TUI (package tui2), built as arc2 by make build-v2. Being migrated.
func launchTUI(svc *service.Service, cfg config.Config, cfgPath, themeMode string) error {
	// Tag every log line so arc.log tells the two TUIs apart.
	slog.SetDefault(slog.Default().With("tui", "v2"))

	m := arctui.New(svc, cfg, cfgPath, themeMode)
	cleanup := arctui.SetupTerminal()
	defer cleanup()
	p := tea.NewProgram(m) // alt screen and mouse mode come from Model.View()
	m.SetProgramSend(p.Send)

	final, err := p.Run()
	if fm, ok := final.(arctui.Model); ok {
		fm.Cleanup()
		arctui.CloseChromeWindows(fm.ChromeWindowIDs())
		fm.SaveHistory()
		fm.SaveState()
	}
	if err != nil && !errors.Is(err, tea.ErrInterrupted) {
		return fmt.Errorf("tui: %w", err)
	}
	return nil
}
