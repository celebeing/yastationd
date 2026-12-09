package app

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/config"
	"github.com/celebeing/yastationd/yastationd/internal/hw"
	"github.com/celebeing/yastationd/yastationd/internal/pcm"
	"github.com/celebeing/yastationd/yastationd/internal/testutil"
)

func TestSoftShare(t *testing.T) {
	for _, tc := range []struct {
		what        string
		voice, room float64
		want        float64
	}{
		{"a low voice in a quiet room: all the way down", 46, 39, 1},
		{"an ordinary voice in a quiet room: not at all", 60, 39, 0},
		{"between low and ordinary: a part", 53, 39, 0.5},
		{"a low reading over noise is someone far away: not at all", 46, 50, 0},
		{"a low voice, the room half way to noisy: half", 46, 45, 0.5},
		{"a loud voice in a loud room: not at all", 70, 60, 0},
	} {
		if got := softShare(58, tc.voice, tc.room); math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("%s: voice %v, room %v: %v, want %v", tc.what, tc.voice, tc.room, got, tc.want)
		}
		if got := softShare(63, tc.voice+5, tc.room); math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("%s, a voice counting as low 5 dB higher: %v, want %v", tc.what, got, tc.want)
		}
	}
}

// softFor is a softReply that reads the given levels on a speaker whose volume is over dB above
// the quiet level.
func softFor(on bool, voice, room float64, known bool, over float64) *softReply {
	cfg := config.Default()
	cfg.SoftReply, cfg.SoftReplyFrom = on, 58
	return &softReply{cfg: func() *config.Config { return &cfg }, log: testutil.Log(),
		levels: func() (float64, float64, bool) { return voice, room, known },
		over:   func() float64 { return over }}
}

func TestSoftReplyLastsTheDialog(t *testing.T) {
	s := softFor(true, 45, 39, true, 12)
	if g := s.gain(false); g != 1 {
		t.Fatalf("before any wake word: gain %v", g)
	}
	s.heard()
	if g := s.gain(false); g != pcm.FromDB(-12) {
		t.Fatalf("a low voice in a quiet room: gain %v, want the quiet level's %v", g, pcm.FromDB(-12))
	}

	// a voice half way to ordinary is answered half way down
	s.levels = func() (float64, float64, bool) { return 53, 39, true }
	s.heard()
	if g := s.gain(false); math.Abs(g-pcm.FromDB(-6)) > 1e-9 {
		t.Errorf("a voice half way: gain %v, want %v", g, pcm.FromDB(-6))
	}
	// the volume is read when the sound plays: turned down to the quiet level, nothing is cut
	s.over = func() float64 { return 0 }
	if g := s.gain(false); g != 1 {
		t.Errorf("the volume at the quiet level: gain %v", g)
	}
	s.over = func() float64 { return -8 }
	if g := s.gain(false); g != 1 {
		t.Errorf("the volume under the quiet level: gain %v (an answer is never made louder)", g)
	}
	s.over = func() float64 { return 12 }

	// it runs out by itself, and an answer starting keeps the dialog's going
	s.until = time.Now().Add(time.Second)
	s.gain(true)
	if left := time.Until(s.until); left < softHold-time.Minute {
		t.Errorf("an answer started: it holds %v more, want about %v", left, softHold)
	}
	s.until = time.Now().Add(-time.Second)
	if g := s.gain(false); g != 1 {
		t.Errorf("after the hold: gain %v", g)
	}

	// the voice key starts a dialog with nothing to go by
	s.heard()
	s.forget()
	if g := s.gain(true); g != 1 {
		t.Errorf("after the voice key: gain %v", g)
	}

	// an ordinary voice next is answered at the speaker's volume
	s.heard()
	s.levels = func() (float64, float64, bool) { return 62, 39, true }
	s.heard()
	if g := s.gain(false); g != 1 {
		t.Errorf("an ordinary voice after a low one: gain %v", g)
	}
}

func TestSoftReplyOffOrUnknown(t *testing.T) {
	for what, s := range map[string]*softReply{
		"the setting off":                 softFor(false, 45, 39, true, 12),
		"levels not known":                softFor(true, 45, 39, false, 12),
		"an ordinary dialog":              softFor(true, 60, 45, true, 12),
		"the board's volume not in dB":    softFor(true, 45, 39, true, 0),
		"a speaker under its quiet level": softFor(true, 45, 39, true, -5),
	} {
		s.heard()
		if g := s.gain(true); g != 1 {
			t.Errorf("%s: gain %v", what, g)
		}
	}
}

