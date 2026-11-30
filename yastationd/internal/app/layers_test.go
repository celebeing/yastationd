package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/celebeing/yastationd/yastationd/internal/pcm"
)

// A picture-only pack's call keeps the built-in ring tone and ring (Station 3, 2026-11-11: a
// drawn-faces pack set call_incoming to its "ringing" animation alone, and the call rang
// silently); a pack that empties a surface on purpose gets it empty.
func TestLayersPerSurface(t *testing.T) {
	a := pixelPackApp(t)
	os.WriteFile(filepath.Join(a.cfg().SysRoot, "cfw/sounds/calls_ringing_incoming.wav"), pcm.WAV(make([]byte, 3200), 16000), 0o644)
	os.WriteFile(filepath.Join(a.cfg().SysRoot, "cfw/sounds/calls_connected.wav"), pcm.WAV(make([]byte, 3200), 16000), 0o644)
	dir := filepath.Join(a.packs.dir("faces"), "anims", "pixels-21x12")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "ringing.led"), []byte(ledFrame()), 0o644)
	os.WriteFile(filepath.Join(a.packs.dir("faces"), "pack.json"), []byte(`{"id": "faces", "name": "Faces",
		"moments": {"pixels-21x12": {
			"call_incoming": ["ringing"],
			"call_connected": [{"steps": [{"anim": "ringing", "sound": "none", "ring": "none", "hold": true}]}]}}}`), 0o644)
	a.packs.load()
	c := *a.cfg()
	c.Themes = []string{"faces"}
	a.conf.Store(&c)
	a.refreshPackAnims()

	layers := a.shows.theme.layers("call_incoming")
	s, ok := a.shows.lib.firstAvailable(layers[0])
	if !ok || s.Ref != "ringing" {
		t.Fatalf("top: %+v %v", s, ok)
	}
	ring, sound := a.shows.theme.layered(layers, 0, s)
	if ring != "call_ringing" || len(sound) != 1 || sound[0].Sound != "calls_ringing_incoming|notification_sound" || !sound[0].Hold {
		t.Fatalf("the ring %q and the sound %+v from below", ring, sound)
	}
	if shown, _ := a.fire("call_incoming"); !shown || !a.stage.ring.Has("intercom") || !a.stage.front.Has("intercom") {
		t.Fatal("the picture or the ring did not show")
	}
	a.endHook("call_incoming")
	left := a.shows.seqs.running(soundSlot("intercom"))
	if left || a.stage.ring.Has("intercom") {
		t.Fatal("the layered ring tone or ring outlived the moment")
	}

	layers = a.shows.theme.layers("call_connected")
	s, _ = a.shows.lib.firstAvailable(layers[0])
	if ring, sound := a.shows.theme.layered(layers, 0, s); ring != "" || sound != nil {
		t.Fatalf("emptied on purpose, yet got the ring %q and the sound %+v", ring, sound)
	}
}
