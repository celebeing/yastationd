package display

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/hw"
)

// Golden frames: what each scene of the front display and each ring effect draws, pixel by pixel
// with its levels, written down in testdata/. A refactor of the drawing code must leave these
// files alone; a change that is meant: `go test ./internal/display -run Golden -update`, then
// look at the diff (the front frames read as pictures: two hex digits per pixel, ".." dark).

var updateGolden = flag.Bool("update", false, "rewrite the golden files in testdata")

// golden compares got with testdata/<name>. tol is how far a hex byte may be off (0 = exact):
// the ring effects take their start from the wall clock, so a level can land a step away.
func golden(t *testing.T, name string, got string, tol int) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *updateGolden {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	wantB, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test -update to make it)", err)
	}
	if bytes.Equal(wantB, []byte(got)) {
		return
	}
	g, w := strings.Split(got, "\n"), strings.Split(string(wantB), "\n")
	for i := 0; i < len(g) || i < len(w); i++ {
		var a, b string
		if i < len(g) {
			a = g[i]
		}
		if i < len(w) {
			b = w[i]
		}
		if a != b && !near(a, b, tol) {
			t.Fatalf("%s differs from the golden file at line %d:\n  got:  %s\n  want: %s\n"+
				"If the change is meant: go test ./internal/display -run Golden -update", name, i+1, a, b)
		}
	}
}

// near: the two lines are the same but for hex bytes at most tol apart.
func near(a, b string, tol int) bool {
	if tol == 0 || len(a) != len(b) {
		return false
	}
	fa, fb := strings.Fields(a), strings.Fields(b)
	if len(fa) != len(fb) {
		return false
	}
	for i := range fa {
		if fa[i] == fb[i] {
			continue
		}
		if len(fa[i]) != len(fb[i]) || len(fa[i])%2 != 0 {
			return false
		}
		for k := 0; k < len(fa[i]); k += 2 {
			x, e1 := strconv.ParseInt(fa[i][k:k+2], 16, 32)
			y, e2 := strconv.ParseInt(fb[i][k:k+2], 16, 32)
			if e1 != nil || e2 != nil || x-y > int64(tol) || y-x > int64(tol) {
				return false
			}
		}
	}
	return true
}

// picture writes a pixel frame as rows of the red channel in hex (our drawings are white).
func picture(b *strings.Builder, title string, f FrontFrame, w int) {
	fmt.Fprintf(b, "== %s\n", title)
	if f.Px == nil {
		fmt.Fprintf(b, "seg %+v\n\n", f.Seg)
		return
	}
	for y := 0; y*w < len(f.Px); y++ {
		for x := 0; x < w; x++ {
			p := f.Px[y*w+x]
			if p.G != p.R || p.B != p.R {
				fmt.Fprintf(b, "(%02x%02x%02x)", p.R, p.G, p.B)
			} else if p.R == 0 {
				b.WriteString("..")
			} else {
				fmt.Fprintf(b, "%02x", p.R)
			}
		}
		b.WriteByte('\n')
	}
	b.WriteByte('\n')
}

var goldenFront = PixelFront{W: 21, H: 12, Gamma: 2.2}

func goldenAt(h, m, s, ms int) time.Time {
	return time.Date(2026, 10, 26, h, m, s, ms*1e6, time.UTC)
}

