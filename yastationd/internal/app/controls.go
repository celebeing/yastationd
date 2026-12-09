package app

import (
	"strconv"
)

// The speaker's controls: everything it takes a command for (MQTT <obj>/set, the web app's
// /api/control/<obj>, the frame tap), one row each. A row says whether this speaker has the
// control, what a command does, what state it publishes when the speaker connects, and whether
// every speaker may share its value. The command map, the first states and the list of
// shareable options are made from the rows (commands, publishAllState, syncOptions); the entity
// itself — its name, kind and range for Home Assistant and the web app — is in
// internal/mqtt/discovery.go under the same object name.

type control struct {
	obj string
	// has: this speaker has the control (nil: every speaker).
	has func(a *App) bool
	// set handles a command's payload.
	set func(a *App, payload []byte)
	// state is the control's state as published at connect; nil for a control with no state of
	// its own (a command only), or one whose own code publishes it (the intercom). ok false: not
	// known now, publish nothing.
	state func(a *App, s persistState) (v string, ok bool)
	// shared: an option every speaker may share (docs/settings.md, "Sync").
	shared bool
}

func always(v string) func(*App, persistState) (string, bool) {
	return func(*App, persistState) (string, bool) { return v, true }
}

func stateOf(f func(a *App, s persistState) string) func(*App, persistState) (string, bool) {
	return func(a *App, s persistState) (string, bool) { return f(a, s), true }
}

// switchControl is an ON/OFF option kept in a field of the persisted state.
func switchControl(obj string, field func(*persistState) *bool) control {
	return control{obj: obj,
		set:   func(a *App, p []byte) { a.setSwitch(obj, p, field) },
		state: func(_ *App, s persistState) (string, bool) { return onOff(*field(&s)), true }}
}

// numberControl is a number option, lo..hi, kept in a field of the persisted state.
func numberControl(obj string, lo, hi int, field func(*persistState) *int) control {
	return control{obj: obj,
		set:   func(a *App, p []byte) { a.setNumber(obj, p, lo, hi, field) },
		state: func(_ *App, s persistState) (string, bool) { return strconv.Itoa(*field(&s)), true }}
}

func (c control) on(has func(*App) bool) control { c.has = has; return c }
func (c control) share() control                 { c.shared = true; return c }

func hasAmbilight(a *App) bool   { return a.strip.dev != nil }
func hasAmbilightFx(a *App) bool { return a.strip.fxOn() }
func hasVoiceID(a *App) bool     { return a.vid != nil }
func hasAlerts(a *App) bool      { return a.alerts.enabled() }
func hasIntercom(a *App) bool    { return a.ic != nil }

