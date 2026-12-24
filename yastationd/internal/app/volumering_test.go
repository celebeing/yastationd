package app

import (
	"time"

	"testing"

	"github.com/celebeing/yastationd/yastationd/internal/board"
	"github.com/celebeing/yastationd/yastationd/internal/config"
	"github.com/celebeing/yastationd/yastationd/internal/hw"
)

// A finger turns the volume; a palm coming down in the same gesture puts it back, shows the
// speaker petted, and the ring ignores the turn under the palm (music volume: no mixer needed).
func TestVolumeRingPalmPutsTheVolumeBack(t *testing.T) {
	a := newExpressApp(t)
	c := config.Default()
	c.VolumeSplit, c.VolumeBeep = true, false
	a.conf.Store(&c)
	a.sat = &satellite{a: a}
	a.media.add(&fakeSource{n: "music_assistant", on: true})
	a.store.update(func(s *persistState) { s.MusicLevel = 60 })
	a.prof.Input.Absolute = map[int]string{0: "volume_ring", 47: "ring_pad", 53: "ring_pad_touch"}
	a.prof.Input.AbsoluteRange = map[int]board.AbsoluteRange{0: {Minimum: 0, Maximum: 1000}}
	st := newInputDeviceState()
	ev := func(typ, code uint16, v int32) {
		a.onInputEvent(nil, false, st, hw.InputEvent{Type: typ, Code: code, Value: v})
	}
	syn := func() { ev(hw.EvSyn, hw.SynReport, 0) }
	abs := func(code uint16, v int32) { ev(hw.EvAbs, code, v); syn() }
	pad := func(p, v int32) { ev(hw.EvAbs, 47, p); ev(hw.EvAbs, 53, v); syn() }

	pad(1, 1)
	abs(0, 100)
	ev(hw.EvAbs, 47, 2) // the next pad's touch before the last one's release, in one report
	ev(hw.EvAbs, 53, 1)
	ev(hw.EvAbs, 47, 1)
	ev(hw.EvAbs, 53, 0)
	syn()
	abs(0, 200)
	abs(0, 300)
	if l := a.store.get().MusicLevel; l <= 60 {
		t.Fatalf("a finger's turn: music volume %d, want above 60", l)
	}
	if a.stage.front.Has("moment:ring_petted") {
		t.Fatal("a finger petted the speaker")
	}

	pad(1, 1)
	pad(3, 1) // three pads: a palm
	if l := a.store.get().MusicLevel; l != 60 {
		t.Fatalf("after the palm: music volume %d, want 60 back", l)
	}
	if !a.stage.front.Has("moment:ring_petted") {
		t.Fatal("the palm showed nothing")
	}
	abs(0, 400)
	abs(0, 500)
	if l := a.store.get().MusicLevel; l != 60 {
		t.Fatalf("the ring moved the volume under the palm: %d", l)
	}
	if !st.ring.centerPress(a, "voice") || st.ring.touch.keysEaten != 1 {
		t.Fatal("a center press under the palm went through")
	}
}

// A center press on a speaker with a pad ring acts palmKeyDelay later, and not at all when a palm
// lands meanwhile (a hand coming down taps the center first); without pads it acts at once.
func TestVolumeRingCenterPressWaitsForAPalm(t *testing.T) {
	a := newTestApp(t)
	r := newVolumeRing()
	var pending []func()
	r.after = func(d time.Duration, f func()) {
		if d != palmKeyDelay {
			t.Errorf("delay %v", d)
		}
		pending = append(pending, f)
	}
	ran := 0
	do := func() { ran++ }

	r.center(a, do) // no pads in the profile: at once
	if ran != 1 || len(pending) != 0 {
		t.Fatalf("no pad ring: ran %d, pending %d", ran, len(pending))
	}

	a.prof.Input.Absolute = map[int]string{0: "volume_ring", 47: "ring_pad", 53: "ring_pad_touch"}
	r.center(a, do)
	if ran != 1 || len(pending) != 1 {
		t.Fatalf("pad ring: ran %d at once, pending %d", ran, len(pending))
	}
	pending[0]()
	if ran != 2 {
		t.Fatal("a center press with no palm after it did nothing")
	}

	r.center(a, do)
	r.palm(a, time.Now())
	pending[1]()
	if ran != 2 {
		t.Fatal("a center press a palm followed went through")
	}
}

// The speaker's own drop of HA's connection (a cancel) is no lost link for dropGrace.
func TestSatelliteOwnDropIsNoLostLink(t *testing.T) {
	s := &satellite{}
	if s.linkUp() {
		t.Fatal("no connection, never dropped: up")
	}
	s.dropped = time.Now()
	if !s.linkUp() {
		t.Fatal("just dropped by us: lost")
	}
	s.dropped = time.Now().Add(-dropGrace - time.Second)
	if s.linkUp() {
		t.Fatal("dropped long ago and not back: up")
	}
}
