package app

import (
	"strings"
	"sync"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/hw"
	"github.com/celebeing/yastationd/yastationd/internal/wyoming"
)

// Push-to-talk: the voice key starts an Assist pipeline at STT on HA's satellite connection and
// streams the mic until HA has a transcript (its VAD decides when we stopped talking), an error
// arrives, the key is pressed again, or maxListen passes. A wake word starts the same session.

const (
	maxListen = 30 * time.Second
	// HA sends `transcribe` when its STT stage starts. Without it within sttStartWait, HA didn't
	// really start the run (seen on-device: after a run was cancelled mid-LLM, every later
	// run-pipeline "finished" at once) — end the session instead of streaming into nothing.
	sttStartWait = 4 * time.Second
	// After the transcript HA works on the answer (LLM, tools) and has no timeout of its own: it
	// waits as long as we answer its pings (docs/voice-slow-replies.md). So the reply's deadline
	// is ours (Config.ReplyTimeout); past slowReplyAfter the "thinking" indication turns into the
	// slower "waiting" one, so a long wait still looks alive.
	slowReplyAfter = 10 * time.Second
	// A run-pipeline while HA still runs one wedges HA's satellite (its stale run-end resets the
	// new run's state: every later run hangs in STT). The only clean cancel is dropping the
	// connection: HA cancels the run at once and reconnects after ~3 s. A wake that interrupts a
	// pending reply buffers the speech meanwhile, for up to reconnectWait.
	reconnectWait = 8 * time.Second
	// Wedge watchdog: we heard speech, but HA sent no voice-started this long into the session.
	wedgeWait = 8 * time.Second
	// "Speech heard": the session's loud level this far above its floor.
	wedgeSpeechDB = 12
)

type voiceSession struct {
	conn      *wyoming.Conn
	unsub     func()
	once      sync.Once
	done      chan struct{}
	started   chan struct{} // closed when HA signals its STT started
	sttOnce   sync.Once
	speech    chan struct{} // closed when HA's VAD heard speech (voice-started)
	speechOne sync.Once
	lvl       hw.LevelMeter // what we sent, to judge mic gain
	src       string        // what started it (srcKey, srcWake, srcFollow)
	take      *voiceTake    // its voiceprint (voice ID; nil when off)
}

// heldWake is a wake word that interrupted a pending reply: its speech is buffered while the
// connection is dropped and HA reconnects, then streamed ahead of the live audio.
type heldWake struct {
	mu    sync.Mutex
	buf   [][]byte
	sink  func([]byte) // set once the new session runs: forwards live audio
	unsub func()
	timer *time.Timer
	take  *voiceTake // the voiceprint of the wake word's voice (voice ID; nil when off)
	// ignored is called when voice ID drops the request as a guest's (voiceGate); nil = nothing.
	ignored func()
}

// drop gives up on the held speech: no session will take it.
func (h *heldWake) drop() {
	if h.unsub != nil {
		h.unsub()
	}
	h.take.end()
}

func (h *heldWake) add(pcm []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.sink != nil {
		h.sink(pcm)
		return
	}
	if len(h.buf) < 1000 { // about 20 s of the VQE's 20 ms reads: far beyond reconnectWait
		h.buf = append(h.buf, append([]byte(nil), pcm...))
	}
}

// attach sends what was buffered through sink, then forwards live audio to it.
func (h *heldWake) attach(sink func([]byte)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, b := range h.buf {
		sink(b)
	}
	h.buf, h.sink = nil, sink
}

// Session sources.
const (
	srcKey    = "key"    // the voice key (push-to-talk)
	srcWake   = "wake"   // the wake word
	srcFollow = "follow" // dialog follow-up after a reply
)

// startListening begins a session. A key press during a session ends it instead; a wake or
// follow-up during one is ignored.
func (s *satellite) startListening(src string) { s.startListeningWith(src, nil, src == srcFollow) }

