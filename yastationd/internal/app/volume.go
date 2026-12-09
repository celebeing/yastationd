package app

import (
	"math"
	"strconv"
	"sync"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/board"
	"github.com/celebeing/yastationd/yastationd/internal/display"
)

// volumeView is the front display's volume indication, made on first use.
type volumeView struct {
	scene display.VolumeScene
	once  sync.Once
	soft  softReply // a quiet request's answer below the volume (softreply.go)
}

// The volume: the keys' and the ring's nudges, the cap (volume_max), the mixer, the sounds that go
// with a change, and announcements.

// The volume ring: orion's touch ring has about ten pads per turn and reports the finger mostly at
// the pads' centres (100, 200, …) with ±20 of jitter in between (captured 2026-10-26), so finer
// positions do not exist. A step is one pad crossing (ringStepsPerTurn; the jitter stays below a
// step), and its size follows the speed, like a mouse wheel's acceleration: a slow turn moves 1 %
// per pad for fine setting, a quick one up to 5 %. Keys and voice keep the stock 5 % levels.
const ringStepsPerTurn = 10

// ringStepPercent is the size of one pad crossing, from the time since the previous one.
func ringStepPercent(since time.Duration) int {
	switch {
	case since >= 350*time.Millisecond:
		return 1
	case since >= 200*time.Millisecond:
		return 2
	case since >= 110*time.Millisecond:
		return 3
	default:
		return 5
	}
}

// volumePct is the speaker's volume now, in percent of what volume_max allows.
func (a *App) volumePct() (int, error) {
	v, err := a.mixer.Get(a.prof.Audio.Volume)
	if err != nil {
		return 0, err
	}
	return a.volScale().percent(v), nil
}

// nudgePercent moves the level by n percent (the ring) and shows it.
func (a *App) nudgePercent(n int) {
	if a.volume.musicFocus(a) {
		a.volume.nudgeMusic(a, n)
		return
	}
	from, err := a.volumePct()
	if err != nil {
		a.log.Warn("volume get", "err", err)
		return
	}
	to := min(max(from+n, 0), 100)
	// Below the first 5 % level a curve jumps to that level's value, so 1..4 % would read back as
	// 5 % and the ring could never get down to 0: skip straight between 0 and 5.
	if step := 100 / a.prof.Audio.VolumeLevels(); to > 0 && to < step {
		if n < 0 {
			to = 0
		} else {
			to = step
		}
	}
	a.applyVolumeEdge(a.volScale().raw(to), nudgeEdge(from, to, n))
}

// nudgeVolume moves Master by n steps of the board's volume curve (5 % each) and shows the local
// volume bubble.
func (a *App) nudgeVolume(n int) {
	if a.volume.musicFocus(a) {
		a.volume.nudgeMusic(a, n*100/a.prof.Audio.VolumeLevels())
		return
	}
	cur, err := a.mixer.Get(a.prof.Audio.Volume)
	if err != nil {
		a.log.Warn("volume get", "err", err)
		return
	}
	from := a.volScale().unscale(cur)
	to := a.prof.Audio.StepVolume(from, n)
	a.applyVolumeEdge(a.volScale().scale(to), nudgeEdge(from, to, n))
}

// nudgeEdge is applyVolumeEdge's edge for a nudge by n from from to to: -1/+1 when it was pushed
// past the bottom or the top (the level did not move), else 0.
func nudgeEdge(from, to, n int) int {
	switch {
	case to != from || n == 0:
		return 0
	case n < 0:
		return -1
	}
	return 1
}

// volumeBeep fires volume_change (the stock tick at the new level, so the level is heard as it is
// set). Keys only: a voice «громче» comes while something plays, and HA's slider is not at the
// speaker. Not over music either: the music's own level is the feedback, and a tick on top of it
// sounds off.
func (a *App) volumeBeep() {
	if !a.cfg().VolumeBeep || a.musicPlaying() {
		return
	}
	a.hook("volume_change")
}

// announceChime fires the announce moment and returns how long its sounds last (0 = none).
func (a *App) announceChime() time.Duration {
	if a.alerts.speechSoon() {
		return 0 // the alert it says had its own moment just before
	}
	if !a.cfg().AnnounceChime {
		return 0
	}
	_, d := a.fire("announce")
	return d
}

// volume_max scales the board's curve: a percentage goes through the curve first, and the raw
// Master value it gives is then scaled so that 100 % lands on the curve's value at volume_max.
// The 0..100 scale in HA and on the display stays whole; only the top gets quieter.

// volumeScale is the user's 0..100 against the raw Master value, through the board's curve and
// the cap.
type volumeScale struct {
	audio board.AudioSpec
	max   int // volume_max, percent; 0 or 100 = no cap
}

// volScale is the scale in force (volume_max is a runtime key).
func (a *App) volScale() volumeScale {
	return volumeScale{audio: a.prof.Audio, max: a.cfg().VolumeMax}
}

