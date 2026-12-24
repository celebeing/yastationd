package hw

import (
	"math/bits"
	"strings"
	"time"
)

// RingPads follows which pads of a segmented touch ring are touched, to tell a finger from a palm
// or a cloth. orion's aw933xx reports each pad as a multitouch slot: ABS_MT_SLOT selects the pad
// (0..9) and ABS_MT_POSITION_X is 1 while it is touched, 0 when released (captured 2026-12-24,
// docs/boards/orion.md "Inputs"). A finger turning the ring covers one or two neighbouring pads,
// fast or slow, also from an awkward angle; a palm, a slap or a wipe covers three to all ten.
//
// The pads are counted when a report ends (SYN_REPORT), not after each event: while a finger
// crosses, one report often carries the next pad's touch before the last one's release, so the
// count in between would read three.
type RingPads struct {
	slot      int32
	touched   uint64
	threshold int
	cooldown  time.Duration
	palm      bool
	lastPalm  time.Time // the last report with threshold pads or more, or the one that ended them
	heavy     bool      // the last report had threshold pads or more
}

// NewRingPads: threshold pads touched at once make a palm; it lasts while that many are touched
// and cooldown after the last report that had them. A finger's touches meanwhile do not prolong
// it: a hand lifting off leaves a pad or two for a moment.
func NewRingPads(threshold int, cooldown time.Duration) *RingPads {
	return &RingPads{threshold: threshold, cooldown: cooldown}
}

// Slot takes an ABS_MT_SLOT value: the pad the next touch events are about.
func (r *RingPads) Slot(v int32) { r.slot = v }

// Touch takes an ABS_MT_POSITION_X value for the current pad.
func (r *RingPads) Touch(v int32) {
	if r.slot < 0 || r.slot >= 64 {
		return
	}
	if v != 0 {
		r.touched |= 1 << uint(r.slot)
	} else {
		r.touched &^= 1 << uint(r.slot)
	}
}

// Report closes one report (SYN_REPORT) and says whether it started a palm.
func (r *RingPads) Report(now time.Time) bool {
	if r.threshold <= 0 || r.Count() < r.threshold {
		if r.heavy { // a palm held still sends no reports: its cooldown starts as it lifts
			r.lastPalm, r.heavy = now, false
		}
		return false
	}
	r.lastPalm, r.heavy = now, true
	if r.Palm(now) {
		return false
	}
	r.palm = true
	return true
}

// Palm reports whether a palm is on the ring now, or left it less than cooldown ago.
func (r *RingPads) Palm(now time.Time) bool {
	if r.palm && r.Count() < r.threshold && now.Sub(r.lastPalm) >= r.cooldown {
		r.palm = false
	}
	return r.palm
}

// Lost forgets the touches: the kernel dropped events (SYN_DROPPED), so a release may be missing.
func (r *RingPads) Lost() { r.touched = 0 }

// Count is how many pads are touched.
func (r *RingPads) Count() int { return bits.OnesCount64(r.touched) }

// Map draws the first n pads, '#' touched and '.' not (for the log).
func (r *RingPads) Map(n int) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		if r.touched&(1<<uint(i)) != 0 {
			b.WriteByte('#')
		} else {
			b.WriteByte('.')
		}
	}
	return b.String()
}
