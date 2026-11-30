package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/config"
	"github.com/celebeing/yastationd/yastationd/internal/display"
	"github.com/celebeing/yastationd/yastationd/internal/hw"
	"github.com/celebeing/yastationd/yastationd/internal/mqtt"
	"github.com/celebeing/yastationd/yastationd/internal/pcm"
	"github.com/celebeing/yastationd/yastationd/internal/testutil"
)

// Every test's App is made here: a change to the App struct touches this constructor, not each
// test file. newTestApp gives the least a test needs (a silent log, the default config and
// state, empty display stacks); the options add the hardware and the files a test is about. The
// named fixtures of the test files (newExpressApp, themeTestApp, newWebApp…) are built on it.

// appOpt adds something to a test App; cfg is stored as the config in force after all options.
type appOpt func(t *testing.T, a *App, cfg *config.Config)

func newTestApp(t *testing.T, opts ...appOpt) *App {
	t.Helper()
	cfg := config.Default()
	a := &App{
		log:   testutil.Log(),
		store: newStateStore("", defaultState(128, 128, 128, false)),
	}
	a.stage.ring, a.stage.level = ringStackOf(12), a.ledLevel
	a.bright.want = a.brightnessTarget
	a.light.cfg = a.cfg
	a.packs.root, a.packs.kind = func() string { return a.cfwFile(packsDir) }, a.packDisplay
	a.packs.log, a.packs.changed = a.log, a.refreshPackAnims
	a.stage.front = display.NewStack(func(time.Time) display.FrontFrame { return display.FrontFrame{} })
	for _, o := range opts {
		o(t, a, &cfg)
	}
	a.conf.Store(&cfg)
	return a
}

func ringStackOf(pixels int) *display.Stack[display.RingFrame] {
	return display.NewStack(func(time.Time) display.RingFrame { return display.Blank(pixels) })
}

// withRing: the speaker has a ring (nothing draws it), its frames pixels long.
func withRing(pixels int) appOpt {
	return func(_ *testing.T, a *App, _ *config.Config) {
		a.ring, a.stage.ring = &hw.Ring{}, ringStackOf(pixels)
	}
}

// withRingFrames: the ring stack's frames are pixels long, with no ring device.
func withRingFrames(pixels int) appOpt {
	return func(_ *testing.T, a *App, _ *config.Config) { a.stage.ring = ringStackOf(pixels) }
}

// withFront: the front display.
func withFront(f display.Front) appOpt {
	return func(_ *testing.T, a *App, _ *config.Config) { a.front = f }
}

// withPixels: a pixel-screen front of w x h.
func withPixels(w, h int) appOpt { return withFront(display.PixelFront{W: w, H: h}) }

// withCFW: a temporary sysroot with the CFW's directory <root>/cfw in it (cfwFile works).
func withCFW() appOpt {
	return func(t *testing.T, a *App, cfg *config.Config) {
		cfg.SysRoot = t.TempDir()
		a.prof.Platform.CFWRoot = "/cfw"
		if err := os.MkdirAll(filepath.Join(cfg.SysRoot, "cfw"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

// withSounds: the named sounds exist in <cfw>/sounds, 0.1 s of silence each (after withCFW).
func withSounds(names ...string) appOpt {
	return func(t *testing.T, _ *App, cfg *config.Config) {
		dir := filepath.Join(cfg.SysRoot, "cfw/sounds")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, s := range names {
			os.WriteFile(filepath.Join(dir, s+".wav"), pcm.WAV(make([]byte, 3200), 16000), 0o644)
		}
	}
}

// withState: the persisted state is kept in a file (a fresh one), from st.
func withState(path string, st persistState) appOpt {
	return func(_ *testing.T, a *App, _ *config.Config) { a.store = newStateStore(path, st) }
}

// withTopics: MQTT topics for device id, so published states reach the mirror.
func withTopics(id string) appOpt {
	return func(_ *testing.T, a *App, _ *config.Config) {
		a.topics = mqtt.NewTopics("yastation", "homeassistant", id)
	}
}

// withConfig changes the config before it is stored.
func withConfig(f func(*config.Config)) appOpt {
	return func(_ *testing.T, _ *App, cfg *config.Config) { f(cfg) }
}

// fullRings: the rings at full scale, whatever the light (the patterns' own values show).
func fullRings(cfg *config.Config) {
	cfg.LEDHeldBrightness, cfg.LEDMomentBrightness, cfg.LEDAutoBrightness = 100, 100, false
}
