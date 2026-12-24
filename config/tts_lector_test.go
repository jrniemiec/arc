package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The token lives in config.local.jsonc and the rest in the shared
// config.jsonc; both must reach the loaded config.
func TestTTSLectorMergesSharedAndLocal(t *testing.T) {
	dir := t.TempDir()
	main := filepath.Join(dir, "config.jsonc")
	local := filepath.Join(dir, "config.local.jsonc")
	if err := os.WriteFile(main, []byte(`{
  "tts_backend": "lector",
  "tts_rate": 160,
  "tts_lector": {"url": "http://mini:8086", "connect_timeout": "2s", "natural_wpm": 150}
}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(local, []byte(`{"tts_lector": {"token": "tok"}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(main)
	if err != nil {
		t.Fatal(err)
	}
	l := cfg.TTSLector
	if cfg.TTSBackend != "lector" || cfg.TTSRate != 160 {
		t.Errorf("backend=%q rate=%d", cfg.TTSBackend, cfg.TTSRate)
	}
	if l.URL != "http://mini:8086" || l.Token != "tok" {
		t.Errorf("url=%q token set=%v", l.URL, l.Token != "")
	}
	if l.ConnectTimeout.D() != 2*time.Second || l.NaturalWPM != 150 {
		t.Errorf("connect_timeout=%v natural_wpm=%d", l.ConnectTimeout.D(), l.NaturalWPM)
	}
	// Unset keys keep their defaults rather than becoming zero.
	if l.ColdStart.D() != 8*time.Second || l.RetryAfter.D() != time.Minute || l.MaxSpeed != 1.2 {
		t.Errorf("defaults lost: cold_start=%v retry_after=%v max_speed=%v", l.ColdStart.D(), l.RetryAfter.D(), l.MaxSpeed)
	}
}
