package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/display"
	"github.com/celebeing/yastationd/yastationd/internal/hw"
)

func newExpressApp(t *testing.T) *App {
	t.Helper()
	a := newTestApp(t, withRingFrames(6),
		withState(t.TempDir()+"/state.json", defaultState(128, 128, 128, false)),
		withFront(display.Seg7Front{Clips: &display.ClipLibrary{Dirs: []string{t.TempDir()}}}))
	a.matrix = hw.NewMatrix(t.TempDir(), "clock{seg}{digit}", []string{"DH"}, "", "")
	return a
}

func TestExpressSurfaces(t *testing.T) {
	a := newExpressApp(t)
	if !a.shows.express("voice", "listening", 0) {
		t.Fatal("listening showed nothing")
	}
	if !a.stage.ring.Has("voice") || !a.stage.front.Has("voice") {
		t.Fatalf("ring %v / front %v", a.stage.ring.Has("voice"), a.stage.front.Has("voice"))
	}
	if f := a.stage.front.Frame(time.Now()).Seg; !f.Graded {
		t.Fatalf("front frame is not a clip frame: %+v", f)
	}
	// error has no front part: the listening clip must not stay on the front display.
	a.shows.express("voice", "error", time.Second)
	if a.stage.front.Has("voice") || !a.stage.ring.Has("voice") {
		t.Fatal("error left the front clip or dropped the ring")
	}
	a.shows.unexpress("voice")
	if a.stage.ring.Has("voice") || a.stage.front.Has("voice") {
		t.Fatal("unexpress left layers")
	}
	// A clip name that is no expression plays front-only.
	if !a.shows.express("ha", "wink", 0) || a.stage.ring.Has("ha") || !a.stage.front.Has("ha") {
		t.Fatal("bare clip name")
	}
}

func TestExpressOneShotRingEnds(t *testing.T) {
	a := newExpressApp(t)
	a.shows.express("boot", "happy", 0) // one-shot clip + ring effect
	clip, _ := a.front.Anim("happy")
	now := time.Now()
	if !a.stage.ring.Has("boot") {
		t.Fatal("no ring part")
	}
	a.stage.ring.Frame(now.Add(clip.Duration() + time.Second)) // past the clip: the ring layer expires
	if a.stage.ring.Has("boot") {
		t.Fatal("ring effect outlived the one-shot clip")
	}
}

func TestExpressWinkClearsRingAndHolds(t *testing.T) {
	a := newExpressApp(t)
	a.shows.express("voice", "speaking", 0)
	a.shows.express("voice", "wink", 5*time.Second)
	if a.stage.ring.Has("voice") || !a.stage.front.Has("voice") {
		t.Fatal("wink must take over the slot: front only, no ring left")
	}
	clip, _ := a.front.Anim("wink")
	a.stage.front.Frame(time.Now())
	a.stage.front.Frame(time.Now().Add(clip.Duration() + 500*time.Millisecond))
	if !a.stage.front.Has("voice") {
		t.Fatal("short clip with a TTL did not hold its last frame")
	}
}

// On a pixel screen an expression plays the screen's own pattern (native pixels), never a seg7
// clip turned into pixels; an expression the screen has no pattern for leaves the front alone.
func TestExpressPixelFront(t *testing.T) {
	dir := t.TempDir()
	frame := strings.TrimSpace(strings.Repeat("ffffff ", 21*12)) + " 20\n"
	if err := os.MkdirAll(filepath.Join(dir, "oknix"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "oknix", "06-answer-loop.led"), []byte("loop\n"+frame), 0o644); err != nil {
		t.Fatal(err)
	}
	a := newExpressApp(t)
	a.matrix = nil
	a.front = display.PixelFront{W: 21, H: 12, Patterns: &display.PixelLibrary{Dirs: []string{dir}, W: 21, H: 12}}
	if !a.shows.express("voice", "speaking", 0) || !a.stage.front.Has("voice") {
		t.Fatal("speaking showed no front layer")
	}
	if f := a.stage.front.Frame(time.Now()); len(f.Px) != 252 {
		t.Fatalf("front frame is not native pixels: %d px", len(f.Px))
	}
	a.shows.express("voice", "sad", time.Second) // no pixel pattern: the slot leaves the front
	if a.stage.front.Has("voice") {
		t.Fatal("sad left a front layer on a screen without its pattern")
	}
	for _, n := range a.expressionOptions() {
		if n == "sad" || n == "wink" {
			t.Fatalf("%s offered without a pattern or a ring part", n)
		}
	}
}
