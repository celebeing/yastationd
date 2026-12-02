package app

import (
	"testing"

	"github.com/celebeing/yastationd/yastationd/internal/config"
)

func TestMusicGain(t *testing.T) {
	if g := musicGain(false, 10); g != 1 {
		t.Errorf("one volume: gain %v", g)
	}
	for _, c := range []struct {
		level int
		want  float32
	}{{100, 1}, {50, 0.25}, {0, 0}, {150, 1}} {
		if g := musicGain(true, c.level); g != c.want {
			t.Errorf("music at %d: gain %v, want %v", c.level, g, c.want)
		}
	}
}

// With two volumes the keys move the music's while music plays and the assistant is quiet.
func TestKeysMoveTheMusicVolume(t *testing.T) {
	a := newExpressApp(t)
	c := config.Default()
	c.VolumeSplit = true
	a.conf.Store(&c)
	a.sat = &satellite{a: a}
	ma := &fakeSource{n: "music_assistant", on: true}
	a.media.add(ma)
	a.store.update(func(s *persistState) { s.MusicLevel = 60 })

	a.nudgeVolume(-1) // one key press: 5 %
	if l := a.store.get().MusicLevel; l != 55 {
		t.Fatalf("a key over music: music volume %d, want 55", l)
	}
	if v := a.states.snapshot()["music_volume"].value; v != "55" {
		t.Fatalf("music_volume published %q", v)
	}
	a.nudgePercent(+50) // the ring, past the top
	if l := a.store.get().MusicLevel; l != 100 {
		t.Fatalf("the ring over music: %d", l)
	}
	a.commands()["music_volume"]([]byte("30")) // HA's slider
	if l := a.store.get().MusicLevel; l != 30 {
		t.Fatalf("music_volume/set: %d", l)
	}

	// the assistant busy, or no music, or one volume: the speaker's volume, not the music's
	a.sat.setAwaiting(true)
	if a.volume.musicFocus(a) {
		t.Error("the keys move the music while a reply is pending")
	}
	a.sat.setAwaiting(false)
	ma.on = false
	if a.volume.musicFocus(a) {
		t.Error("the keys move the music with no music playing")
	}
	ma.on = true
	c.VolumeSplit = false
	a.conf.Store(&c)
	if a.volume.musicFocus(a) {
		t.Error("the keys move the music with one volume")
	}
	if _, ok := a.commands()["music_volume"]; ok {
		t.Error("music_volume is a command with one volume")
	}
}
