package app

import (
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/wake"
)

// Wake word («Алиса», vendor spotter + VQE in a child process) and the local command reflexes.

// newSpotter builds the spotter if enabled and its binary is present; nil otherwise.
func (a *App) newSpotter() *wake.Spotter {
	c := a.cfg()
	if !c.WakeEnabled {
		return nil
	}
	if _, err := os.Stat(c.Path(c.SpotterBin)); err != nil {
		a.log.Warn("wake word disabled: spotter binary missing", "path", c.SpotterBin)
		return nil
	}
	w := a.prof.Wake
	if w.VQEPreset == "" || w.Model == "" || len(w.Mics) == 0 {
		a.log.Warn("wake word disabled: board profile has no wake.vqe_preset/model/mics", "board", a.prof.Name)
		return nil
	}
	args := []string{"serve", "-P", w.VQEPreset, "-N", strconv.Itoa(a.prof.Mic.Channels), "-M", joinInts(w.Mics)}
	if len(w.Refs) > 0 { // multi-ref preset (orion's 7 speaker refs), in VQE order
		args = append(args, "-Q", joinInts(w.Refs))
	} else {
		args = append(args, "-R", strconv.Itoa(w.Ref))
	}
	// The VQE's models (the call mode's neural noise reducer, docs/intercom.md): ours under
	// <cfw>/vendor/vqe_models when a model is there (`make vqe-models`: a bergamot whose firmware
	// lacks it, pickle), else the firmware's own (orion 3.21 ships noise_reducer/model.nnet, the
	// name its library loads). A directory without the model would leave the VQE without it.
	models := c.VQEModels
	if models == "" {
		if d := a.prof.Platform.CFWRoot + "/vendor/vqe_models"; fileExists(c.Path(d + "/noise_reducer/model.nnet")) {
			models = d
		}
	}
	if models != "" {
		args = append(args, "-m", models)
	}
	args = append(args, "-a", w.Model)
	if w.CommandModel != "" {
		args = append(args, "-k", w.CommandModel)
	}
	return &wake.Spotter{
		Bin:     c.Path(c.SpotterBin),
		Args:    args,
		Env:     []string{"LD_LIBRARY_PATH=" + w.Libs},
		Log:     a.log,
		OnEvent: a.onWakeEvent,
	}
}

func joinInts(v []int) string {
	s := make([]string, len(v))
	for i, n := range v {
		s[i] = strconv.Itoa(n)
	}
	return strings.Join(s, ",")
}

func (a *App) onWakeEvent(ev wake.Event) {
	switch ev.Kind {
	case wake.KindWake:
		if a.cfg().WakeCapture {
			a.captureWake(ev)
		}
		switch {
		case a.micMuted():
			a.log.Info("wake: ignored, mic muted")
		case a.icRinging() || a.icInCall():
			// During a call «Алиса» only opens a short window for a command (docs/intercom.md):
			// no Assist session, nothing leaves the speaker.
			a.log.Info("wake: intercom command window", "phrase", ev.Phrase)
			a.icWoke()
		case a.speaking():
			// No verified AEC yet: our own playback (e.g. TTS saying «Алиса») must not wake us.
			a.log.Info("wake: ignored while playing", "phrase", ev.Phrase)
		case a.sat.awaitingReply():
			// A run-pipeline now would wedge HA's satellite; see interruptForWake.
			if a.cfg().WakeWhileWaiting == "interrupt" {
				a.log.Info("wake: interrupting the pending reply", "phrase", ev.Phrase)
				a.interruptWithWake(a.holdWake(ev))
			} else {
				a.log.Info("wake: ignored, HA is still answering the previous request")
				a.hook("wake_busy")
			}
		default:
			a.log.Info("wake: detected", "phrase", ev.Phrase, "at", ev.At)
			a.media.duckNow()
			a.volume.soft.heard()
			if a.arbitrationOn() {
				a.arbitrateWake(ev) // the loudest of the speakers that heard it answers
				return
			}
			a.startWake(ev)
		}
	case wake.KindCommand:
		if a.timers.alarmRinging() { // a «стоп» that did not stop a timer is diagnosed from these
			a.log.Info("alarm: command heard", "phrase", ev.Phrase, "at", ev.At)
		}
		a.onCommand(ev.Phrase)
	default:
		if a.timers.alarmRinging() {
			a.log.Info("alarm: near miss", "kind", ev.Kind, "phrase", ev.Phrase, "at", ev.At)
			// The beep sits on the mics: a «стоп» over it often scores just under the threshold
			// (seen 2026-11-05: a near miss, then a hit 2.4 s later). While it rings, a near miss of
			// a stop word stops it; a wrong one costs only the ringing.
			if ev.Kind == wake.KindNearCommand && isStop(ev.Phrase) {
				a.log.Info("alarm: stopped by a near «стоп»")
				a.stopAlarm()
			}
		} else {
			a.log.Debug("wake: near miss", "kind", ev.Kind, "phrase", ev.Phrase)
		}
		if ev.Kind == wake.KindNearWake {
			a.lastSubhit.Store(&ev)
		}
	}
}

// startWake starts the session for a wake word ev; startWakeWith with the speech held meanwhile.
func (a *App) startWake(ev wake.Event) { a.startWakeWith(a.holdWake(ev)) }

// holdWake starts keeping the speech after the wake word ev, and its voiceprint when voice ID is on.
func (a *App) holdWake(ev wake.Event) *heldWake {
	h := &heldWake{take: a.voiceTakeAt(&ev, srcWake)}
	h.unsub = a.wakeAudio(&ev, h.add)
	return h
}

