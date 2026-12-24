package tts

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// testPlayer is a lector Player whose say and audio player are stand-ins:
// say records that it ran, the audio player drains stdin to a recorder.
type testPlayer struct {
	*Player
	says  atomic.Int32
	mu    sync.Mutex
	heard []string
}

func newTestPlayer(t *testing.T, url string) *testPlayer {
	t.Helper()
	tp := &testPlayer{Player: NewPlayer("", 200)}
	tp.sayCmd = func(ctx context.Context, _ string, _ int) *exec.Cmd {
		tp.says.Add(1)
		return exec.CommandContext(ctx, "true")
	}
	tp.audioCmd = func(ctx context.Context, _ float64) *exec.Cmd {
		return exec.CommandContext(ctx, "cat")
	}
	tp.lookPath = func(string) (string, error) { return "/usr/bin/true", nil }
	tp.UseLector(LectorOptions{
		URL:            url,
		Token:          "secret",
		ConnectTimeout: 500 * time.Millisecond,
		ColdStart:      2 * time.Second,
		RetryAfter:     time.Minute,
	})
	return tp
}

func lectorServer(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return srv
}

func TestLectorPlaysAudioAndSendsRawTextWithToken(t *testing.T) {
	var gotAuth, gotBody string
	srv := lectorServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/tts" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		gotAuth = r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		_, _ = w.Write([]byte("RIFF....WAVE"))
	})
	tp := newTestPlayer(t, srv.URL+"/")

	done := tp.Play("# Heading\n\nSome **bold** text.")()
	if done.Err != nil {
		t.Fatalf("Play: %v", done.Err)
	}
	if gotAuth != "Bearer secret" {
		t.Errorf("Authorization = %q", gotAuth)
	}
	if gotBody != "# Heading\n\nSome **bold** text." {
		t.Errorf("lector should get the raw text, got %q", gotBody)
	}
	if n := tp.says.Load(); n != 0 {
		t.Errorf("say ran %d times, want 0", n)
	}
	if tp.Playing() {
		t.Error("still playing after done")
	}
}

func TestLectorNoContentIsDone(t *testing.T) {
	srv := lectorServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	tp := newTestPlayer(t, srv.URL)
	if done := tp.Play("```\ncode only\n```")(); done.Err != nil {
		t.Fatalf("Play: %v", done.Err)
	}
	if n := tp.says.Load(); n != 0 {
		t.Errorf("say ran %d times on 204, want 0", n)
	}
}

