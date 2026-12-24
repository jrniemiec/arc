package tts

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os/exec"
	"strings"
	"time"
)

// LectorOptions configures the lector speech service. See config.TTSLectorConfig.
type LectorOptions struct {
	URL            string // base URL; the endpoint is <URL>/api/tts
	Token          string // bearer token — a password, never logged
	ConnectTimeout time.Duration
	ColdStart      time.Duration // the longest wait for the voice to load
	RetryAfter     time.Duration // skip lector this long after it was unreachable
	NaturalWPM     int           // lector's speaking rate at 1x
	MaxSpeed       float64       // cap on playback speed
	ParagraphPause time.Duration // estimated pause between blocks, for cursor timing
}

// UseLector makes the Player speak through lector, falling back to say(1)
// for any passage lector cannot speak.
func (p *Player) UseLector(o LectorOptions) {
	if o.NaturalWPM <= 0 {
		o.NaturalWPM = 145
	}
	if o.MaxSpeed <= 0 {
		o.MaxSpeed = 1.2
	}
	o.URL = strings.TrimRight(o.URL, "/")
	p.mu.Lock()
	defer p.mu.Unlock()
	p.lector = &o
	p.lectorDown = time.Time{}
}

// defaultAudioCmd plays a WAV stream from stdin.
func defaultAudioCmd(ctx context.Context, speed float64) *exec.Cmd {
	args := []string{"-nodisp", "-autoexit", "-loglevel", "error"}
	if speed != 1 {
		args = append(args, "-af", fmt.Sprintf("atempo=%.3f", speed))
	}
	args = append(args, "-")
	return exec.CommandContext(ctx, "ffplay", args...)
}

// lectorSpeed maps arc's words-per-minute setting to a playback speed for
// lector's voice, within what ffplay's atempo accepts and the cap.
func lectorSpeed(rate int, o LectorOptions) float64 {
	speed := float64(rate) / float64(o.NaturalWPM)
	if speed > o.MaxSpeed {
		speed = o.MaxSpeed
	}
	if speed > 2 {
		speed = 2
	}
	if speed < 0.5 {
		speed = 0.5
	}
	return speed
}

// playLector speaks text through lector. It reports fallback=true when lector
// could not speak the passage and say(1) should, and an error only for a
// passage lector did start.
func (p *Player) playLector(ctx context.Context, sess *session, text string, o LectorOptions, rate int) (fallback bool, err error) {
	if _, err := p.lookPath("ffplay"); err != nil {
		slog.Warn("tts: ffplay not found, using say", "err", err)
		return true, nil
	}
	speed := lectorSpeed(rate, o)

	// Hang protection: connect, load the voice, then the expected duration
	// at this speed, plus a margin.
	words := len(strings.Fields(text)) + 1
	expected := time.Duration(float64(words) / float64(o.NaturalWPM) / speed * float64(time.Minute))
	ctx, cancel := context.WithTimeout(ctx, o.ConnectTimeout+o.ColdStart+expected+10*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.URL+"/api/tts", strings.NewReader(text))
	if err != nil {
		slog.Warn("tts: lector request", "err", err)
		return true, nil
	}
	req.Header.Set("Authorization", "Bearer "+o.Token)
	req.Header.Set("Content-Type", "text/plain; charset=utf-8")

	client := &http.Client{Transport: &http.Transport{
		DialContext:           (&net.Dialer{Timeout: o.ConnectTimeout}).DialContext,
		ResponseHeaderTimeout: o.ColdStart,
	}}
	defer client.CloseIdleConnections()

	start := time.Now()
	slog.Debug("tts: lector request", "url", o.URL, "words", words, "speed", speed)
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil && sess.isStopped() {
			return false, nil
		}
		var opErr *net.OpError
		if errors.As(err, &opErr) && opErr.Op == "dial" {
			p.markLectorDown(o, err)
		} else {
			slog.Warn("tts: lector request failed, using say", "err", err)
		}
		return true, nil
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNoContent: // nothing speakable
		return false, nil
	case http.StatusConflict: // replaced by a newer request before any sound
		return false, nil
	default:
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		slog.Warn("tts: lector refused, using say", "status", resp.StatusCode, "body", strings.TrimSpace(string(msg)))
		return true, nil
	}

	slog.Debug("tts: lector audio", "first_byte_ms", time.Since(start).Milliseconds())
	cmd := p.audioCmd(ctx, speed)
	cmd.Stdin = resp.Body
	err = sess.run(cmd)
	if sess.isStopped() || errors.Is(err, errStopped) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("lector playback: %w", err)
	}
	return false, nil
}

// markLectorDown makes later passages skip lector for RetryAfter, so a
// machine away from home does not wait out the connect timeout on every one.
func (p *Player) markLectorDown(o LectorOptions, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.lectorDown = time.Now().Add(o.RetryAfter)
	slog.Info("tts: lector unreachable, using say", "retry_after", o.RetryAfter, "err", err)
}

func (s *session) isStopped() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stopped
}