// interruptWithWake: a wake word while a reply is pending cuts the reply and starts a new
// session (satellite.interruptForWake), through voice ID's check like any wake word: a guest's
// leaves the pending reply alone.
func (a *App) interruptWithWake(held *heldWake) {
	held.ignored = func() {
		// the voice_guest moment has the slot for errorTTL; then, with the reply still coming and no
		// later wake word being judged, the stage the gate's indication took the place of
		gate := a.voiceGates.Load()
		time.AfterFunc(errorTTL, func() {
			if stage := a.sat.pendingStage(); stage != "" && a.voiceGates.Load() == gate {
				a.sat.voiceStage(stage)
			}
		})
	}
	a.voiceGate(held, func() {
		if !a.sat.awaitingReply() { // answered or given up while the voice was checked
			held.drop()
			a.log.Info("wake: the reply is no longer pending, nothing to interrupt")
			return
		}
		a.publishButton("wake_word")
		a.sat.interruptForWake(held)
	})
}

// startWakeWith starts the wake word's session, through voice ID's check when guests are ignored.
func (a *App) startWakeWith(held *heldWake) {
	a.voiceGate(held, func() {
		a.publishButton("wake_word")
		a.sat.startListeningWith(srcWake, held, false)
	})
}

// speaking: our speaker is busy (local playback, a Wyoming stream from HA, or the alarm).
func (a *App) speaking() bool {
	if a.playing.Load() {
		return true
	}
	a.timers.mu.Lock()
	ringing := a.timers.alarm != nil
	a.timers.mu.Unlock()
	return ringing
}

// onCommand handles a command-spotter phrase. Commands are armed only while we're making
// sound — that's when "стоп"/"громче" are meant for the speaker, and it keeps false accepts
// from household talk out of the rest of the day.
func (a *App) onCommand(phrase string) {
	if a.icCommand(phrase) {
		return
	}
	if isStop(phrase) && a.sat.abortListening("«"+phrase+"»") {
		a.log.Info("command: session cancelled", "phrase", phrase)
		a.hook("voice_cancelled")
		return
	}
	if !a.speaking() {
		// While a reply is pending, «стоп» gives up on it (the request, not the speaker).
		if a.sat.awaitingReply() && isStop(phrase) {
			a.log.Info("command: cancel the pending reply", "phrase", phrase)
			a.sat.cancelReply("«" + phrase + "»")
			a.hook("voice_cancelled")
			return
		}
		a.log.Debug("command ignored (not playing)", "phrase", phrase)
		return
	}
	a.log.Info("command", "phrase", phrase)
	switch p := strings.ToLower(phrase); {
	case isStop(p) || p == "пауза":
		a.sat.mu.Lock()
		a.sat.follow = false // "стоп" during a question means: don't ask me
		a.sat.mu.Unlock()
		a.stopAlarm()
		a.player.Stop()
	case p == "громче":
		a.nudgeVolume(+2 * a.cfg().VolumeStep)
	case p == "тише":
		a.nudgeVolume(-2 * a.cfg().VolumeStep)
	default:
		a.log.Info("command not mapped", "phrase", phrase)
	}
}

func isStop(phrase string) bool {
	switch strings.ToLower(phrase) {
	case "стоп", "хватит", "отмена", "выключись":
		return true
	}
	return false
}

// defaultPrerollMs: preroll_ms when neither the config nor the board profile sets one.
const defaultPrerollMs = 300

// prerollLead: the config's preroll_ms, else the board's (wake.preroll_ms), else the default.
func (a *App) prerollLead() time.Duration {
	ms := a.cfg().PrerollMs
	if ms <= 0 {
		ms = a.prof.Wake.PrerollMs
	}
	if ms <= 0 {
		ms = defaultPrerollMs
	}
	return time.Duration(ms) * time.Millisecond
}

// wakeWordLead: with wake_word_in_stream, how far before the WAKE point the audio for HA starts.
// The spotter fires 0.55-0.7 s after the word starts (up to 1.3 s for a drawn-out one,
// docs/wake-word-boundary.md).
const wakeWordLead = 1300 * time.Millisecond

// wakeAudio picks the session audio source: VQE output when the spotter runs, else the raw mic
// channel. For a wake word (ev) the VQE audio starts at the wake word's position less the lead
// (preroll_ms, or wakeWordLead with the wake word kept); otherwise preroll_ms before now.
func (a *App) wakeAudio(ev *wake.Event, fn func([]byte)) (unsubscribe func()) {
	if a.spot != nil && a.spot.Running() {
		c := a.cfg()
		lead := a.prerollLead()
		if ev == nil {
			return a.spot.SubscribeVQE(lead, fn)
		}
		if c.WakeWordInStream {
			lead = wakeWordLead
		} else if c.WakeLeadInMs > 0 {
			// the room before the wake word, glued ahead of the request: HA's VAD then hears the
			// request start out of quiet instead of a stream cut mid-speech (docs/wake-word-boundary.md)
			if b := a.spot.VQEBefore(*ev, wakeWordLead, time.Duration(c.WakeLeadInMs)*time.Millisecond); b != nil {
				fn(b)
			}
		}
		unsub, _ := a.spot.SubscribeVQEAt(*ev, lead, fn)
		return unsub
	}
	return a.mic.Subscribe(fn)
}