// startListeningWith starts a session; with held it streams held's buffered speech first and
// then held's live audio (a wake that interrupted a pending reply).
func (s *satellite) startListeningWith(src string, held *heldWake, dialogFollow bool) {
	a := s.a
	a.yieldVideo("voice") // its sound would drown the request
	drop := func() {      // not starting: the held speech goes nowhere
		if held != nil {
			held.drop()
		}
	}
	s.mu.Lock()
	if v := s.listen; v != nil {
		s.mu.Unlock()
		drop()
		if src == srcKey {
			s.stopListening(v, "key pressed again")
		}
		return
	}
	c := s.main
	s.mu.Unlock()

	if a.micMuted() {
		drop()
		a.hook("voice_muted")
		return
	}
	if c == nil {
		drop()
		a.log.Warn("voice: no HA satellite connection")
		a.voiceUnavailable()
		return
	}
	v := &voiceSession{conn: c, done: make(chan struct{}), started: make(chan struct{}), speech: make(chan struct{}), src: src}
	s.mu.Lock()
	s.listen = v
	s.mu.Unlock()
	s.setAwaiting(false) // a new session supersedes a reply still pending

	a.log.Info("voice: listening", "src", src)
	if src == srcKey {
		a.volume.soft.forget() // no wake word to go by
	}
	a.moment(slotVoice, "listening", stageTTL)
	if src == srcWake { // lets HA show which wake word started the run
		c.Send(wyoming.Detection("alisa"))
	}
	c.Send(wyoming.RunPipeline("asr", "tts"))
	mic := wyoming.AudioFormat{Rate: hw.MicOutRate, Width: 2, Channels: 1}
	c.Send(wyoming.AudioStart(mic))
	start := time.Now()
	send := func(pcm []byte) {
		v.lvl.Add(pcm)
		c.Send(wyoming.AudioChunk(mic, time.Since(start).Milliseconds(), pcm))
	}
	if held != nil {
		held.attach(send)
		v.unsub = held.unsub
		v.take = held.take
	} else {
		v.unsub = a.wakeAudio(nil, send)
	}
	if v.take == nil {
		v.take = a.voiceTakeAt(nil, src)
	}
	if timeout := a.cfg().FollowUpListenTimeout; dialogFollow && timeout > 0 {
		time.AfterFunc(timeout, func() { s.expireFollowUp(v) })
	}
	go func() {
		select {
		case <-v.done:
			return
		case <-v.started:
		case <-time.After(sttStartWait):
			s.stopListening(v, "HA did not start STT")
			a.hook("voice_error")
			return
		}
		select {
		case <-v.done:
			return
		case <-v.speech:
		case <-time.After(wedgeWait):
			if st := v.lvl.Stats(); st.LoudDBFS-st.FloorDBFS > wedgeSpeechDB {
				// HA took the run but ignores the audio: its satellite is wedged. Only a new
				// connection clears it.
				s.stopListening(v, "HA ignores our speech: satellite looks wedged")
				s.dropConn("wedged satellite")
				a.hook("voice_error")
				return
			}
		}
		select {
		case <-v.done:
		case <-time.After(maxListen - wedgeWait):
			s.stopListening(v, "timeout")
		}
	}()
}

// speechStarted marks HA's VAD hearing speech in c's session (voice-started).
func (s *satellite) speechStarted(c *wyoming.Conn) {
	s.mu.Lock()
	v := s.listen
	s.mu.Unlock()
	if v != nil && v.conn == c {
		v.speechOne.Do(func() { close(v.speech) })
	}
}

// expireFollowUp ends a dialog follow-up in which no speech began within
// follow_up_listen_timeout: as «стоп» does (abortListening), by dropping HA's connection, the
// only clean cancel of its run; HA reconnects within ~3 s. A session that heard speech, has
// ended, or was replaced by another is left alone.
func (s *satellite) expireFollowUp(v *voiceSession) {
	select {
	case <-v.speech:
		return
	case <-v.done:
		return
	default:
	}
	s.mu.Lock()
	cur := s.listen == v
	s.mu.Unlock()
	if !cur {
		return
	}
	s.a.shows.unexpress(slotVoice)
	s.dropConn("follow-up: no speech")
	s.stopListening(v, "follow-up: no speech")
}