func TestLectorRefusalFallsBackToSay(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusInternalServerError, http.StatusServiceUnavailable} {
		srv := lectorServer(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"error":"voice failed"}`))
		})
		tp := newTestPlayer(t, srv.URL)
		if done := tp.Play("hello")(); done.Err != nil {
			t.Fatalf("status %d: Play: %v", status, done.Err)
		}
		if n := tp.says.Load(); n != 1 {
			t.Errorf("status %d: say ran %d times, want 1", status, n)
		}
		// A refusal is not unreachability: the next passage tries lector again.
		tp.Play("again")()
		if n := tp.says.Load(); n != 2 {
			t.Errorf("status %d: second passage, say ran %d times total, want 2", status, n)
		}
	}
}

func TestLectorUnreachableFallsBackAndIsSkippedForAWhile(t *testing.T) {
	// A port with nothing listening.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()

	tp := newTestPlayer(t, "http://"+addr)
	var dials atomic.Int32
	tp.Play("one")()
	if n := tp.says.Load(); n != 1 {
		t.Fatalf("say ran %d times, want 1", n)
	}

	// Within RetryAfter, lector is not tried at all: point it at a server that
	// counts requests and check it gets none.
	srv := lectorServer(t, func(w http.ResponseWriter, r *http.Request) {
		dials.Add(1)
		_, _ = w.Write([]byte("audio"))
	})
	tp.lector.URL = srv.URL
	tp.Play("two")()
	if dials.Load() != 0 {
		t.Error("lector was tried within retry_after")
	}
	if n := tp.says.Load(); n != 2 {
		t.Errorf("say ran %d times, want 2", n)
	}

	// After it, lector is used again.
	tp.lectorDown = time.Now().Add(-time.Second)
	tp.Play("three")()
	if dials.Load() != 1 {
		t.Errorf("lector requests = %d after retry_after, want 1", dials.Load())
	}
}

func TestLectorMissingFFplayFallsBack(t *testing.T) {
	srv := lectorServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("lector should not be called without ffplay")
	})
	tp := newTestPlayer(t, srv.URL)
	tp.lookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	tp.Play("hello")()
	if n := tp.says.Load(); n != 1 {
		t.Errorf("say ran %d times, want 1", n)
	}
}

func TestLectorStopEndsStreamWithoutFallback(t *testing.T) {
	clientGone := make(chan struct{})
	srv := lectorServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		// Stream until the client goes away.
		for {
			select {
			case <-r.Context().Done():
				close(clientGone)
				return
			case <-time.After(20 * time.Millisecond):
				if _, err := w.Write([]byte(strings.Repeat("x", 64))); err != nil {
					close(clientGone)
					return
				}
				w.(http.Flusher).Flush()
			}
		}
	})
	tp := newTestPlayer(t, srv.URL)
	gen := tp.Gen()
	wait := tp.Play("a long passage")
	result := make(chan DoneMsg, 1)
	go func() { result <- wait() }()

	time.Sleep(150 * time.Millisecond)
	if !tp.Playing() {
		t.Fatal("not playing while streaming")
	}
	tp.Stop()

	select {
	case done := <-result:
		if done.Gen == tp.Gen() {
			t.Error("DoneMsg of a stopped passage should carry a stale generation")
		}
		if done.Gen <= gen {
			t.Errorf("unexpected generation %d", done.Gen)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Play did not return after Stop")
	}
	select {
	case <-clientGone:
	case <-time.After(3 * time.Second):
		t.Error("request was not closed on Stop")
	}
	if n := tp.says.Load(); n != 0 {
		t.Errorf("say ran %d times after Stop, want 0", n)
	}
}

func TestLectorSpeed(t *testing.T) {
	o := LectorOptions{NaturalWPM: 145, MaxSpeed: 1.2}
	for _, tt := range []struct {
		rate int
		want float64
	}{
		{145, 1},
		{160, 160.0 / 145},
		{200, 1.2}, // capped: lector generates at ~1.2x real time
		{50, 0.5},  // atempo's floor
	} {
		if got := lectorSpeed(tt.rate, o); got != tt.want {
			t.Errorf("lectorSpeed(%d) = %v, want %v", tt.rate, got, tt.want)
		}
	}
}

func TestSayBackendStripsMarkdown(t *testing.T) {
	out := filepath.Join(t.TempDir(), "said.txt")
	p := NewPlayer("", 200)
	p.sayCmd = func(ctx context.Context, _ string, _ int) *exec.Cmd {
		return exec.CommandContext(ctx, "sh", "-c", `cat > "$0"`, out)
	}
	if done := p.Play("# Title\n\nSome **bold** text.")(); done.Err != nil {
		t.Fatalf("Play: %v", done.Err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(b); got != Strip("# Title\n\nSome **bold** text.") || strings.ContainsAny(got, "#*") {
		t.Errorf("say got %q, want stripped text", got)
	}
}

func TestPlayStartedClosesAtFirstAudio(t *testing.T) {
	release := make(chan struct{})
	srv := lectorServer(t, func(w http.ResponseWriter, r *http.Request) {
		<-release // the voice is "loading"
		_, _ = w.Write([]byte("audio"))
	})
	tp := newTestPlayer(t, srv.URL)
	wait, started := tp.PlayStarted("hello")
	result := make(chan DoneMsg, 1)
	go func() { result <- wait() }()

	select {
	case <-started:
		t.Fatal("started closed before lector answered")
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("started not closed after audio began")
	}
	<-result
}

func TestPlayStartedClosesWhenNothingPlays(t *testing.T) {
	srv := lectorServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	tp := newTestPlayer(t, srv.URL)
	wait, started := tp.PlayStarted("nothing")
	wait()
	select {
	case <-started:
	default:
		t.Fatal("started left open after playback ended")
	}
}

func TestStreamAndOffsets(t *testing.T) {
	p := NewPlayer("", 145)
	if p.Stream() {
		t.Error("say player reports Stream")
	}
	// say: words at tts_rate, no pause.
	got := p.Offsets([]string{strings.Repeat("w ", 145), "next"})
	if got[0] != 0 || got[1] != time.Minute {
		t.Errorf("say offsets = %v", got)
	}

	p.UseLector(LectorOptions{URL: "http://x", NaturalWPM: 145, MaxSpeed: 1.2, ParagraphPause: 300 * time.Millisecond, RetryAfter: time.Minute})
	if !p.Stream() {
		t.Error("lector player does not report Stream")
	}
	// 145 words at 145 wpm and speed 1 is a minute, plus the pause.
	got = p.Offsets([]string{"- " + strings.Repeat("w ", 145), "## Next", "end"})
	if got[1] != time.Minute+300*time.Millisecond {
		t.Errorf("lector offset[1] = %v", got[1])
	}
	// A heading of one word: 1/145 min + pause.
	want := got[1] + time.Minute/145 + 300*time.Millisecond
	if d := got[2] - want; d > time.Millisecond || d < -time.Millisecond {
		t.Errorf("lector offset[2] = %v, want %v", got[2], want)
	}

	// Unreachable: Stream is false and offsets fall back to say's rate.
	p.lectorDown = time.Now().Add(time.Minute)
	if p.Stream() {
		t.Error("Stream true while lector is marked unreachable")
	}
}
