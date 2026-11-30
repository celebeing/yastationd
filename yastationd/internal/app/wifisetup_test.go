package app

import (
	"testing"

	"github.com/celebeing/yastationd/yastationd/internal/wifisetup"
)

func TestSetupKeyCombo(t *testing.T) {
	a := newTestApp(t)
	a.setup = wifisetup.New(wifisetup.Options{Log: a.log})
	a.sat = &satellite{a: a}

	if a.setupKey("voice", true) || a.combo.timer != nil {
		t.Error("the voice key armed setup with the mic on")
	}
	a.setupKey("voice", false)
	a.muted.Store(true)
	if a.setupKey("volume_down", true) || a.combo.timer != nil {
		t.Error("another key armed setup")
	}
	if a.setupKey("voice", true) {
		t.Error("the voice key was swallowed (muted, it only shows the mute indication)")
	}
	if a.combo.timer == nil {
		t.Fatal("hold timer not armed with the mic muted")
	}
	a.setupKey("voice", false)
	if a.combo.timer != nil {
		t.Error("releasing the voice key did not disarm the timer")
	}
	if a.setupKey("voice", true); a.combo.timer == nil {
		t.Error("pressing it again did not re-arm the timer")
	}
	a.muted.Store(false) // orion's held mute flips back by itself: the hold goes on
	a.setupKey("volume_up", true)
	if a.combo.timer == nil {
		t.Error("unmuting during the hold disarmed it")
	}
	a.combo.timer.Stop()
}