// controls: every control, once.
var controls = []control{
	// the lights
	{obj: "ring", set: (*App).cmdRing, state: stateOf(func(_ *App, s persistState) string { return ringStateJSON(s) })},
	control{obj: "ambilight", set: (*App).cmdAmbilight,
		state: stateOf(func(_ *App, s persistState) string { return ambilightStateJSON(s) })}.on(hasAmbilight),
	// the ring's one-shot animation: plays for animation_duration, then reports "off" again
	{obj: "ring_animation", set: (*App).cmdRingAnimation, state: always(animOff)},
	// the music effects on the ambilight
	switchControl("ambilight_fx", func(s *persistState) *bool { return &s.AmbilightFx }).on(hasAmbilightFx),
	numberControl("ambilight_fx_brightness", 1, 255, func(s *persistState) *int { return &s.AmbilightFxBright }).on(hasAmbilightFx).share(),
	control{obj: "ambilight_fx_effect", set: (*App).cmdAmbilightFxEffect,
		state: stateOf(func(_ *App, s persistState) string { return s.AmbilightFxEffect })}.on(hasAmbilightFx),

	// the front display
	{obj: "display_mode", set: (*App).cmdDisplayMode, state: stateOf(func(a *App, _ persistState) string { return a.displayMode() })},
	{obj: "display_message", set: (*App).cmdDisplayMessage, state: stateOf(func(_ *App, s persistState) string { return s.Message })},
	{obj: "show_text", set: (*App).cmdShowText},
	numberControl("text_duration", minDurationSecs, maxDurationSecs, func(s *persistState) *int { return &s.TextSecs }).share(),
	numberControl("animation_duration", minDurationSecs, maxDurationSecs, func(s *persistState) *int { return &s.AnimSecs }).share(),
	// own handlers, not switchControl/numberControl: each publishes both states (pinned by the
	// command effects golden)
	control{obj: "auto_brightness", set: (*App).cmdAutoBrightness,
		state: stateOf(func(_ *App, s persistState) string { return onOff(s.ClockAuto) })}.share(),
	control{obj: "clock_brightness", set: (*App).cmdClockBrightness,
		state: stateOf(func(_ *App, s persistState) string { return strconv.Itoa(s.ClockBright) })}.share(),
	// display/cmd: one-shot overlays on the front and the ring
	{obj: "display", set: (*App).cmdDisplay},
	// expressions and scenarios
	{obj: "expression", set: (*App).cmdExpressionSelect, state: always(animOff)},
	{obj: "express", set: (*App).cmdExpress},
	{obj: "scenario", set: (*App).cmdScenario},
	{obj: "moment", set: func(a *App, p []byte) {
		if c, err := parseMomentCmd(p); err != nil {
			a.log.Warn("moment", "err", err)
		} else {
			c.run(a)
		}
	}},
	{obj: "reply", set: func(a *App, p []byte) { a.sat.onReply(p) }},

	// sound
	{obj: "volume", set: (*App).cmdVolume, state: func(a *App, _ persistState) (string, bool) {
		pct, err := a.volumePct()
		return strconv.Itoa(pct), err == nil
	}},
	control{obj: "music_volume", set: func(a *App, p []byte) {
		if v, ok := parseNumber(p, 0, 100); ok {
			a.volume.setMusic(a, v, 0, false, true)
		}
	}, state: stateOf(func(_ *App, s persistState) string { return strconv.Itoa(s.MusicLevel) })}.on(hasVolumeSplit),
	numberControl("quiet_volume", 0, 100, func(s *persistState) *int { return &s.QuietLevel }).on(hasSoftReply),
	{obj: "speaker", set: (*App).cmdSpeaker},

	// voice
	control{obj: "follow_up", set: (*App).cmdFollowUp,
		state: stateOf(func(_ *App, s persistState) string { return s.FollowUp })}.share(),
	switchControl("voice_ignore_guests", func(s *persistState) *bool { return &s.VoiceIgnoreGuests }).on(hasVoiceID).share(),

	// alerts and notifications
	control{obj: "alerts_mode", set: func(a *App, p []byte) { a.alerts.setMode(p) },
		state: stateOf(func(a *App, _ persistState) string { return a.alerts.mode() })}.on(hasAlerts),
	control{obj: "alerts_clear", set: func(a *App, _ []byte) { a.alerts.clear() }}.on(hasAlerts),
	{obj: "notify_mode", set: func(a *App, p []byte) { a.alerts.setNotifyMode(p) }, state: stateOf(func(a *App, _ persistState) string { return a.alerts.notifyMode() })},
	{obj: "notify", set: func(a *App, p []byte) { a.alerts.onNotify(p) }},

	// the intercom (docs/intercom.md); its states are published as the call moves (publishIntercom)
	control{obj: "intercom", set: (*App).cmdIntercom}.on(hasIntercom),
	control{obj: "intercom_target", set: (*App).cmdIntercomTarget}.on(hasIntercom),
	control{obj: "intercom_call", set: func(a *App, _ []byte) { a.icCallOrAnswer("", "HA") }}.on(hasIntercom),
	control{obj: "intercom_hangup", set: func(a *App, _ []byte) { a.ic.m.Hangup("HA") }}.on(hasIntercom),
}

// syncOptions are the HA config entities that can be shared (those this board has).
var syncOptions = func() []string {
	var out []string
	for _, c := range controls {
		if c.shared {
			out = append(out, c.obj)
		}
	}
	return out
}()

// commands maps each command object (the <obj> of <prefix>/<id>/<obj>/set; "display" is the
// display/cmd topic) to its handler. MQTT subscribes to all of them; the frame tap's control
// endpoint calls the same handlers, so the simulator and a unit take the same commands.
func (a *App) commands() map[string]func([]byte) {
	m := map[string]func([]byte){}
	for _, c := range controls {
		if c.has == nil || c.has(a) {
			m[c.obj] = func(p []byte) { c.set(a, p) }
		}
	}
	a.shared.shareOptions(m)
	return m
}

// publishControls publishes the first state of every control this speaker has.
func (a *App) publishControls() {
	s := a.store.get()
	for _, c := range controls {
		if c.state == nil || (c.has != nil && !c.has(a)) {
			continue
		}
		if v, ok := c.state(a, s); ok {
			a.publishState(c.obj, v)
		}
	}
}