// dropConn closes HA's satellite connection: HA cancels the run in flight and reconnects
// within ~3 s (OnDisconnect clears our side).
func (s *satellite) dropConn(why string) {
	s.mu.Lock()
	c := s.main
	s.mu.Unlock()
	if c != nil {
		s.a.log.Info("wyoming: dropping HA's connection", "why", why)
		s.mu.Lock()
		s.dropped = time.Now()
		s.mu.Unlock()
		c.Discard()
	}
}

// dropGrace: after the speaker dropped HA's connection itself (a cancel), HA takes 10–15 s to
// connect again (seen 2026-12-24); until this has passed that is no lost link to show.
const dropGrace = 30 * time.Second

// linkUp: HA's satellite connection is up, or the speaker dropped it itself less than dropGrace ago.
func (s *satellite) linkUp() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.main != nil || (!s.dropped.IsZero() && time.Since(s.dropped) < dropGrace)
}

// abortListening: «стоп» while we listen ends the session at once, whatever started it: drop the
// connection before HA turns the speech into a request (it took a lone "Stop." for "cancel the
// timers"). With the playback stop and the pending-reply cancel (onCommand), «стоп» ends a voice
// session in every phase.
func (s *satellite) abortListening(why string) bool {
	s.mu.Lock()
	v := s.listen
	s.mu.Unlock()
	if v == nil {
		return false
	}
	s.dropConn(why)
	s.stopListening(v, why)
	return true
}

// cancelReply gives up on the pending reply (timeout or «стоп»): drop the connection, which is
// the only clean cancel. Whatever HA already started (a tool call, an automation) still runs.
func (s *satellite) cancelReply(why string) {
	// The flag, not the clock: the deadline timer fires exactly at awaitUntil, where
	// awaitingReply() already reads false.
	s.mu.Lock()
	pending := !s.awaitUntil.IsZero()
	s.mu.Unlock()
	if !pending {
		return
	}
	s.a.log.Info("voice: giving up on the reply", "why", why)
	s.setAwaiting(false)
	s.dropConn("reply cancelled: " + why)
}

// answerAfterRun: how long after a run with no reply HA's audio still counts as its answer.
const answerAfterRun = 5 * time.Second

// noReply: HA says its run ended with nothing to say. An empty response sends nothing over Wyoming
// after the transcript (no tts, and run-end stays inside HA), so the speaker cannot tell it from a
// slow reply; HA's automation sends reply/set "none" when its satellite goes idle from processing.
// The wait ends quietly: no moment, no connection drop (the run is over), music comes back up.
//
// The automation behind such a request often answers by itself, with an announcement a moment
// later («спокойной ночи» → "good night"): for answerAfterRun that audio is the request's answer
// (no chimes around it, as quiet as the request asked), not an announcement.
func (s *satellite) noReply() {
	s.mu.Lock()
	pending := !s.awaitUntil.IsZero()
	if pending {
		s.answerBy = time.Now().Add(answerAfterRun)
	}
	s.mu.Unlock()
	if !pending {
		return
	}
	s.a.log.Info("voice: HA ended the run with no reply")
	s.setAwaiting(false)
	s.a.shows.unexpress(slotVoice)
}

// onReply: reply/set. "none" = HA's run ended without a reply (noReply).
func (s *satellite) onReply(p []byte) {
	switch v := strings.TrimSpace(string(p)); {
	case s == nil:
	case strings.EqualFold(v, "none"):
		s.noReply()
	default:
		s.a.log.Warn("reply: unknown payload", "payload", v)
	}
}

// interruptForWake: a wake word while a reply is pending. Buffer the speech, drop the
// connection (a new run on it would wedge HA's satellite), and start the session as soon as HA
// is back (OnEvent run-satellite calls resumeHeldWake).
func (s *satellite) interruptForWake(h *heldWake) {
	a := s.a
	s.mu.Lock()
	if s.held != nil {
		s.mu.Unlock()
		h.drop()
		return
	}
	// (the timer is set before the held wake is published: resumeHeldWake stops it)
	h.timer = time.AfterFunc(reconnectWait, func() {
		s.mu.Lock()
		mine := s.held == h
		if mine {
			s.held = nil
		}
		s.mu.Unlock()
		if mine {
			h.drop()
			a.log.Warn("voice: HA did not come back after the interrupt")
			a.hook("voice_error")
		}
	})
	s.held = h
	s.mu.Unlock()
	a.moment(slotVoice, "listening", stageTTL)
	s.setAwaiting(false)
	s.dropConn("wake word interrupts a pending reply")
}

