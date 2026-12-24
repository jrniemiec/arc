// Package tts provides text-to-speech through macOS say(1) or the lector
// speech service, with hang protection.
//
// Ported from github.com/jrniemiec/c2/core/tts.go and c2/tui/update.go.
// Uses only stdlib — no CGo, no PortAudio, no sherpa-onnx. Lector audio is
// played by ffplay.
package tts

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
)

// ── Text preprocessing (from c2/core/tts.go) ────────────────────────────────

var (
	ttsCodeBlock  = regexp.MustCompile("(?s)```.*?```")
	ttsInlineCode = regexp.MustCompile("`[^`]+`")
	ttsURL        = regexp.MustCompile(`https?://\S+`)
	ttsBullets    = regexp.MustCompile(`(?m)^[\s]*[•●○◦▪▫–—\-\*]+\s*`)
	ttsMDSymbols  = regexp.MustCompile(`[*_#~|>\[\]{}\\]+`)
	ttsBoxDrawing = regexp.MustCompile(`[\x{2500}-\x{257F}\x{2580}-\x{259F}]+`)
	ttsArrows     = regexp.MustCompile(`[\x{2190}-\x{21FF}\x{27F0}-\x{27FF}\x{2900}-\x{297F}\x{1F800}-\x{1F8FF}]+`)
	ttsMathOps    = regexp.MustCompile(`[\x{2200}-\x{22FF}\x{2A00}-\x{2AFF}]+`)
	ttsDingbats   = regexp.MustCompile(`[\x{2700}-\x{27BF}]+`)
	ttsMiscTech   = regexp.MustCompile(`[\x{2300}-\x{23FF}]+`)
	ttsEnclosed   = regexp.MustCompile(`[\x{2460}-\x{24FF}]+`)
	ttsLetterlike = regexp.MustCompile(`[\x{2100}-\x{214F}]+`)
	ttsCombining  = regexp.MustCompile(`[\x{0300}-\x{036F}]+`)
	ttsEmoji      = regexp.MustCompile(`[\x{1F000}-\x{1FFFF}]+`)
	ttsDashRun    = regexp.MustCompile(`[-=~_+]{3,}`)
	ttsMultiSpace = regexp.MustCompile(`[ \t]{2,}`)
	ttsMultiNL    = regexp.MustCompile(`\n{3,}`)
)

// Strip removes markdown and characters that cause say(1) to mispronounce
// or produce unwanted noise.
func Strip(s string) string {
	s = ttsCodeBlock.ReplaceAllString(s, ". ")
	s = ttsInlineCode.ReplaceAllString(s, "")
	s = ttsURL.ReplaceAllString(s, "")
	s = ttsBullets.ReplaceAllString(s, "")
	s = ttsMDSymbols.ReplaceAllString(s, "")
	s = ttsBoxDrawing.ReplaceAllString(s, "")
	s = ttsArrows.ReplaceAllString(s, "")
	s = ttsMathOps.ReplaceAllString(s, "")
	s = ttsDingbats.ReplaceAllString(s, "")
	s = ttsMiscTech.ReplaceAllString(s, "")
	s = ttsEnclosed.ReplaceAllString(s, "")
	s = ttsLetterlike.ReplaceAllString(s, "")
	s = ttsCombining.ReplaceAllString(s, "")
	s = ttsEmoji.ReplaceAllString(s, "")
	s = ttsDashRun.ReplaceAllString(s, "")
	s = ttsMultiSpace.ReplaceAllString(s, " ")
	s = ttsMultiNL.ReplaceAllString(s, "\n\n")

	// Filter lines that are mostly non-alphanumeric (diagrams, table separators).
	lines := strings.Split(s, "\n")
	out := lines[:0]
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			out = append(out, "")
			continue
		}
		total := 0
		alnum := 0
		for _, r := range trimmed {
			total++
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				alnum++
			}
		}
		if alnum*100/total >= 30 {
			out = append(out, line)
		}
	}

	return strings.TrimSpace(strings.Join(out, "\n"))
}

