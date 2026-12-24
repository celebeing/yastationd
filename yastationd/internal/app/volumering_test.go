package app

import (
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
