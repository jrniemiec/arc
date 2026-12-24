//go:build !tuiv2

package cmd

import (
	"errors"
	"fmt"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/jrniemiec/arc/config"
	"github.com/jrniemiec/arc/service"
	arctui "github.com/jrniemiec/arc/tui"
)

// launchTUI runs the bubbletea v1 TUI — the shipping arc binary.
func launchTUI(svc *service.Service, cfg config.Config, cfgPath, themeMode string) error {
	m := arctui.New(svc, cfg, cfgPath, themeMode)
	cleanup := arctui.SetupTerminal()
	defer cleanup()
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion())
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
