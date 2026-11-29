package display

import (
	"testing"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/hw"
)

// The beacon's beam is one bright spot over a dim glow, and it goes round once per period.
func TestBeacon(t *testing.T) {
	for _, n := range []int{6, 36} {
		start := time.Now()
		r := Beacon(Blue, time.Second)
		brightest := func(at time.Duration) int {
			f, _ := r(start.Add(at), Blank(n))
			best := 0
			for i := range f {
				if f[i].B > f[best].B {
					best = i
				}
				if f[i].B < 255*5/100 {
					t.Fatalf("%d px: pixel %d darker than the glow: %v", n, i, f[i])
				}
			}
			if f[best].B < 200 {
				t.Fatalf("%d px: no bright beam: %v", n, f[best])
			}
			return best
		}
		if a, b := brightest(0), brightest(500*time.Millisecond); (b-a+n)%n != n/2 {
			t.Errorf("%d px: half a period moved the beam from %d to %d", n, a, b)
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
