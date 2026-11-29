package app

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/ddp"
	"github.com/celebeing/yastationd/yastationd/internal/display"
	"github.com/celebeing/yastationd/yastationd/internal/hw"
)

// A streamed frame takes the ambilight as sent while fresh, whatever the effects switch and
// brightness say; then the light state is back.
func TestAmbilightFxLayer(t *testing.T) {
	root := t.TempDir()
	colors := []string{"red", "green", "blue", "white"}
	for i := range 2 {
		for _, c := range colors {
			dir := filepath.Join(root, "sys/class/leds", "s:"+c+":"+strconv.Itoa(i))
			os.MkdirAll(dir, 0o755)
			os.WriteFile(filepath.Join(dir, "trigger"), []byte("[none]"), 0o644)
			os.WriteFile(filepath.Join(dir, "brightness"), []byte("0"), 0o644)
		}
	}
	strip, err := hw.NewAmbilight(root, 2, "s:{color}:{i}", colors, []string{""})
	if err != nil {
		t.Fatal(err)
	}
	a := newMusicApp(t)
	a.ambilight = strip
	a.fx.kick = make(chan struct{}, 1)
	a.store.update(func(s *persistState) {
		s.AmbilightFx, s.AmbilightFxBright = true, 128
		// No calibration in this profile: a colour temperature is W alone.
		s.AmbilightOn, s.AmbilightMode, s.AmbilightBright = true, "color_temp", 255
	})

	a.onDDPFrame(ddp.Frame{Channels: 3, Data: []byte{200, 100, 0, 0, 0, 50}})
	select {
	case <-a.fx.kick:
	default:
		t.Fatal("no kick for the render loop")
	}
	f := a.ambilightShown(time.Now())
	if f[0] != (hw.RGBW{R: 200, G: 100}) || f[1] != (hw.RGBW{B: 50}) {
		t.Fatalf("streamed frame not as sent: %v", f)
	}
	if f := a.ambilightShown(time.Now().Add(fxStale + time.Second)); f[0] != (hw.RGBW{W: 255}) {
		t.Fatalf("after the stream: %v, want the light state", f)
	}

	// The effects switch does not hold a stream back.
	a.store.update(func(s *persistState) { s.AmbilightFx = false })
	a.onDDPFrame(ddp.Frame{Channels: 4, Data: []byte{1, 2, 3, 4, 5, 6, 7, 8}})
	if f := a.ambilightShown(time.Now()); f[0] != (hw.RGBW{R: 1, G: 2, B: 3, W: 4}) {
		t.Fatalf("stream with effects off: %v", f)
	}
}

// A warning light on the ring takes the strip, swelling as a beam passes the back, and flashing
// with the strobe's rear half; when it ends (or something covers it) the strip shows its HA
// light again, its state untouched.
func TestStripFollowsWarningLight(t *testing.T) {
	root := t.TempDir()
	colors := []string{"red", "green", "blue", "white"}
	for i := range 2 {
		for _, c := range colors {
			dir := filepath.Join(root, "sys/class/leds", "s:"+c+":"+strconv.Itoa(i))
			os.MkdirAll(dir, 0o755)
			os.WriteFile(filepath.Join(dir, "trigger"), []byte("[none]"), 0o644)
			os.WriteFile(filepath.Join(dir, "brightness"), []byte("0"), 0o644)
		}
	}
	for i := range 36 {
		for _, c := range colors[:3] {
			dir := filepath.Join(root, "sys/class/leds", "r:"+c+":"+strconv.Itoa(i))
			os.MkdirAll(dir, 0o755)
			os.WriteFile(filepath.Join(dir, "trigger"), []byte("[none]"), 0o644)
			os.WriteFile(filepath.Join(dir, "brightness"), []byte("0"), 0o644)
		}
	}
	strip, err := hw.NewAmbilight(root, 2, "s:{color}:{i}", colors, []string{""})
	if err != nil {
		t.Fatal(err)
	}
	a := newMusicApp(t)
	a.ambilight = strip
	a.ring, err = hw.NewRing(root, 36, "r:{color}:{i}", colors[:3]) // Station 3's; sysfs is not written here
	if err != nil {
		t.Fatal(err)
	}
	a.ringStack = display.NewStack(func(time.Time) display.RingFrame { return display.Blank(36) })
	a.prof.Ring.Rear = 0
	a.store.update(func(s *persistState) {
		s.AmbilightOn, s.AmbilightMode, s.AmbilightBright = true, "color_temp", 255
	})
	lamp := a.ambilightShown(time.Now())

	start := time.Now()
	a.runSteps("moment:t", []scenarioStep{{Ring: "beacon_blue", Hold: true}}, 0, display.PrioExpression, display.PrioScenario, "", 0)
	a.ringStack.Frame(start)
	peak, low := uint8(0), uint8(255)
	for ms := 0; ms < 700; ms += 10 {
		f := a.ambilightShown(start.Add(time.Duration(ms) * time.Millisecond))
		if f[0].W != 0 || f[0] != f[1] {
			t.Fatalf("at %d ms the strip is not the beacon's: %v", ms, f)
		}
		peak, low = max(peak, f[0].B), min(low, f[0].B)
	}
	if peak < 240 || low > 40 {
		t.Errorf("the strip does not swell with the beam: %d..%d", low, peak)
	}

	a.ringStack.Push("over", display.PrioError, 0, display.Pulse(display.Red, time.Second)) // covered
	a.ringStack.Frame(time.Now())
	if f := a.ambilightShown(time.Now()); f[0] != lamp[0] {
		t.Errorf("covered, the strip still follows the beacon: %v", f)
	}
	a.ringStack.Remove("over")
	a.unexpress("moment:t") // the moment ends
	a.ringStack.Frame(time.Now())
	if f := a.ambilightShown(time.Now()); f[0] != lamp[0] || !a.store.get().AmbilightOn {
		t.Errorf("after the beacon: %v, want the lamp %v", f, lamp[0])
	}

	// the strobe: red, then blue, at the back
	a.runSteps("moment:t", []scenarioStep{{Ring: "beacon_red_blue", Hold: true}}, 0, display.PrioExpression, display.PrioScenario, "", 0)
	a.ringStack.Frame(time.Now())
	seen := map[string]bool{}
	for ms := 0; ms < 900; ms += 10 {
		f := a.ambilightShown(time.Now().Add(time.Duration(ms) * time.Millisecond))
		switch {
		case f[0].R > 200 && f[0].B == 0:
			seen["red"] = true
		case f[0].B > 200 && f[0].R == 0:
			seen["blue"] = true
		}
	}
	if !seen["red"] || !seen["blue"] {
		t.Errorf("the strip missed the strobe: %v", seen)
	}

	// any ring effect, with "strip": "follow"; without it the strip keeps its lamp
	for _, follow := range []string{"", "follow"} {
		a.runSteps("moment:t", []scenarioStep{{Ring: "comet", Color: []int{0, 255, 0}, Strip: follow, Hold: true}}, 0, display.PrioExpression, display.PrioScenario, "", 0)
		a.ringStack.Frame(time.Now())
		lit := false
		for ms := 0; ms < 1300; ms += 10 {
			f := a.ambilightShown(time.Now().Add(time.Duration(ms) * time.Millisecond))
			lit = lit || f[0].G > 50 && f[0].W == 0 // capped by led_moment_brightness, as on the ring
		}
		if lit != (follow == "follow") {
			t.Errorf("strip %q: the strip followed the comet: %v", follow, lit)
		}
	}
}