// cap is the raw Master value at 100 %.
func (v volumeScale) cap() int {
	if v.max <= 0 || v.max >= 100 {
		return v.audio.VolumeMax
	}
	return v.audio.RawFromPercent(v.max)
}

// scale maps a raw value on the board's full curve to the capped one.
func (v volumeScale) scale(raw int) int {
	return int(math.Round(float64(raw) * float64(v.cap()) / float64(v.audio.VolumeMax)))
}

// unscale is scale backwards (a Master value read back, or saved).
func (v volumeScale) unscale(raw int) int {
	c := v.cap()
	if c <= 0 {
		return 0
	}
	return min(int(math.Round(float64(raw)*float64(v.audio.VolumeMax)/float64(c))), v.audio.VolumeMax)
}

// raw is the Master value of a percentage.
func (v volumeScale) raw(pct int) int { return v.scale(v.audio.RawFromPercent(pct)) }

// percent is the percentage of a Master value.
func (v volumeScale) percent(raw int) int {
	est := v.audio.PercentFromRaw(v.unscale(raw))
	// Integer raw values lose a little in the scaling: prefer the nearby percentage that maps to
	// exactly this raw value, so a level set from HA reads back as itself.
	best, bestD := est, -1
	for p := max(est-5, 0); p <= min(est+5, 100); p++ {
		d := abs(v.raw(p)-raw)*1000 + abs(p-est)
		if bestD < 0 || d < bestD {
			best, bestD = p, d
		}
	}
	return best
}

// cappedStoredVolume reports whether a saved live volume exceeds the current cap.
func (a *App) cappedStoredVolume() (int, bool) {
	v := a.store.get().Volume
	cap := a.volScale().cap()
	return cap, v >= 0 && v > cap
}

// clampVolumeToCap lowers a live Master value when the owner lowers volume_max. It never raises
// volume after the cap increases.
func (a *App) clampVolumeToCap() {
	if cap, over := a.cappedStoredVolume(); over {
		a.setMaster(cap, 0, true)
	}
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func (a *App) setVolumePercent(pct int) {
	a.applyVolume(a.volScale().raw(pct))
}

func (a *App) applyVolume(v int) { a.applyVolumeEdge(v, 0) }

// applyVolumeEdge sets Master to v and shows the level; edge (-1/+1) says a nudge hit the bottom
// or the top.
func (a *App) applyVolumeEdge(v, edge int) {
	a.setMaster(v, edge, true)
	if edge != 0 {
		a.hook("volume_edge")
	}
}

// setMaster sets Master to v and shows the level; report says whether the music server hears of
// it (not when the server itself set it: that would only echo back).
func (a *App) setMaster(v, edge int, report bool) {
	v = min(v, a.volScale().cap())
	if err := a.mixer.Set(a.prof.Audio.Volume, v); err != nil {
		a.log.Warn("volume set", "err", err)
		return
	}
	if !a.bluetooth.volumeReady.Load() {
		a.restoreBluetoothVolume()
	}
	a.store.update(func(s *persistState) { s.Volume = v })
	pct := a.volScale().percent(v)
	if !a.cfg().VolumeSplit { // with two volumes, linked sliders are the music's (musicvolume.go)
		if report {
			a.reportMusicVolume(pct)
		}
		a.reportBluetoothVolume(pct) // a phone's own change comes back as no change there
	}
	a.publishState("volume", strconv.Itoa(pct))
	a.volume.show(a, pct, edge)
}

// show puts the level on the front display for a moment.
func (v *volumeView) show(a *App, pct, edge int) {
	// Local reflex: the level on the front display for a moment (the display's own volume scene:
	// a number on seg7, the stock rolling digits on orion). The ring stays for colour/animation.
	if a.front == nil {
		return
	}
	v.once.Do(func() { v.scene = a.front.Volume(a.bright.drive) })
	v.scene.Set(pct, edge)
	// Extend the bubble that is up rather than push it again: a new layer is a new top, and the
	// screen would fade it in from black on every step of the ring.
	if !a.stage.front.Keep(slotVolume, volumeBubbleTTL) {
		a.stage.front.Push(slotVolume, display.PrioLocal, volumeBubbleTTL, v.scene.Render)
	}
}

// unmute applies the configured unmute sequence (before any playback).
func (a *App) unmute() {
	for _, line := range a.prof.Audio.Unmute {
		if err := a.mixer.CSet(line); err != nil {
			a.log.Warn("unmute step failed", "line", line, "err", err)
		}
	}
}

// announce unmutes, then plays a local file; gain below 1 = that much quieter.
func (a *App) announce(path string, gain float64) {
	a.unmute()
	if err := a.player.Play(path, gain); err != nil {
		a.log.Warn("play", "path", path, "err", err)
	}
}
