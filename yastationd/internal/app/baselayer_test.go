package app

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/display"
	"github.com/celebeing/yastationd/yastationd/internal/hw"
)

// The front display's bottom layer draws the persisted display mode: each mode its own face, a
// face the screen or the settings cannot give falls back to the clock, "off" is dark.
func TestFrontBaseByMode(t *testing.T) {
	now := time.Date(2026, 10, 26, 12, 34, 30, 0, time.UTC)
	a := weatherApp(t, "weather.home", "")
	a.loc = time.UTC
	a.weather.linked, a.weather.condition, a.weather.temp = true, "rainy", "-6.2"
	f := a.front
	b := a.brightness()
	weather := display.Weather{Condition: "rainy", Temp: -6.2, Known: true}
	for mode, want := range map[string]display.FrontFrame{
		"clock":         f.Clock(now, time.UTC, b),
		"clock_date":    f.ClockDate(now, time.UTC, b),
		"clock_analog":  f.ClockAnalog(now, time.UTC, b),
		"clock_weather": f.ClockWeather(now, time.UTC, weather, b),
		"off":           {},
		"":              f.Clock(now, time.UTC, b),
		"no-such-mode":  f.Clock(now, time.UTC, b),
	} {
		a.store.update(func(s *persistState) { s.Mode = mode })
		if got := a.matrixBase(now); !reflect.DeepEqual(got, want) {
			t.Errorf("mode %q: not the face expected", mode)
		}
	}

	// the weather face without an entity set is the plain clock
	plain := weatherApp(t, "", "")
	plain.loc = time.UTC
	plain.store.update(func(s *persistState) { s.Mode = "clock_weather" })
	if got := plain.matrixBase(now); !reflect.DeepEqual(got, f.Clock(now, time.UTC, plain.brightness())) {
		t.Error("clock_weather with no weather entity: not the clock")
	}

	// a message: the marquee of the text, kept across frames and rebuilt when the text changes
	a.store.update(func(s *persistState) { s.Mode, s.Message = "message", "Hi" })
	if got := a.matrixBase(now); !reflect.DeepEqual(got, f.Text("Hi", b)) {
		t.Error(`message "Hi": not the text`)
	}
	a.store.update(func(s *persistState) { s.Message = "42" })
	if got := a.matrixBase(now.Add(time.Second)); !reflect.DeepEqual(got, f.Text("42", b)) {
		t.Error("message changed: the old marquee still shows")
	}

	// no front display at all
	none := weatherApp(t, "", "")
	none.front = nil
	if got := none.matrixBase(now); got.Px != nil || !reflect.DeepEqual(got.Seg, display.MatrixFrame{}) {
		t.Error("no front display: a frame was drawn")
	}
}

// The Display select's options: the faces this screen and these settings give, in a fixed order.
func TestDisplayModesOffered(t *testing.T) {
	for _, tc := range []struct {
		name string
		a    *App
		want []string
	}{
		{"pixel screen, weather set", weatherApp(t, "weather.home", ""), []string{"clock", "clock_date", "clock_analog", "clock_weather", "off", "message"}},
		{"pixel screen, no weather", weatherApp(t, "", ""), []string{"clock", "clock_date", "clock_analog", "off", "message"}},
		{"7-segment", func() *App { a := weatherApp(t, "weather.home", ""); a.front = display.Seg7Front{}; return a }(), []string{"clock", "off", "message"}},
	} {
		if got := tc.a.displayModes(); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

// The ring's bottom layer is the HA light: dark when off, its colour at its brightness when on,
// its effect when one is chosen; a warning light as the effect makes the rear strip follow it.
func TestRingBaseIsTheLight(t *testing.T) {
	r := contractApp(t)
	a := r.App
	now := time.Now()
	lit := func(f display.RingFrame) int {
		n := 0
		for _, p := range f {
			if p != (hw.RGB{}) {
				n++
			}
		}
		return n
	}
	if f := a.ringBase(now); len(f) != a.ring.Pixels() || lit(f) != 0 {
		t.Fatalf("light off: %v", f)
	}
	a.store.update(func(s *persistState) {
		s.RingOn, s.RingRGB, s.RingBright, s.RingEffect = true, hw.RGB{R: 200, G: 100}, 128, "none"
	})
	want := hw.RGB{R: 200, G: 100}.Scale(128)
	for i, p := range a.ringBase(now) {
		if p != want {
			t.Fatalf("solid light, px %d: %v, want %v", i, p, want)
		}
	}
	if a.follow.r != nil {
		t.Fatal("a plain light: the strip follows the ring")
	}
	a.store.update(func(s *persistState) { s.RingEffect = "beacon_blue" })
	a.ringBase(now)
	if a.follow.r == nil || a.follow.slot != followBaseSlot {
		t.Fatalf("beacon as the light's effect: the strip follows slot %q", a.follow.slot)
	}
	a.store.update(func(s *persistState) { s.RingEffect = "pulse" })
	a.ringBase(now)
	if a.follow.r != nil {
		t.Fatal("back to pulse: the strip still follows")
	}
	a.store.update(func(s *persistState) { s.RingOn = false })
	if f := a.ringBase(now); lit(f) != 0 {
		t.Fatalf("light off again: %v", f)
	}
}