// The speaker's volume against the quiet level, in dB, through the board's curve and volume_max.
func TestSoftReplyOverTheQuietLevel(t *testing.T) {
	a := newTestApp(t)
	a.prof.Audio.VolumeMax, a.prof.Audio.VolumeDB = 255, [2]float64{-55, 5}
	a.wire()
	over := a.volume.soft.over
	if d := over(); d != 0 {
		t.Errorf("no volume set yet: %v dB over", d)
	}
	set := func(pct, quiet int) {
		a.store.update(func(s *persistState) { s.Volume, s.QuietLevel = a.volScale().raw(pct), quiet })
	}
	set(80, 30)
	// a straight curve here: 80 % is raw 204, 30 % raw 77 (rounded), 60 dB over 255
	if d, want := over(), float64(204-77)*60/255; math.Abs(d-want) > 1e-9 {
		t.Errorf("80 %% over 30 %%: %v dB, want %v", d, want)
	}
	set(80, 80)
	if d := over(); d != 0 {
		t.Errorf("at the quiet level: %v dB over", d)
	}
	set(20, 30)
	if d := over(); d >= 0 {
		t.Errorf("20 %% against 30 %%: %v dB over, want under", d)
	}
	a.prof.Audio.VolumeDB = [2]float64{}
	set(80, 30)
	if d := over(); d != 0 {
		t.Errorf("a board with no dB range: %v dB over", d)
	}
}

// The quiet volume is an option beside the volume, there only with soft_reply.
func TestQuietVolumeOption(t *testing.T) {
	a := newTestApp(t, withConfig(func(c *config.Config) { c.SoftReply = true }))
	a.commands()["quiet_volume"]([]byte("25"))
	if l := a.store.get().QuietLevel; l != 25 {
		t.Fatalf("quiet_volume/set: %d", l)
	}
	if v := a.states.snapshot()["quiet_volume"].value; v != "25" {
		t.Fatalf("quiet_volume published %q", v)
	}
	off := newTestApp(t)
	if _, ok := off.commands()["quiet_volume"]; ok {
		t.Error("quiet_volume is a command without soft_reply")
	}
	if l := off.store.get().QuietLevel; l != 30 {
		t.Errorf("the quiet level's default: %d", l)
	}
}

func TestSoftLevels(t *testing.T) {
	r := newRoomSound(16000, 1, 0, func() bool { return false })
	feed := func(amp float64, blocks int) {
		for ; blocks > 0; blocks-- {
			var b []byte
			for i := 0; i < 320; i++ { // 20 ms at 16 kHz
				b = binary.LittleEndian.AppendUint16(b, uint16(int16(amp*math.Sin(2*math.Pi*1000*float64(i)/16000))))
			}
			r.feed(b)
		}
	}
	room, off := r, 100.0
	levels := softLevels(func() *roomSound { return room }, func() float64 { return off })

	feed(30, 20)
	if _, _, ok := levels(); ok {
		t.Error("known from less than a second of the room")
	}
	feed(30, 40) // a quiet room, then the wake word; no minute has closed yet (right after a start)
	feed(3000, 20)
	voice, noise, ok := levels()
	// 30 of 32768 is -63.8 dBFS as a sine's RMS, 3000 is -23.8
	if !ok || math.Abs(voice-76.2) > 1 || math.Abs(noise-36.2) > 1 {
		t.Fatalf("voice %v, room %v, known %v; want about 76, 36", voice, noise, ok)
	}

	// the last minute's median counts when it is louder than the last seconds (a pause in a noise)
	r.median, r.statAt = -50, time.Now()
	if _, noise, _ := levels(); math.Abs(noise-50) > 1e-9 {
		t.Errorf("room %v after a louder minute, want 50", noise)
	}
	r.statAt = time.Now().Add(-softRoomAge - time.Second) // but not an old one
	if _, noise, _ := levels(); math.Abs(noise-36.2) > 1 {
		t.Errorf("room %v with the minute's reading too old, want about 36", noise)
	}

	// a noise that has just started counts though the minute's median was quiet
	r.median, r.statAt = -64, time.Now()
	feed(1000, 90)
	feed(3000, 10)
	if _, noise, _ := levels(); math.Abs(noise-66.7) > 1 {
		t.Errorf("room %v with a new noise, want about 67", noise)
	}

	off = 0
	if _, _, ok := levels(); ok {
		t.Error("known without the mic's calibration")
	}
	off, room = 100, nil
	if _, _, ok := levels(); ok {
		t.Error("known without a room meter")
	}
}

