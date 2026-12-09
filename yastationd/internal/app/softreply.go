package app

import (
	"log/slog"
	"math"
	"sync"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/config"
	"github.com/celebeing/yastationd/yastationd/internal/pcm"
)

// Soft replies (soft_reply; docs/soft-reply.md): a request said quietly in a quiet room is
// answered quieter than the speaker's volume, so the listening sound and the answer do not shout
// over a voice kept low at night. The speaker has two volumes then: its own, the top, for an
// ordinary voice, and a quiet level (the quiet_volume option) for a low one, with every voice between
// answered between. A speaker already at or under the quiet level changes nothing.
//
// The wake word gives the two readings, both from the raw mic channel the room sound sensors use,
// in dB SPL: how loud «Алиса» was and how loud the room is. How far down the answer goes is decided
// there, once, and kept for the whole dialog (its sounds, the answer, the follow-ups), so the level does not move
// under a conversation. The mic's own noise hides how quiet a quiet room is (its floor reads
// 37-40 dB SPL in dead silence and in an ordinary evening alike), so the room's level only says
// "not noisy": the voice decides how much.

const (
	// The voice: «Алиса» at soft_reply_from or louder is an ordinary voice (no cut), softVoiceSpan
	// under it a voice kept low (all the way down). The key's default, 55, is from the readings in
	// docs/soft-reply.md: an ordinary voice anywhere in a room reads 52-57, a very quiet one 46-51.
	softVoiceSpan = 10.0
	// The room: at softRoomQuiet or under it is quiet (the voice decides alone), at softRoomNoisy
	// or over there is no cut, whatever the voice: a low reading over noise is someone far away.
	softRoomQuiet = 42.0
	softRoomNoisy = 48.0

	softRoomSpan = 2 * time.Second // the room just before the wake word: a noise that has just started
	softRoomAge  = 3 * time.Minute // an older reading of the room says nothing
	softHold     = 5 * time.Minute // a dialog's cut lasts this long after its last answer started
)

// softShare is how far the answer to a wake word of level voice in a room of level room (both dB
// SPL) goes from the speaker's volume (0) down to the quiet level (1), a voice under from
// starting the way down.
func softShare(from, voice, room float64) float64 {
	return ramp(voice, from, from-softVoiceSpan) * ramp(room, softRoomNoisy, softRoomQuiet)
}

// ramp is 0 at v = zero and beyond, 1 at v = one and beyond, a straight line between.
func ramp(v, zero, one float64) float64 {
	return math.Max(0, math.Min(1, (v-zero)/(one-zero)))
}

// softLevels reads softReply's levels off the room sound meter (nil: none runs) with the mic's
// calibration (0: the levels are not in dB SPL, so they say nothing here).
func softLevels(room func() *roomSound, splOffset func() float64) func() (voice, noise float64, ok bool) {
	return func() (float64, float64, bool) {
		r, off := room(), splOffset()
		if r == nil || off == 0 {
			return 0, 0, false
		}
		voice, _, heard := r.peak(arbWakeSpan, arbLoudest)
		noise, measured := r.noise(softRoomSpan, softRoomAge)
		return voice + off, noise + off, heard && measured
	}
}

func hasSoftReply(a *App) bool { return a.cfg().SoftReply }

// softReply keeps how quietly the dialog going on is answered.
type softReply struct {
	cfg func() *config.Config
	log *slog.Logger
	// levels: the wake word just heard and the room, dB SPL; ok false when they are not known
	// (no mic levels, no calibration, the room not measured lately).
	levels func() (voice, room float64, ok bool)
	// over: how many dB the speaker's volume now is above the quiet level (the quiet_volume
	// option); 0 or less when it is at or under it, or the board's volume is not known in dB.
	over func() float64

	mu    sync.Mutex
	share float64   // of the way down to the quiet level, 0 = none
	until time.Time // it holds until then
}

// heard: the wake word was heard; decides how quietly the dialog it starts is answered.
func (s *softReply) heard() {
	cfg := s.cfg()
	if !cfg.SoftReply {
		return
	}
	share := 0.0
	voice, room, ok := s.levels()
	if ok {
		share = softShare(float64(cfg.SoftReplyFrom), voice, room)
	}
	s.mu.Lock()
	s.share, s.until = share, time.Now().Add(softHold)
	s.mu.Unlock()
	s.log.Info("soft reply", "voice", round1(voice), "room", round1(room), "known", ok,
		"share", math.Round(share*100)/100, "cut_db", round1(share*math.Max(0, s.over())))
}

// forget: a dialog started without a wake word (the voice key): nothing says how to answer.
func (s *softReply) forget() {
	s.mu.Lock()
	s.share, s.until = 0, time.Time{}
	s.mu.Unlock()
}

// gain is the factor on the dialog's sounds now: 1 = as they are. The volume is read here, so
// a volume key pressed during the dialog counts. answer: the answer itself starts, so the dialog
// goes on (a follow-up, its closing sound).
func (s *softReply) gain(answer bool) float64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if s.share <= 0 || now.After(s.until) {
		return 1
	}
	if answer {
		s.until = now.Add(softHold)
	}
	cut := s.share * s.over()
	if cut <= 0 {
		return 1
	}
	return pcm.FromDB(-cut)
}
