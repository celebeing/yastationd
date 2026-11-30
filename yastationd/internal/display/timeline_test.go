package display

import (
	"testing"
	"time"
)

func TestTimeline(t *testing.T) {
	ms := func(n int) time.Duration { return time.Duration(n) * time.Millisecond }
	tl := newTimeline([]time.Duration{ms(100), ms(200), ms(300)}, 1) // an intro of 100, a body of 500
	for _, c := range []struct {
		el         int
		loop, hold bool
		i          int
		done       bool
	}{
		{0, false, false, 0, false},
		{99, false, false, 0, false},
		{100, false, false, 1, false}, // a frame shows while el is under its end
		{299, false, false, 1, false},
		{300, false, false, 2, false},
		{599, false, false, 2, false},
		{600, false, false, 2, true}, // one pass: over
		{600, false, true, 2, false}, // held on the last frame
		{9999, false, true, 2, false},
		{600, true, false, 1, false}, // the loop repeats the body, not the intro
		{799, true, false, 1, false},
		{800, true, false, 2, false},
		{1100, true, false, 1, false},
		{-50, false, false, 0, false},
	} {
		if i, done := tl.at(ms(c.el), c.loop, c.hold); i != c.i || done != c.done {
			t.Errorf("at %d ms (loop %v, hold %v): frame %d done %v, want %d %v", c.el, c.loop, c.hold, i, done, c.i, c.done)
		}
	}
	// an animation of no length: its first frame; over at once unless it loops or holds
	still := newTimeline([]time.Duration{0}, 0)
	if i, done := still.at(ms(5), false, false); i != 0 || !done {
		t.Errorf("still: %d %v", i, done)
	}
	if _, done := still.at(ms(5), true, false); done {
		t.Error("a still looping animation is over")
	}
	// a loop frame past the end: nothing to repeat, so it ends like a single pass
	if i, done := newTimeline([]time.Duration{ms(100)}, 1).at(ms(100), true, false); i != 0 || !done {
		t.Errorf("no body: %d %v", i, done)
	}
}
