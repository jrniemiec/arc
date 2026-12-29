package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func loadJSON(t *testing.T, body string) Config {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.jsonc")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestTUIDoubleClickFromConfig(t *testing.T) {
	cfg := loadJSON(t, `{"tui": {"double_click": "250ms"}}`)
	if got := cfg.TUI.DoubleClick.D(); got != 250*time.Millisecond {
		t.Errorf("double_click = %v, want 250ms", got)
	}
}

func TestTUIDefaults(t *testing.T) {
	cfg := loadJSON(t, `{}`)
	if got := cfg.TUI.DoubleClick.D(); got != 400*time.Millisecond {
		t.Errorf("double_click = %v, want the 400ms default", got)
	}
	if got := cfg.TUI.BackgroundTick.D(); got != time.Second {
		t.Errorf("background_tick = %v, want the 1s default", got)
	}
}

func TestTUIBackgroundTickFromConfig(t *testing.T) {
	cfg := loadJSON(t, `{"tui": {"background_tick": "2s"}}`)
	if got := cfg.TUI.BackgroundTick.D(); got != 2*time.Second {
		t.Errorf("background_tick = %v, want 2s", got)
	}
	if got := cfg.TUI.DoubleClick.D(); got != 400*time.Millisecond {
		t.Errorf("double_click = %v, a missing key must keep its default", got)
	}
}
