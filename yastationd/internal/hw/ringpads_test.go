package hw

import (
	"testing"
	"time"
)

// pad is one pad's touch (v=1) or release (v=0) within a report.
type pad struct{ n, v int32 }

// report feeds one report the way orion's driver sends it and says whether it started a palm.
func report(r *RingPads, now time.Time, pads ...pad) bool {
	for _, p := range pads {
		r.Slot(p.n)
		r.Touch(p.v)
	}
	return r.Report(now)
}

// A finger turning the ring holds one pad, then two neighbours while it crosses, round and round.
// A report often carries the next pad's touch before the last one's release (captured
// 2026-12-24: "slot=0 v=1, slot=2 v=0" in one report while pads 1 and 2 were held): three pads
// for a moment inside the report, two at its end. Never a palm.
func TestRingPadsFingerIsNotPalm(t *testing.T) {
	r := NewRingPads(3, 500*time.Millisecond)
	now := time.Unix(1, 0)
	report(r, now, pad{5, 1})
	report(r, now, pad{6, 1})
	for i := int32(0); i < 25; i++ {
		held, next := (6+i)%10, (7+i)%10
		last := (5 + i) % 10
		if report(r, now, pad{next, 1}, pad{last, 0}) || r.Palm(now) {
			t.Fatalf("a finger crossing %d -> %d made a palm (%s)", held, next, r.Map(10))
		}
		now = now.Add(40 * time.Millisecond)
	}
}

// Three pads at once at a report's end are a palm, reported once. It lasts while they are on
// and the cooldown after the last report that had them; a finger's touch meanwhile (a hand lifting
// off) does not prolong it, a palm's does. After it a finger is a finger again.
func TestRingPadsPalmAndCooldown(t *testing.T) {
	const cool = 1500 * time.Millisecond
	r := NewRingPads(3, cool)
	at := func(ms int) time.Time { return time.Unix(1, 0).Add(time.Duration(ms) * time.Millisecond) }
	if report(r, at(0), pad{2, 1}, pad{3, 1}) {
		t.Fatal("two pads started a palm")
	}
	if !report(r, at(0), pad{4, 1}) {
		t.Fatal("three pads did not start a palm")
	}
	if report(r, at(0), pad{5, 1}) {
		t.Fatal("a fourth pad started the palm again")
	}
	if !r.Palm(at(5000)) {
		t.Fatal("a palm held still ended")
	}
	report(r, at(5000), pad{2, 0}, pad{3, 0}) // lifting: two pads left, then one
	report(r, at(5100), pad{4, 0})
	report(r, at(5200), pad{5, 0})
	report(r, at(5300), pad{7, 1}) // the hand brushes a pad on its way
	report(r, at(5400), pad{7, 0})
	if !r.Palm(at(6400)) {
		t.Fatal("the palm ended within the cooldown")
	}
	if r.Palm(at(5000 + 1500)) {
		t.Fatal("a finger's touch prolonged the cooldown")
	}
	if !report(r, at(7000), pad{1, 1}, pad{2, 1}, pad{3, 1}) {
		t.Fatal("a new palm after the cooldown was not reported")
	}
	report(r, at(7100), pad{1, 0}, pad{2, 0}, pad{3, 0})
	report(r, at(8000), pad{1, 1}, pad{2, 1}, pad{3, 1}) // another wipe within the cooldown
	report(r, at(8100), pad{1, 0}, pad{2, 0}, pad{3, 0})
	if !r.Palm(at(9500)) {
		t.Fatal("a palm within the cooldown did not prolong it")
	}
	if r.Palm(at(9600)) {
		t.Fatal("the palm outlasted its cooldown")
	}
}

func TestRingPadsLostAndBadSlots(t *testing.T) {
	r := NewRingPads(3, 500*time.Millisecond)
	now := time.Unix(1, 0)
	if report(r, now, pad{-1, 1}, pad{64, 1}, pad{100, 1}) {
		t.Fatal("bad slots counted")
	}
	report(r, now, pad{1, 1}, pad{2, 1})
	r.Lost()
	if report(r, now, pad{5, 1}) || r.Count() != 1 {
		t.Fatalf("pads kept after a drop: %s", r.Map(10))
	}
}
