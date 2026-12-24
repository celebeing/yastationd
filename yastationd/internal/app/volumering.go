package app

import (
	"os"
	"sync/atomic"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/hw"
)

// The volume ring (orion): its angle turns the volume (ringStepPercent), and its pad map tells a
// finger from a palm. A palm, a slap or a cleaning cloth touches three pads or more at once, which
// a finger never does (captured 2026-12-24, docs/input.md "Palm rejection"): the volume the
// gesture had moved is put back, the ring does nothing more until it has been let go for a
// moment, and the speaker shows it was petted (moment ring_petted).

const (
	palmPads = 3 // pads touched at once that make a palm
	// palmCooldown: the ring and the center keys stay ignored this long after the last report with
	// a palm's pads: a hand lifting off, or coming back for another wipe, taps the center.
	palmCooldown = 1500 * time.Millisecond
	// palmKeyDelay: a center press on a speaker with a pad ring acts this late, and not at all when
	// a palm lands meanwhile: a hand coming down taps the center 50–370 ms before the ring's pads
	// add up (2026-12-24), and a listening started by it could only be cancelled by dropping HA's
	// connection.
	palmKeyDelay = 400 * time.Millisecond
	ringPads     = 10 // the pads the log draws
)

// volumeRing is one input device's ring: its axis, its pads, and the gesture under way.
type volumeRing struct {
	axis      *hw.CircularAxis
	axisFail  bool
	pads      *hw.RingPads
	lastStep  time.Time // the last pad crossing: the next step's size, the gesture's end
	lastDir   int
	undo      volumeUndo                  // the level before the gesture under way
	stepsSeen bool                        // the gesture under way moved the volume
	palms     atomic.Int64                // palms so far: a delayed center press checks none came meanwhile
	after     func(time.Duration, func()) // schedules a delayed center press (tests replace it)
	touch     ringTouch                   // the touch under way, for the log
}

// ringTouch sums up one touch of the ring (first pad down to the last let go) for the log: what
// palm rejection saw, so a miss can be told from the log alone.
type ringTouch struct {
	start      time.Time
	maxPads    int
	maxMap     string
	steps      int // pad crossings that moved the volume
	ignored    int // pad crossings ignored under a palm
	keysEaten  int // center presses swallowed under a palm
	palm, undo bool
}

func newVolumeRing() *volumeRing {
	return &volumeRing{pads: hw.NewRingPads(palmPads, palmCooldown),
		after: func(d time.Duration, f func()) { time.AfterFunc(d, f) }}
}

// volumeUndo is a level to go back to: Master's raw value, or the music's level with volume_split.
type volumeUndo struct {
	ok, music bool
	level     int
}

func (v *volumeView) snapshot(a *App) volumeUndo {
	if a.volume.musicFocus(a) {
		return volumeUndo{ok: true, music: true, level: a.store.get().MusicLevel}
	}
	raw, err := a.mixer.Get(a.prof.Audio.Volume)
	if err != nil {
		return volumeUndo{}
	}
	return volumeUndo{ok: true, level: raw}
}

// volumeRestore puts a level back without showing it: the bubble of the steps it undoes goes too.
func (v *volumeView) restore(a *App, u volumeUndo) {
	if !u.ok {
		return
	}
	if u.music {
		v.setMusic(a, u.level, 0, false, true)
		return
	}
	a.setMaster(u.level, 0, true)
	if a.front != nil {
		a.stage.front.Remove(slotVolume)
	}
}

// input handles the ring's EV_ABS events: action is the profile's name for the code.
func (r *volumeRing) input(a *App, f *os.File, action string, ev hw.InputEvent) {
	switch action {
	case "ring_pad":
		r.pads.Slot(ev.Value)
	case "ring_pad_touch":
		r.pads.Touch(ev.Value)
	case "volume_ring":
		r.turn(a, f, ev, time.Now())
	}
}

// report: a report of the device ended (SYN_REPORT), or events were lost (SYN_DROPPED).
func (r *volumeRing) report(a *App, ev hw.InputEvent) {
	now := time.Now()
	if ev.Code == hw.SynDropped {
		a.log.Warn("volume ring: events dropped, pads forgotten", "pads", r.pads.Map(ringPads))
		r.pads.Lost()
	}
	n := r.pads.Count()
	if n > 0 && r.touch.start.IsZero() {
		r.touch = ringTouch{start: now}
	}
	if n > r.touch.maxPads {
		r.touch.maxPads, r.touch.maxMap = n, r.pads.Map(ringPads)
	}
	a.log.Debug("volume ring: report", "pads", r.pads.Map(ringPads), "n", n, "palm", r.pads.Palm(now))
	if r.pads.Report(now) {
		r.palm(a, now)
	}
	if n == 0 && !r.touch.start.IsZero() {
		t := r.touch
		a.log.Info("volume ring: touch", "ms", now.Sub(t.start).Milliseconds(), "max_pads", t.maxPads,
			"widest", t.maxMap, "steps", t.steps, "ignored", t.ignored, "palm", t.palm,
			"put_back", t.undo, "keys_eaten", t.keysEaten)
		r.touch = ringTouch{}
	}
}