// JoinSoftWraps joins soft-wrapped lines into paragraph blocks suitable for TTS.
// A new block starts on blank lines, lines ending with ?/!, headings, list items,
// and code fences.
func JoinSoftWraps(text string) []string {
	lines := strings.Split(text, "\n")
	var blocks []string
	var current []string

	flush := func() {
		joined := strings.TrimSpace(strings.Join(current, " "))
		if joined != "" {
			blocks = append(blocks, joined)
		}
		current = current[:0]
	}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)

		if trimmed == "" {
			flush()
			continue
		}

		isHeading := strings.HasPrefix(trimmed, "#")
		isList := len(trimmed) > 0 && (trimmed[0] == '-' || trimmed[0] == '*' ||
			(trimmed[0] >= '0' && trimmed[0] <= '9'))
		isCodeFence := strings.HasPrefix(trimmed, "```")

		if isHeading || isCodeFence || isList {
			flush()
			current = append(current, trimmed)
			flush()
			continue
		}

		current = append(current, trimmed)

		last := trimmed[len(trimmed)-1]
		if last == '?' || last == '!' {
			flush()
		}
	}
	flush()
	return blocks
}

// ── Player ──────────────────────────────────────────────────────────────────
//
// The say(1) process management is ported from c2/tui/update.go. A Player
// speaks through say by default; UseLector switches it to the lector service,
// with say as the fallback when lector cannot be reached (see lector.go).

// DoneMsg is sent when TTS playback completes or is interrupted.
type DoneMsg struct {
	Err error
	Gen int // generation counter; ignore if != Player.Gen()
}

// Player manages one passage of speech at a time, with hang protection.
type Player struct {
	mu     sync.Mutex
	active *session // nil when idle
	gen    int
	voice  string
	rate   int

	lector     *LectorOptions
	lectorDown time.Time // skip lector until then (it was unreachable)

	// Command builders; tests replace them.
	sayCmd   func(ctx context.Context, voice string, rate int) *exec.Cmd
	audioCmd func(ctx context.Context, speed float64) *exec.Cmd
	lookPath func(string) (string, error)
}

// NewPlayer creates a say(1) Player with the given voice and rate (words per
// minute). Empty voice uses system default. Rate <= 0 defaults to 200.
func NewPlayer(voice string, rate int) *Player {
	if rate <= 0 {
		rate = 200
	}
	return &Player{
		voice:    voice,
		rate:     rate,
		sayCmd:   defaultSayCmd,
		audioCmd: defaultAudioCmd,
		lookPath: exec.LookPath,
	}
}

func defaultSayCmd(ctx context.Context, voice string, rate int) *exec.Cmd {
	args := []string{"-r", fmt.Sprintf("%d", rate)}
	if voice != "" {
		args = append(args, "-v", voice)
	}
	return exec.CommandContext(ctx, "say", args...)
}

// Gen returns the current generation counter.
func (p *Player) Gen() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.gen
}

// Playing reports whether TTS is currently active. Safe on a nil player.
func (p *Player) Playing() bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.active != nil
}

// Play starts speaking text and returns a function that blocks until
// playback completes, returning a DoneMsg. The caller is responsible for
// running the returned function in a goroutine (or as a tea.Cmd).
//
// Pass the text as written, Markdown included: the say backend strips it,
// and lector uses headings and paragraphs for pauses.
func (p *Player) Play(text string) func() DoneMsg {
	wait, _ := p.PlayStarted(text)
	return wait
}

// PlayStarted is Play that also reports when sound starts: started is closed
// at the first audio (lector answered and the player is running, or say has
// started), or when playback ends without any.
func (p *Player) PlayStarted(text string) (wait func() DoneMsg, started <-chan struct{}) {
	p.mu.Lock()
	p.gen++
	gen := p.gen
	ctx, cancel := context.WithCancel(context.Background())
	startCh := make(chan struct{})
	var once sync.Once
	sess := &session{cancel: cancel, onStart: func() { once.Do(func() { close(startCh) }) }}
	p.active = sess
	voice, rate := p.voice, p.rate
	lector := p.lectorNow()
	p.mu.Unlock()

	return func() DoneMsg {
		defer cancel()
		defer sess.onStart() // never leave a waiter hanging
		var err error
		fallback := true
		if lector != nil {
			fallback, err = p.playLector(ctx, sess, text, *lector, rate)
		}
		if fallback && ctx.Err() == nil {
			err = p.playSay(ctx, sess, Strip(text), voice, rate)
		}
		p.mu.Lock()
		if p.active == sess {
			p.active = nil
		}
		p.mu.Unlock()
		return DoneMsg{Err: err, Gen: gen}
	}, startCh
}