// resumeHeldWake starts the interrupted session on HA's new connection.
func (s *satellite) resumeHeldWake() {
	s.mu.Lock()
	h := s.held
	s.held = nil
	s.mu.Unlock()
	if h == nil {
		return
	}
	h.timer.Stop()
	s.a.log.Info("voice: HA is back, starting the interrupting session")
	s.startListeningWith(srcWake, h, false)
}

// sttStarted marks c's session as acknowledged by HA (transcribe / voice-started).
func (s *satellite) sttStarted(c *wyoming.Conn) {
	s.mu.Lock()
	v := s.listen
	s.mu.Unlock()
	if v != nil && v.conn == c {
		v.sttOnce.Do(func() { close(v.started) })
	}
}

// A reply is pending from the transcript until HA's audio starts, an error, a new session, a
// pause or a disconnect, or our own deadline (Config.ReplyTimeout), which cancels it.
func (s *satellite) setAwaiting(on bool) {
	s.mu.Lock()
	s.awaitGen++
	gen := s.awaitGen
	if !on {
		s.awaitUntil = time.Time{}
		s.mu.Unlock()
		return
	}
	timeout := s.a.cfg().ReplyTimeout
	s.awaitSince = time.Now()
	s.awaitUntil = s.awaitSince.Add(timeout)
	s.mu.Unlock()
	still := func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.awaitGen == gen && !s.awaitUntil.IsZero()
	}
	time.AfterFunc(slowReplyAfter, func() {
		if still() {
			s.a.moment(slotVoice, "waiting", timeout)
		}
	})
	time.AfterFunc(timeout, func() {
		if still() {
			s.cancelReply("no reply in " + timeout.String())
			s.a.hook("reply_timeout")
		}
	})
}

// pendingStage is the stage a pending reply shows now: "thinking", "waiting" once it has taken
// slowReplyAfter, "" when no reply is pending.
func (s *satellite) pendingStage() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if s.awaitUntil.IsZero() || !now.Before(s.awaitUntil) {
		return ""
	}
	if now.Sub(s.awaitSince) >= slowReplyAfter {
		return "waiting"
	}
	return "thinking"
}

func (s *satellite) awaitingReply() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.awaitUntil.IsZero() && time.Now().Before(s.awaitUntil)
}

// inDialog: a voice session, a reply being computed, or HA audio streaming to us (including
// while the jitter buffer waits, when nothing plays yet).
func (s *satellite) inDialog() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listen != nil || s.cur != nil || s.held != nil ||
		(!s.awaitUntil.IsZero() && time.Now().Before(s.awaitUntil))
}

// stopListening ends v (idempotent): mic off, audio-stop to HA.
func (s *satellite) stopListening(v *voiceSession, why string) {
	v.once.Do(func() {
		s.mu.Lock()
		if s.listen == v {
			s.listen = nil
		}
		s.mu.Unlock()
		v.unsub()
		v.conn.Send(wyoming.Event{Type: wyoming.TypeAudioStop})
		close(v.done)
		s.a.voiceFinal(v.take)
		st := v.lvl.Stats()
		s.a.log.Info("voice: stopped listening", "why", why, "secs", st.Seconds,
			"peak_dbfs", st.PeakDBFS, "loud_rms_dbfs", st.LoudDBFS, "floor_rms_dbfs", st.FloorDBFS)
	})
}

// noteTranscript keeps HA's transcript with c's session's voiceprint (voice ID's log).
func (s *satellite) noteTranscript(c *wyoming.Conn, text string) {
	s.mu.Lock()
	v := s.listen
	s.mu.Unlock()
	if v != nil && v.conn == c {
		v.take.noteTranscript(text)
	}
}

// endListeningOn stops the session if it runs on c (transcript/error/disconnect from HA).
func (s *satellite) endListeningOn(c *wyoming.Conn, why string) {
	s.mu.Lock()
	v := s.listen
	s.mu.Unlock()
	if v != nil && v.conn == c {
		s.stopListening(v, why)
	}
}