// The dialog's sounds go out quieter (through aplay's stdin, scaled); another moment's sound and
// every sound with no cut play from their file as before.
func TestSoftReplyScalesTheDialogsSounds(t *testing.T) {
	bin := testutil.BinDir(t)
	got := filepath.Join(bin, "stdin")
	args := filepath.Join(bin, "args")
	testutil.FakeBin(t, bin, "aplay", "#!/bin/sh\necho \"$@\" >> "+args+"\ncat > "+got+".tmp\nmv "+got+".tmp "+got+"\n")
	testutil.FakeBin(t, bin, "amixer", "#!/bin/sh\nexit 0\n")
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))

	a := newTestApp(t, withCFW(), withSounds("hm"))
	a.mixer, a.player = hw.NewMixer("0"), &hw.Player{Device: "default"}
	file := filepath.Join(a.cfg().SysRoot, "cfw/sounds/hm.wav")
	sample := func(v int16) []byte { return binary.LittleEndian.AppendUint16(nil, uint16(v)) }
	os.WriteFile(file, pcm.WAV(sample(1000), 16000), 0o644)

	played := func(what, wantArgs string, want []byte) {
		t.Helper()
		testutil.Eventually(t, what, func() bool {
			b, _ := os.ReadFile(got)
			l, _ := os.ReadFile(args)
			return bytes.Equal(b, want) && string(l) == wantArgs+"\n"
		})
		os.Remove(got)
		os.Remove(args)
	}

	a.playSound(slotVoice, cue{name: "hm"})
	played("no cut: the file itself", "-q -D default "+file, nil)

	a.volume.soft.share, a.volume.soft.until = 1, time.Now().Add(time.Minute)
	a.volume.soft.over = func() float64 { return 6.0206 } // the quiet level is a half
	a.playSound(slotVoice, cue{name: "hm"})
	played("the dialog's sound, halved", "-q -D default", pcm.WAV(sample(500), 16000))
	a.playSound(soundSlot(slotVoice), cue{name: "hm"})
	played("its layered sound, halved", "-q -D default", pcm.WAV(sample(500), 16000))
	a.playSound(slotVoice, cue{name: "hm", phrase: true})
	played("its phrase, halved", "-q -D default", pcm.WAV(sample(500), 16000))

	a.playSound(slotNotify, cue{name: "hm"})
	played("another moment's sound: the file itself", "-q -D default "+file, nil)

	// a step's own volume is a share of the speaker's, squared; in the dialog the two multiply
	a.shows.runSteps(placeIn(slotNotify), []scenarioStep{{Sound: "hm", Volume: 50}}, "")
	played("a step at volume 50: a quarter", "-q -D default", pcm.WAV(sample(250), 16000))
	a.shows.runSteps(placeIn(slotNotify), []scenarioStep{{Phrase: "hm", Volume: 50}}, "")
	played("a phrase at volume 50", "-q -D default", pcm.WAV(sample(250), 16000))
	a.shows.runSteps(placeIn(slotVoice), []scenarioStep{{Sound: "hm", Volume: 50}}, "")
	played("at volume 50 in a soft dialog: an eighth", "-q -D default", pcm.WAV(sample(125), 16000))
	a.shows.runSteps(placeIn(slotNotify), []scenarioStep{{Sound: "hm", Volume: 100}}, "")
	played("a step at volume 100: the file itself", "-q -D default "+file, nil)
}

func TestCueGain(t *testing.T) {
	for vol, want := range map[int]float64{0: 1, 100: 1, 150: 1, -5: 1, 50: 0.25, 10: 0.01} {
		if got := (cue{volume: vol}).gain(); math.Abs(got-want) > 1e-12 {
			t.Errorf("volume %d: gain %v, want %v", vol, got, want)
		}
	}
}
