package display

import (
	"math"
	"sync/atomic"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/hw"
)

// RingFrame is one picture of the LED ring, one colour per pixel. Its length is the board's
// pixel count: the stack's base layer always yields a frame of that length, and every effect
// sizes its output from the `below` frame it is handed — so effects work on any ring. Effects
// never modify `below` in place (frames are slices; a shared one would leak between layers).
type RingFrame = []hw.RGB

// Blank is an all-off frame of n pixels (the base when the ring light is off).
func Blank(n int) RingFrame { return make(RingFrame, n) }

// Solid is one colour on every one of n pixels (already brightness-scaled).
func Solid(n int, c hw.RGB) RingFrame {
	f := make(RingFrame, n)
	for i := range f {
		f[i] = c
	}
	return f
}

// The colours of the ring effects, at full level.
var (
	Cyan   = hw.RGB{R: 0, G: 180, B: 255}
	Blue   = hw.RGB{R: 0, G: 40, B: 255}
	Amber  = hw.RGB{R: 255, G: 140, B: 0}
	Yellow = hw.RGB{R: 255, G: 210, B: 0}
	Red    = hw.RGB{R: 255, G: 0, B: 0}
	Green  = hw.RGB{R: 0, G: 220, B: 0}
	White  = hw.RGB{R: 255, G: 255, B: 255}
)

// scaleF is c at k (0..1) of its level, each channel cut down to a whole step.
func scaleF(c hw.RGB, k float64) hw.RGB {
	return hw.RGB{R: uint8(float64(c.R) * k), G: uint8(float64(c.G) * k), B: uint8(float64(c.B) * k)}
}

func scaleAll(f RingFrame, k float64) RingFrame {
	for i := range f {
		f[i] = scaleF(f[i], k)
	}
	return f
}

// Steady is colour c on the whole ring for as long as its layer lives.
func Steady(c hw.RGB) RenderFunc[RingFrame] {
	return func(_ time.Time, below RingFrame) (RingFrame, bool) { return Solid(len(below), c), false }
}

// heldClock, when set, is the clock an effect takes its start from instead of time.Now.
var heldClock atomic.Pointer[time.Time]

// timeNow is when an effect made now starts.
func timeNow() time.Time {
	if t := heldClock.Load(); t != nil {
		return *t
	}
	return time.Now()
}

// HoldClock makes every effect made from now on start at t, until the returned func is called.
// For the tests of what an effect draws (here and in the app): an effect and a copy of it built
// a moment later are then the same frame at any time. Safe while effects are made on other
// goroutines.
func HoldClock(t time.Time) (release func()) {
	heldClock.Store(&t)
	return func() { heldClock.Store(nil) }
}

// --- effect layers (self-contained; they ignore what is below and draw the whole ring) ---

// Pulse breathes colour c at the given period: the "listening" effect in cyan.
func Pulse(c hw.RGB, period time.Duration) RenderFunc[RingFrame] {
	start := timeNow()
	return func(now time.Time, below RingFrame) (RingFrame, bool) {
		ph := math.Sin(2 * math.Pi * now.Sub(start).Seconds() / period.Seconds())
		return scaleAll(Solid(len(below), c), 0.25+0.75*(ph*0.5+0.5)), false
	}
}

// Comet is one bright pixel with a fading tail going round the ring once per period: "thinking".
// The tail length scales with the ring (about a third of it), so it reads the same on 6 or 60 px.
func Comet(c hw.RGB, period time.Duration) RenderFunc[RingFrame] {
	start := timeNow()
	return func(now time.Time, below RingFrame) (RingFrame, bool) {
		n := len(below)
		f := make(RingFrame, n)
		if n == 0 {
			return f, false
		}
		decay := math.Pow(0.45, 6/float64(n)) // 0.45 per pixel on the 6-px ring
		head := now.Sub(start).Seconds() / period.Seconds() * float64(n)
		for i := 0; i < n; i++ {
			k := math.Pow(decay, math.Mod(head-float64(i)+float64(n), float64(n)))
			f[i] = scaleF(c, k)
		}
		return f, false
	}
}

// Blink alternates colour c and off at the given period; used for the error effect (red).
func Blink(c hw.RGB, period time.Duration) RenderFunc[RingFrame] {
	start := timeNow()
	return func(now time.Time, below RingFrame) (RingFrame, bool) {
		if int(now.Sub(start)/period)%2 == 0 {
			return Solid(len(below), c), false
		}
		return Blank(len(below)), false
	}
}