func TestGoldenPixelFaces(t *testing.T) {
	f := goldenFront
	var b strings.Builder
	for _, at := range []time.Time{goldenAt(12, 34, 30, 0), goldenAt(8, 5, 30, 0), goldenAt(0, 0, 30, 0), goldenAt(23, 59, 30, 0)} {
		hm := at.Format("15:04")
		picture(&b, "clock "+hm, f.Clock(at, time.UTC, 255), f.W)
		picture(&b, "clock_date "+hm, f.ClockDate(at, time.UTC, 255), f.W)
		picture(&b, "clock_analog "+hm, f.ClockAnalog(at, time.UTC, 255), f.W)
	}
	picture(&b, "clock 12:34 at brightness 100", f.Clock(goldenAt(12, 34, 30, 0), time.UTC, 100), f.W)
	picture(&b, "clock 12:34 at brightness 1", f.Clock(goldenAt(12, 34, 30, 0), time.UTC, 1), f.W)
	// the cross-fade of the minute change, a quarter and three quarters through
	picture(&b, "clock 12:34 -> 12:35 early", f.Clock(goldenAt(12, 35, 0, 150), time.UTC, 255), f.W)
	picture(&b, "clock 12:34 -> 12:35 late", f.Clock(goldenAt(12, 35, 0, 450), time.UTC, 255), f.W)
	picture(&b, "unsynced", f.Unsynced(goldenAt(12, 34, 30, 0), 255), f.W)
	picture(&b, "unsynced half a second on", f.Unsynced(goldenAt(12, 34, 30, 500), 255), f.W)
	bands := []float64{0, 0.1, 0.25, 0.5, 0.75, 1, 0.6, 0.3}
	picture(&b, "clock_levels", f.ClockLevels(goldenAt(12, 34, 30, 0), time.UTC, bands, 255), f.W)
	picture(&b, "clock_levels silent", f.ClockLevels(goldenAt(12, 34, 30, 0), time.UTC, make([]float64, 8), 255), f.W)
	golden(t, "pixel_faces.golden", b.String(), 0)
}

func TestGoldenWeather(t *testing.T) {
	f := goldenFront
	var b strings.Builder
	conds := []string{"sunny", "clear-night", "partlycloudy", "cloudy", "fog", "rainy", "pouring", "snowy",
		"snowy-rainy", "hail", "lightning", "lightning-rainy", "windy", "windy-variant", "exceptional", "no-such"}
	// the icons move by the wall clock: four moments of a minute, off the minute's cross-fade
	for _, c := range conds {
		for _, at := range []time.Time{goldenAt(12, 34, 10, 0), goldenAt(12, 34, 10, 300), goldenAt(12, 34, 21, 40), goldenAt(12, 34, 47, 730)} {
			picture(&b, fmt.Sprintf("%s -6 at :%s", c, at.Format("05.000")), f.ClockWeather(at, time.UTC, Weather{Condition: c, Temp: -6, Known: true}, 255), f.W)
		}
	}
	for _, temp := range []float64{0, -0.4, 5, 23.5, -15, -27.6, 35, 100} {
		picture(&b, fmt.Sprintf("cloudy %v", temp), f.ClockWeather(goldenAt(12, 34, 10, 0), time.UTC, Weather{Condition: "cloudy", Temp: temp, Known: true}, 255), f.W)
		picture(&b, fmt.Sprintf("no picture %v", temp), f.ClockWeather(goldenAt(12, 34, 10, 0), time.UTC, Weather{Temp: temp, Known: true}, 255), f.W)
	}
	picture(&b, "unknown", f.ClockWeather(goldenAt(12, 34, 10, 0), time.UTC, Weather{}, 255), f.W)
	golden(t, "pixel_weather.golden", b.String(), 0)
}