// centerPress: the inner area's key (voice, panel_gesture) on the ring's device was pressed; it
// says whether to drop it, a palm being on the ring.
func (r *volumeRing) centerPress(a *App, action string) bool {
	now := time.Now()
	if r.pads.Palm(now) {
		r.touch.keysEaten++
		a.log.Info("volume ring: center press under a palm ignored", "action", action,
			"pads", r.pads.Map(ringPads))
		return true
	}
	return false
}

// center runs a center press's action: at once on a speaker whose ring has no pads, else
// palmKeyDelay later unless a palm landed meanwhile.
func (r *volumeRing) center(a *App, do func()) {
	if !a.prof.Input.HasRingPads() {
		do()
		return
	}
	n := r.palms.Load()
	r.after(palmKeyDelay, func() {
		if r.palms.Load() != n {
			a.log.Info("volume ring: center press dropped, a palm followed it")
			return
		}
		do()
	})
}

// palm: a palm came down. The gesture's volume goes back to where it began.
func (r *volumeRing) palm(a *App, now time.Time) {
	undo := r.stepsSeen && now.Sub(r.lastStep) <= circularGestureGap
	if undo {
		a.volume.restore(a, r.undo)
	}
	// a palm over the top cancels the listening, whatever started it: the hand's own center tap
	// a moment before, or the owner covering the speaker to make it stop
	keyUndo := a.sat != nil && a.sat.abortListening("palm on the ring")
	a.log.Info("volume ring: palm", "pads", r.pads.Map(ringPads), "volume_put_back", undo,
		"undo_level", r.undo.level, "listening_cancelled", keyUndo)
	r.touch.palm, r.touch.undo = true, r.touch.undo || undo
	r.stepsSeen = false
	r.palms.Add(1)
	if r.axis != nil {
		r.axis.Reset()
	}
	a.hook("ring_petted")
}

func (r *volumeRing) turn(a *App, f *os.File, ev hw.InputEvent, now time.Time) {
	if r.axisFail {
		return
	}
	if r.axis == nil {
		info := hw.AbsInfo{}
		source := "kernel"
		if configured, ok := a.prof.Input.AbsoluteRange[int(ev.Code)]; ok {
			info.Minimum, info.Maximum = configured.Minimum, configured.Maximum
			source = "profile"
		} else {
			var err error
			info, err = hw.AbsoluteInfo(f, ev.Code)
			if err != nil {
				r.axisFail = true
				a.log.Warn("read absolute input range", "code", ev.Code, "err", err)
				return
			}
		}
		r.axis = hw.NewCircularAxis(info, ringStepsPerTurn, circularGestureGap)
		a.log.Info("absolute input ready", "code", ev.Code, "min", info.Minimum,
			"max", info.Maximum, "source", source)
	}
	if r.pads.Palm(now) {
		r.axis.Reset() // the turn after the palm starts from where the finger is
		r.touch.ignored++
		a.log.Debug("volume ring: turn under a palm ignored", "value", ev.Value)
		return
	}
	steps := r.axis.Move(ev.Value, now)
	a.log.Debug("volume ring: turn", "value", ev.Value, "steps", steps, "pads", r.pads.Map(ringPads))
	r.touch.steps += abs(steps)
	if steps == 0 || a.stopAlarm() {
		return
	}
	newGesture := now.Sub(r.lastStep) > circularGestureGap
	if newGesture || !r.stepsSeen {
		r.undo, r.stepsSeen = a.volume.snapshot(a), true
	}
	a.nudgePercent(steps * ringStepPercent(now.Sub(r.lastStep)))
	a.volumeBeep()
	dir := 1
	if steps < 0 {
		dir = -1
	}
	if dir != r.lastDir || newGesture {
		if dir > 0 {
			a.publishButton("volume_up")
		} else {
			a.publishButton("volume_down")
		}
	}
	r.lastStep, r.lastDir = now, dir
}
