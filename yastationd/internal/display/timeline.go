package display

import "time"

// timeline is when each frame of an animation shows: the frames' lengths, and from which frame
// a looping animation repeats (the frames before it are an intro played once).
type timeline struct {
	durs               []time.Duration
	intro, body, total time.Duration
}

func newTimeline(durs []time.Duration, loopFrom int) timeline {
	t := timeline{durs: durs}
	for i, d := range durs {
		if i < loopFrom {
			t.intro += d
		} else {
			t.body += d
		}
	}
	t.total = t.intro + t.body
	return t
}

// at is the frame showing el after the start, and whether the animation is over (its layer may
// go). With loop it repeats from the loop frame and is never over; with hold it stays on its
// last frame, not over; else it is over after one pass. A frame shows while el is under its end.
func (t timeline) at(el time.Duration, loop, hold bool) (i int, done bool) {
	last := len(t.durs) - 1
	switch {
	case t.total <= 0:
		return 0, !loop && !hold
	case el >= t.total && loop && t.body > 0:
		el = t.intro + (el-t.intro)%t.body
	case el >= t.total:
		return last, !hold
	}
	for i, d := range t.durs {
		if el < d {
			return i, false
		}
		el -= d
	}
	return last, false
}