func TestGoldenPixelText(t *testing.T) {
	var b strings.Builder
	bright := func() int { return 255 }
	texts := []string{"", "7", "42", "12:30", "-5", "23.5", "Hi", "OK!", "Привет", "Hello world", "Кухня свет",
		"A long line that has to scroll", "Ёж и Щука: 100% №1?", "abcdefghijklmnopqrstuvwxyz", "ABCDEFGHIJKLMNOPQRSTUVWXYZ",
		"абвгдеёжзийклмнопрстуфхцчшщъыьэюя", "АБВГДЕЁЖЗИЙКЛМНОПРСТУФХЦЧШЩЪЫЬЭЮЯ", "0123456789 .,:;!?-+=/()%\"'"}
	for _, lines := range []int{0, 1, 2} {
		f := goldenFront
		f.TextLines = lines
		for _, s := range texts {
			picture(&b, fmt.Sprintf("text %q, lines=%d", s, lines), f.Text(s, 255), f.W)
			// a marquee starts at its first frame: that one, then 0.4 s, 1.5 s and 6 s on
			r := f.Marquee(s, 60*time.Millisecond, bright)
			t0 := goldenAt(12, 0, 0, 0)
			for _, d := range []time.Duration{0, 400 * time.Millisecond, 1500 * time.Millisecond, 6 * time.Second} {
				fr, done := r(t0.Add(d), FrontFrame{})
				picture(&b, fmt.Sprintf("marquee %q, lines=%d, +%v, done=%v", s, lines, d, done), fr, f.W)
			}
			fmt.Fprintf(&b, "marquee time %q, lines=%d: %v\n\n", s, lines, f.MarqueeTime(s, 60*time.Millisecond))
		}
	}
	f := goldenFront
	for _, n := range []int{0, 7, 42, 100, 1234, 12345, -5, -123} {
		picture(&b, fmt.Sprintf("number %d", n), f.Number(n, 255), f.W)
	}
	t0 := goldenAt(12, 0, 0, 0)
	for _, left := range []time.Duration{-time.Second, 0, 900 * time.Millisecond, 59 * time.Second, 90 * time.Second,
		10 * time.Minute, 59*time.Minute + 59*time.Second, time.Hour, 9*time.Hour + 5*time.Minute, 12 * time.Hour, 100 * time.Hour} {
		fr, done := f.Countdown(t0.Add(left), bright)(t0, FrontFrame{})
		picture(&b, fmt.Sprintf("countdown %v left, done=%v", left, done), fr, f.W)
	}
	golden(t, "pixel_text.golden", b.String(), 0)
}

func TestGoldenSeg7Scenes(t *testing.T) {
	f := Seg7Front{}
	var b strings.Builder
	bright := func() int { return 200 }
	for _, at := range []time.Time{goldenAt(12, 34, 30, 0), goldenAt(8, 5, 30, 0), goldenAt(0, 0, 30, 500)} {
		picture(&b, "clock "+at.Format("15:04:05.0"), f.Clock(at, time.UTC, 200), 0)
		picture(&b, "clock_date "+at.Format("15:04:05.0"), f.Face(FaceDate, at, time.UTC, FaceData{}, 200), 0)
	}
	picture(&b, "unsynced", f.Unsynced(goldenAt(12, 34, 30, 0), 200), 0)
	for _, s := range []string{"", "Hi", "12:30", "23.5", "-5", "HELP", "Привет", "abcdefghijklmnopqrstuvwxyz", "0123456789"} {
		picture(&b, fmt.Sprintf("text %q", s), f.Text(s, 200), 0)
		t0 := goldenAt(12, 0, 0, 0) // a seg7 marquee starts when it is made: at the clock the test holds
		timeNow = func() time.Time { return t0 }
		r := f.Marquee(s, 300*time.Millisecond, bright)
		timeNow = time.Now
		for _, d := range []time.Duration{50 * time.Millisecond, 950 * time.Millisecond, 2150 * time.Millisecond} {
			fr, done := r(t0.Add(d), FrontFrame{})
			picture(&b, fmt.Sprintf("marquee %q +%v, done=%v", s, d, done), fr, 0)
		}
	}
	for _, n := range []int{0, 7, 42, 1234, 12345, -5, -123} {
		picture(&b, fmt.Sprintf("number %d", n), f.Number(n, 200), 0)
	}
	t0 := goldenAt(12, 0, 0, 0)
	for _, left := range []time.Duration{-time.Second, 0, 59 * time.Second, 90 * time.Second, 10 * time.Minute, time.Hour,
		9*time.Hour + 5*time.Minute, 12 * time.Hour, 100 * time.Hour} {
		fr, done := f.Countdown(t0.Add(left), bright)(t0, FrontFrame{})
		picture(&b, fmt.Sprintf("countdown %v left, done=%v", left, done), fr, 0)
	}
	golden(t, "seg7_scenes.golden", b.String(), 0)
}

