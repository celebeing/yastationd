package display

import (
	"testing"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/hw"
)

// The beacon's two beams are bright spots over a glow, and they go round once per period.
func TestBeacon(t *testing.T) {
	for _, n := range []int{12, 36} {
		start := time.Now()
		r := Beacon(Blue, time.Second)
		brightest := func(at time.Duration) int {
			f, _ := r(start.Add(at), Blank(n))
			best := 0
			for i := range f {
				if f[i].B > f[best].B {
					best = i
				}
				if f[i].B < 255*14/100 {
					t.Fatalf("%d px: pixel %d darker than the glow: %v", n, i, f[i])
				}
			}
			if f[best].B < 200 {
				t.Fatalf("%d px: no bright beam: %v", n, f[best])
			}
			return best
		}
		if a, b := brightest(0), brightest(250*time.Millisecond); (b-a+n)%(n/2) != n/4 {
			t.Errorf("%d px: a quarter period moved the beam from %d to %d", n, a, b)
		}
		f, _ := r(start, Blank(n))
		if f[0].B < 200 || f[n/2].B < 200 {
			t.Errorf("%d px: the two beams are not opposite: %v / %v", n, f[0], f[n/2])
		}
	}
}

// The wig-wag flashes one half in a, then the other in b, never both at once.
func TestWigWag(t *testing.T) {
	start := time.Now()
	r := WigWag(Red, Blue, 1200*time.Millisecond)
	frame := func(ms int) RingFrame { f, _ := r(start.Add(time.Duration(ms)*time.Millisecond), Blank(12)); return f }
	lit := func(f RingFrame, c hw.RGB) (first, second int) {
		for i, p := range f {
			if p == c && i < 6 {
				first++
			} else if p == c {
				second++
			}
		}
		return
	}
	if a, b := lit(frame(50), Red); a != 6 || b != 0 {
		t.Errorf("the first flash: red %d+%d", a, b)
	}
	if f := frame(150); f[0] != (hw.RGB{}) {
		t.Errorf("no gap between the flashes: %v", f[0])
	}
	if a, b := lit(frame(650), Blue); a != 0 || b != 6 {
		t.Errorf("the other half: blue %d+%d", a, b)
	}
}

// The strip takes the ring's back, less its glow: dark when nothing passes, full as a beam does.
func TestStripFromRing(t *testing.T) {
	f := Solid(12, hw.RGB{B: 40}) // a glow
	if s := StripFromRing(f, 0, 3); len(s) != 3 || s[0] != (hw.RGBW{}) {
		t.Fatalf("the glow alone lit the strip: %v", s)
	}
	f[11] = hw.RGB{B: 255} // a beam next to the back (rear 0's neighbour)
	if s := StripFromRing(f, 0, 3); s[0].B != 255 || s[2] != s[0] {
		t.Fatalf("a beam at the back: %v", s)
	}
	f[11], f[6] = hw.RGB{B: 40}, hw.RGB{B: 255} // the beam at the front
	if s := StripFromRing(f, 0, 3); s[0].B != 0 {
		t.Fatalf("a beam at the front lit the strip: %v", s)
	}
	if StripFromRing(f, -1, 3) != nil {
		t.Fatal("no rear known, yet a strip")
	}
}