// lectorNow returns a copy of the lector options when the next passage should
// go to lector, or nil. Caller holds p.mu.
func (p *Player) lectorNow() *LectorOptions {
	if p.lector == nil || !time.Now().After(p.lectorDown) {
		return nil
	}
	lc := *p.lector
	return &lc
}

// Stream reports whether the next passage goes to lector. Lector pays a
// start-up delay per request, so callers speak a whole passage in one Play
// rather than block by block.
func (p *Player) Stream() bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.lectorNow() != nil
}

// Offsets estimates when each of texts starts, measured from the first sound,
// if they are spoken in one passage: each takes its word count at the speaking
// rate, plus a pause between blocks. The first offset is always 0.
func (p *Player) Offsets(texts []string) []time.Duration {
	p.mu.Lock()
	wpm := float64(p.rate)
	var pause time.Duration
	if l := p.lectorNow(); l != nil {
		wpm = float64(l.NaturalWPM) * lectorSpeed(p.rate, *l)
		pause = l.ParagraphPause
	}
	p.mu.Unlock()

	out := make([]time.Duration, len(texts))
	var at time.Duration
	for i, t := range texts {
		out[i] = at
		words := len(strings.Fields(Strip(t)))
		at += time.Duration(float64(words)/wpm*float64(time.Minute)) + pause
	}
	return out
}

// playSay speaks stripped text through say(1). A timeout computed from the
// text length guards against say hangs.
func (p *Player) playSay(ctx context.Context, sess *session, text, voice string, rate int) error {
	// Estimate timeout: expected speech duration + 3s grace, minimum 8s.
	words := len([]rune(text))/5 + 1
	secs := words*60/rate + 3
	if secs < 8 {
		secs = 8
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(secs)*time.Second)
	defer cancel()
	cmd := p.sayCmd(ctx, voice, rate)
	cmd.Stdin = strings.NewReader(text)
	return sess.run(cmd)
}

// Stop kills the passage in flight: its request, and the whole process group
// of say or the audio player.
func (p *Player) Stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.active == nil {
		return
	}
	sess := p.active
	p.active = nil
	p.gen++ // invalidate any in-flight DoneMsg
	sess.stop()
}

// SetVoice changes the say(1) voice for future Play calls. Lector has one
// voice and ignores it.
func (p *Player) SetVoice(voice string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.voice = voice
}

// SetRate changes the rate (wpm) for future Play calls.
func (p *Player) SetRate(rate int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if rate <= 0 {
		rate = 200
	}
	p.rate = rate
}

// session is one passage in flight. Stop cancels its context and kills the
// process group of whatever it is running.
type session struct {
	cancel  context.CancelFunc
	onStart func() // called once sound starts; safe to call again
	mu      sync.Mutex
	cmd     *exec.Cmd
	stopped bool
}

var errStopped = errors.New("tts: stopped")

// run starts cmd in its own process group, so killing the group also takes
// say's child synthesis process, and waits for it.
func (s *session) run(cmd *exec.Cmd) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return errStopped
	}
	if err := cmd.Start(); err != nil {
		s.mu.Unlock()
		return err
	}
	s.cmd = cmd
	s.mu.Unlock()
	if s.onStart != nil {
		s.onStart()
	}

	err := cmd.Wait()

	s.mu.Lock()
	s.cmd = nil
	s.mu.Unlock()
	return err
}

func (s *session) stop() {
	s.mu.Lock()
	s.stopped = true
	if s.cmd != nil && s.cmd.Process != nil {
		_ = syscall.Kill(-s.cmd.Process.Pid, syscall.SIGKILL)
	}
	s.mu.Unlock()
	s.cancel()
}