// The 7-segment picture as a pixel screen draws it (the fallback of a scene with no pixel drawing).
func TestGoldenSeg7ToPixels(t *testing.T) {
	var b strings.Builder
	for _, s := range []string{"12:30", "8888", "HELP", "-5"} {
		fr := Seg7Front{}.Text(s, 255)
		picture(&b, fmt.Sprintf("seg7 %q on 21x12", s), FrontFrame{Px: Seg7ToPixels(fr.Seg, 21, 12, hw.RGB{R: 255, G: 255, B: 255})}, 21)
	}
	golden(t, "seg7_to_pixels.golden", b.String(), 0)
}

func TestGoldenRingEffects(t *testing.T) {
	blue, amber := hw.RGB{B: 255}, hw.RGB{R: 255, G: 160}
	effects := []struct {
		name string
		make func() RenderFunc[RingFrame]
	}{
		{"pulse 1500ms", func() RenderFunc[RingFrame] { return Pulse(hw.RGB{R: 200, G: 100, B: 50}, 1500*time.Millisecond) }},
		{"comet 1200ms", func() RenderFunc[RingFrame] { return Comet(hw.RGB{G: 255}, 1200*time.Millisecond) }},
		{"blink 500ms", func() RenderFunc[RingFrame] { return Blink(hw.RGB{R: 255}, 500*time.Millisecond) }},
		{"flash 300ms", func() RenderFunc[RingFrame] { return Flash(hw.RGB{R: 255, G: 255, B: 255}, 300*time.Millisecond) }},
		{"rainbow 3s x1", func() RenderFunc[RingFrame] { return Rainbow(3*time.Second, 1) }},
		{"rainbow 3s x2", func() RenderFunc[RingFrame] { return Rainbow(3*time.Second, 2) }},
		{"beacon 700ms", func() RenderFunc[RingFrame] { return Beacon(blue, 700*time.Millisecond) }},
		{"beacon amber 700ms", func() RenderFunc[RingFrame] { return Beacon(amber, 700*time.Millisecond) }},
		{"wigwag 900ms", func() RenderFunc[RingFrame] { return WigWag(hw.RGB{R: 255}, blue, 900*time.Millisecond) }},
	}
	start := goldenAt(12, 0, 0, 0)
	timeNow = func() time.Time { return start }
	defer func() { timeNow = time.Now }()
	var b strings.Builder
	for _, n := range []int{12, 36} {
		for _, e := range effects {
			r := e.make() // its clock starts now: at start, which the test holds (timeNow)
			for _, ms := range []int{20, 110, 260, 410, 660, 1010, 1730} {
				f, done := r(start.Add(time.Duration(ms)*time.Millisecond), Blank(n))
				fmt.Fprintf(&b, "%s, %d px, +%d ms, done=%v:", e.name, n, ms, done)
				for _, p := range f {
					fmt.Fprintf(&b, " %02x%02x%02x", p.R, p.G, p.B)
				}
				b.WriteByte('\n')
			}
			// the rear strip that follows it (rear pixel 0, a 12-pixel strip)
			f, _ := r(start.Add(110*time.Millisecond), Blank(n))
			fmt.Fprintf(&b, "%s, %d px, strip at +110 ms:", e.name, n)
			for _, p := range StripFromRing(f, 0, 12) {
				fmt.Fprintf(&b, " %02x%02x%02x%02x", p.R, p.G, p.B, p.W)
			}
			b.WriteByte('\n')
		}
	}
	golden(t, "ring_effects.golden", b.String(), 0)
}
