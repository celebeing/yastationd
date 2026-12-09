package app

import "strconv"

// Two volumes (volume_split; docs/music-sources.md, "Two volumes"): the speaker's volume (Master)
// is what it says — replies, announcements, its sounds — and music (Music Assistant, a phone over
// Bluetooth) plays at a volume of its own under it, as on a phone: in the living room the answers
// loud and the music in the background. Music never plays louder than speech: its volume is a
// gain under Master, the square of its share like the Sendspin player's volume, applied where
// every source is ducked (mediaLoop). The keys and the ring move it while music plays and the
// assistant is quiet; otherwise they move the speaker's volume. A linked Music Assistant or
// phone slider is the music's volume then, not the speaker's.
//
// Soft replies (softreply.go) turn a dialog's own audio down under Master and leave Master alone.
// A speech volume that also went up (in a noisy room) would move Master: it will have to move the
// music's gain the other way, so the music stays where the owner put it.

// musicGain is music's gain under Master: 1 without volume_split.
func musicGain(split bool, level int) float32 {
	if !split {
		return 1
	}
	f := float32(clamp(level, 0, 100)) / 100
	return f * f
}

func hasVolumeSplit(a *App) bool { return a.cfg().VolumeSplit }

// musicFocus: the keys move the music's volume, not the speaker's — volume_split, music plays and
// the assistant is quiet.
func (v *volumeView) musicFocus(a *App) bool {
	return a.cfg().VolumeSplit && a.musicPlaying() && !a.assistantBusy()
}

// nudgeMusic moves the music's volume by percent and shows it.
func (v *volumeView) nudgeMusic(a *App, by int) {
	from := a.store.get().MusicLevel
	to := clamp(from+by, 0, 100)
	v.setMusic(a, to, nudgeEdge(from, to, by), true, true)
}

// setMusic sets the music's volume; show: the level on the front display (the keys, the ring);
// report: a linked Music Assistant or phone hears of it (not when it set it: an echo).
func (v *volumeView) setMusic(a *App, pct, edge int, show, report bool) {
	a.store.update(func(s *persistState) { s.MusicLevel = pct })
	a.publishState("music_volume", strconv.Itoa(pct))
	if report {
		a.reportMusicVolume(pct)
		a.reportBluetoothVolume(pct)
	}
	if show {
		v.show(a, pct, edge)
	}
}

// linkedLevel is what a linked Music Assistant or phone slider shows: the music's volume with
// volume_split, else the speaker's.
func (v *volumeView) linkedLevel(a *App) int {
	if a.cfg().VolumeSplit {
		return a.store.get().MusicLevel
	}
	return a.currentVolumePercent()
}
