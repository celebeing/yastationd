package app

import (
	"testing"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/board"
	"github.com/celebeing/yastationd/yastationd/internal/config"
)

func TestVolumeMaxScalesAfterTheCurve(t *testing.T) {
	prof, err := board.Builtin("orion")
	if err != nil {
		t.Fatal(err)
	}
	a := &App{prof: prof}
	dc := config.Default()
	a.conf.Store(&dc)
	if a.volScale().raw(100) != 255 || a.volScale().raw(50) != 163 {
		t.Fatalf("no cap: 100 %% = %d, 50 %% = %d", a.volScale().raw(100), a.volScale().raw(50))
	}
	a.cfg().VolumeMax = 80
	top := prof.Audio.RawFromPercent(80) // the curve at 80 %
	if got := a.volScale().raw(100); got != top {
		t.Errorf("100 %% = %d, want the curve's %d at volume_max", got, top)
	}
	if got, want := a.volScale().raw(50), (163*top+127)/255; got != want {
		t.Errorf("50 %% = %d, want the curve's 163 scaled to %d", got, want)
	}
	a.store = newStateStore("", defaultState(128, 128, 128, false))
	a.store.update(func(s *persistState) { s.Volume = prof.Audio.VolumeMax })
	if cap, over := a.cappedStoredVolume(); !over || cap != top {
		t.Errorf("stored max must clamp to %d: cap=%d over=%v", top, cap, over)
	}
	for pct := 0; pct <= 100; pct += 5 {
		if got := a.volScale().percent(a.volScale().raw(pct)); got != pct {
			t.Errorf("round trip %d %% -> %d %%", pct, got)
		}
	}
}

func TestRingPercentSteps(t *testing.T) {
	prof, err := board.Builtin("orion")
	if err != nil {
		t.Fatal(err)
	}
	a := &App{prof: prof}
	dc := config.Default()
	a.conf.Store(&dc)
	// every percent from 5 up maps to its own raw value and reads back as itself
	for pct := 5; pct <= 100; pct++ {
		if got := a.volScale().percent(a.volScale().raw(pct)); got != pct {
			t.Errorf("%d %% reads back as %d %%", pct, got)
		}
	}
}

func TestRingStepAcceleration(t *testing.T) {
	if ringStepPercent(time.Second) != 1 || ringStepPercent(250*time.Millisecond) != 2 ||
		ringStepPercent(150*time.Millisecond) != 3 || ringStepPercent(50*time.Millisecond) != 5 {
		t.Error("ring step sizes")
	}
}