// Flash shows colour c for d, then pops itself: the success flash.
func Flash(c hw.RGB, d time.Duration) RenderFunc[RingFrame] {
	start := timeNow()
	return func(now time.Time, below RingFrame) (RingFrame, bool) {
		return Solid(len(below), c), now.Sub(start) > d
	}
}

var rainbowHues = []hw.RGB{{R: 255}, {R: 255, G: 160}, {G: 255}, {G: 255, B: 255}, {B: 255}, {R: 255, B: 255}}

// Rainbow spreads the hue wheel over the ring and rotates it once per period; k scales it.
func Rainbow(period time.Duration, k int) RenderFunc[RingFrame] {
	start := timeNow()
	return func(now time.Time, below RingFrame) (RingFrame, bool) {
		n := len(below)
		f := make(RingFrame, n)
		if n == 0 {
			return f, false
		}
		step := period / time.Duration(n)
		if step <= 0 {
			step = time.Millisecond
		}
		shift := int(now.Sub(start)/step) % n
		for i := range f {
			f[i] = rainbowHues[((i+shift)%n)*len(rainbowHues)/n].Scale(k)
		}
		return f, false
	}
}

// Beacon is a rotating warning light: two beams on opposite sides (the two reflectors of a
// turning beacon) going round the ring once per period over a glow (the lamp itself). A beam's
// width is a share of the ring, so it reads the same on 6 or 36 px; on few pixels it moves
// smoothly between them. Bright on purpose: it is a warning light.
func Beacon(c hw.RGB, period time.Duration) RenderFunc[RingFrame] {
	start := timeNow()
	return func(now time.Time, below RingFrame) (RingFrame, bool) {
		n := len(below)
		f := make(RingFrame, n)
		if n == 0 {
			return f, false
		}
		head := math.Mod(now.Sub(start).Seconds()/period.Seconds(), 1) // where a beam is, 0..1
		sigma := math.Max(0.09, 0.7/float64(n))                        // a beam's half-width, a share of the ring
		for i := range f {
			d := math.Abs(float64(i)/float64(n) - head)
			d = math.Min(d, 1-d)
			d = math.Min(d, math.Abs(0.5-d)) // the nearer of the two beams
			k := 0.15 + 0.85*math.Exp(-d*d/(2*sigma*sigma))
			f[i] = scaleF(c, k)
		}
		return f, false
	}
}

// WigWag is an emergency vehicle's strobe: one half of the ring flashes a three times, then the
// other half flashes b three times, once per period.
func WigWag(a, b hw.RGB, period time.Duration) RenderFunc[RingFrame] {
	start := timeNow()
	return func(now time.Time, below RingFrame) (RingFrame, bool) {
		n := len(below)
		f := make(RingFrame, n)
		p := math.Mod(now.Sub(start).Seconds()/period.Seconds(), 1)
		half, q := 0, p*2 // which half flashes, and how far into its turn (0..1)
		if q >= 1 {
			half, q = 1, q-1
		}
		if int(q*6)%2 == 1 { // three flashes in a turn: on, off, on, off, on, off
			return f, false
		}
		c := a
		if half == 1 {
			c = b
		}
		for i := range f {
			if i*2/max(n, 1) == half {
				f[i] = c
			}
		}
		return f, false
	}
}

// StripFromRing is the light a rear strip of n positions takes from a ring frame: the ring's
// pixels at the back (rear and its two neighbours, the brightest of each channel), less the
// ring's dimmest pixel (a glow under the effect) and stretched back to full, so the strip goes
// dark when nothing passes the back and swells to full as a beam does. The whole strip takes one
// colour. rear < 0 or a frame under 3 px: nil.
func StripFromRing(f RingFrame, rear, n int) []hw.RGBW {
	px := len(f)
	if rear < 0 || px < 3 || n <= 0 {
		return nil
	}
	var c, lo hw.RGB
	for _, i := range []int{rear - 1, rear, rear + 1} {
		p := f[((i%px)+px)%px]
		c = hw.RGB{R: max(c.R, p.R), G: max(c.G, p.G), B: max(c.B, p.B)}
	}
	lo = f[0]
	for _, p := range f {
		lo = hw.RGB{R: min(lo.R, p.R), G: min(lo.G, p.G), B: min(lo.B, p.B)}
	}
	stretch := func(v, lo uint8) uint8 {
		if v <= lo {
			return 0
		}
		return uint8(int(v-lo) * 255 / int(255-lo))
	}
	s := hw.RGBW{R: stretch(c.R, lo.R), G: stretch(c.G, lo.G), B: stretch(c.B, lo.B)}
	out := make([]hw.RGBW, n)
	for i := range out {
		out[i] = s
	}
	return out
}
