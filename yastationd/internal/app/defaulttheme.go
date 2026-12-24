package app

import (
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/display"
)

// The moments and the default theme (docs/asset-packs.md): every event the speaker reacts to is a
// moment, and what the CFW does for it out of the box is listed here (and, per display kind, in
// kindTheme). Code fires a moment and ends a held one; it never draws or plays a reaction
// itself. What code still draws is a reading, not a reaction: the volume level, a timer's
// countdown, a call's duration, the hold of the setup gesture, a track title, a video, HA's
// commands.

// momentInfo is one moment: its name and when it fires (both shown in the web app's editor), and
// where it shows: its slot ("" = "moment:<name>"), the front's and the ring's priority (0 =
// PrioExpression; the ring's 0 = as the front's), how long (0 = as long as its show, or until the
// code ends it), and when its layers yield to what is below (nil = never).
type momentInfo struct {
	Name     string `json:"name"`
	When     string `json:"when"`
	slot     string
	prio     int
	ringPrio int
	ttl      time.Duration
	yield    func(a *App) bool
	// indicator: a status that stays (the mute, a lost HA, booting): its ring shows on the ring
	// only, never mirrored on an outer ring (Mini 3 Pro's), which repeats every other moment's.
	indicator bool
}

// momentCatalog: the moments the app announces, in the order the web app lists them. A row's
// slot and priorities are where a.hook shows the moment (placement). The moments fired with
// a.moment(slot, name, ttl) show where their caller says, whatever the row has: the voice stages,
// dialog_end and arbitration_lost in the voice slot, startup in the lifecycle's, the music
// moments in the music slot.
var momentCatalog = []momentInfo{
	{Name: "startup", When: "once per device boot"},
	{Name: "booting", When: "from start until HA is reached (held)", slot: slotLife, prio: display.PrioDegraded, indicator: true},
	{Name: "boot_failed", When: "HA not reached within boot_connect_timeout (held until it is)", slot: slotLife, prio: display.PrioDegraded, indicator: true},
	{Name: "listening", When: "the wake word or the voice key: the speaker listens"},
	{Name: "thinking", When: "the request went to the assistant: waiting for the answer"},
	{Name: "speaking", When: "the answer plays"},
	{Name: "waiting", When: "the answer takes long: the speaker still waits for it"},
	{Name: "dialog_end", When: "an answer played and no follow-up comes"},
	{Name: "arbitration_lost", When: "another speaker heard the wake word louder and answers"},
	{Name: "voice_error", When: "the voice pipeline failed (HA's error, no STT, a wedged satellite)", slot: slotVoice, ttl: errorTTL},
	{Name: "voice_muted", When: "a voice attempt while the mic is muted", slot: slotVoice, ttl: errorTTL},
	{Name: "voice_unavailable", When: "a voice attempt finds no HA to talk to", slot: slotVoice, prio: display.PrioError, ttl: 2 * time.Second},
	{Name: "voice_cancelled", When: "«стоп» cancelled the session or the pending reply", slot: slotVoice},
	{Name: "reply_timeout", When: "no reply within reply_timeout", slot: slotVoice, ttl: errorTTL},
	{Name: "voice_guest", When: "voice ID heard a voice the household doesn't know and ignores its request (ignore guests on)", slot: slotVoice, ttl: errorTTL},
	{Name: "wake_busy", When: "the wake word while a reply is pending (wake_while_waiting = ignore)", slot: slotBusy},
	{Name: "media_pause", When: "music paused"},
	{Name: "media_resume", When: "music resumed"},
	{Name: "volume_change", When: "a volume key moved the level (not over music; volume_beep)"},
	{Name: "volume_edge", When: "a volume key pushed past the bottom or the top"},
	{Name: "ring_petted", When: "a palm or a cloth on the volume ring (three pads or more at once): the volume it moved is put back"},
	{Name: "announce", When: "before an HA announcement (announce_chime); the announcement waits for its sounds"},
	{Name: "announce_end", When: "an HA announcement played to its end (announce_chime); also one that said an alert or a notification"},
	{Name: "mic_muted", When: "the mic-mute switch is on (held until it is off)", slot: slotMute, prio: display.PrioLocal, indicator: true},
	{Name: "mic_unmuted", When: "the mic-mute switch turned off"},
	{Name: "ha_lost", When: "the link to HA or a probe is lost after start (held until back)", slot: slotDegraded, prio: display.PrioDegraded, indicator: true},
	{Name: "ha_back", When: "the link to HA is back"},
	{Name: "power_problem", When: "no healthy USB-C power contract (once per boot)"},
	{Name: "bluetooth_connected", When: "a phone connected over Bluetooth"},
	{Name: "bluetooth_disconnected", When: "a phone's Bluetooth connection ended"},
	{Name: "call_outgoing", When: "this speaker calls another (held until answered or ended)", slot: slotIntercom, prio: prioCallFront, ringPrio: display.PrioCall},
	{Name: "call_incoming", When: "another speaker calls this one (held until answered or ended)", slot: slotIntercom, prio: prioCallFront, ringPrio: display.PrioCall, yield: func(a *App) bool { return a.ic.window() }},
	{Name: "call_connected", When: "an intercom call is up (held until it ends); no sound here = the announce chime", slot: slotIntercom, prio: prioCallFront, ringPrio: display.PrioCall, yield: (*App).icInCallYield},
	{Name: "call_ended", When: "an intercom call that was up ended", slot: slotIntercomEnd, ringPrio: display.PrioCall, ttl: 600 * time.Millisecond},
	{Name: "call_cancelled", When: "a call ended before it was up (hung up while ringing)", slot: slotIntercomEnd, ringPrio: display.PrioCall, ttl: 600 * time.Millisecond},
	{Name: "call_missed", When: "a call rang out here unanswered (the caller gave up, or the ring timed out)"},
	{Name: "call_busy", When: "a call did not happen: refused, no answer, no audio", slot: slotVoice, ttl: errorTTL},
	{Name: "call_failed", When: "a call could not be placed (unknown room, a call already on)", slot: slotVoice, ttl: errorTTL},
	{Name: "timer_started", When: "an HA timer started on this speaker"},
	{Name: "timer_finished", When: "a timer rings (held until stopped or done); no sound here = the built-in beep", slot: slotAlarm, prio: display.PrioLocal, ringPrio: display.PrioError},
	{Name: "alert_firing", When: "a Grafana alert taken here fired (no severity, or another than warning and critical); in the quiet mode without its sounds", slot: slotAlertFire},
	{Name: "alert_firing_warning", When: "a Grafana alert of severity warning fired; in the quiet mode without its sounds", slot: slotAlertFire},
	{Name: "alert_firing_critical", When: "a Grafana alert of severity critical fired; in the quiet mode without its sounds", slot: slotAlertFire},
	{Name: "alert_active", When: "while a Grafana alert taken here is on (held until they all resolve, or they are acknowledged)", slot: slotAlert, prio: display.PrioDegraded, indicator: true},
	{Name: "alert_resolved", When: "a Grafana alert taken here resolved; in the quiet mode without its sounds", slot: slotAlertFire},
	{Name: "notify_good", When: "a notification with good news (HA, or Grafana's kind=notification, or an alert's resolved annotation); in the quiet mode without its sounds", slot: slotNotify},
	{Name: "notify_info", When: "a neutral notification (also one with no tone); in the quiet mode without its sounds", slot: slotNotify},
	{Name: "notify_bad", When: "a notification of something gone wrong, once (no state, unlike an alert); in the quiet mode without its sounds", slot: slotNotify},
	{Name: "goodnight", When: "HA asks for it (scenario/set goodnight): a bedtime routine says good night; plays in the scenario slot, so a scenario stop ends it", slot: slotScenario},
	{Name: "goodmorning", When: "HA asks for it (scenario/set goodmorning): a morning routine says good morning; plays in the scenario slot, so a scenario stop ends it", slot: slotScenario},
	{Name: "wifi_setup", When: "Wi-Fi setup mode is on (held until it ends)", slot: slotWifiSetup, prio: display.PrioSetup},
	{Name: "wifi_setup_failed", When: "Wi-Fi setup mode could not start", slot: slotVoice, ttl: errorTTL},
}

// outerSkip: the slots whose ring is not mirrored on the outer ring (the indicators' slots).
var outerSkip = func() map[string]bool {
	m := map[string]bool{}
	for _, i := range momentCatalog {
		if i.indicator {
			m[i.placement().slot] = true
		}
	}
	return m
}()

// momentByName indexes momentCatalog.
var momentByName = func() map[string]momentInfo {
	m := map[string]momentInfo{}
	for _, i := range momentCatalog {
		m[i.Name] = i
	}
	return m
}()

// held is a one-step show that stays until the code ends its moment.
func held(st scenarioStep) show {
	st.Hold = true
	return show{Steps: []scenarioStep{st}}
}

func step(st scenarioStep) show { return show{Steps: []scenarioStep{st}} }

// kindTheme: the default theme's moments that differ by front display kind ("seg7"; "pixels" for
// every pixel screen), before defaultTheme. A moment in neither (the voice stages) shows the
// expression of its name.
// The minis (seg7): the mute switch lights the red of their small ring in hardware, whatever the
// daemon writes, so the mute shows nothing of ours there (it would only mix with that red).
var kindTheme = map[string]map[string][]show{
	"seg7": {
		"startup":          refs([]string{"scenario:startup"}),
		"dialog_end":       refs([]string{"wink"}),
		"arbitration_lost": refs([]string{"glance", "sad"}),
		"media_pause":      refs([]string{"pause"}),
		"media_resume":     refs([]string{"resume"}),
		"mic_muted":        {},
	},
	"pixels": {
		"startup":          refs([]string{"scenario:startup-pixel", "scenario:startup"}),
		"dialog_end":       refs([]string{"blink", "wink"}),
		"arbitration_lost": refs([]string{"scenario_emotion/Deactivation_Output", "sad"}),
		"media_pause":      refs([]string{"pause"}),
		"media_resume":     refs([]string{"resume"}),
	},
}

// defaultTheme: the default theme's moments on every display kind. A moment listed with no shows
// does nothing by default; a theme gives it something. A sound name may list fallbacks, "a|b".
var defaultTheme = map[string][]show{
	"booting":           {held(scenarioStep{Ring: "booting", Anim: "booting", Else: "blank"})},
	"boot_failed":       {held(scenarioStep{Ring: "boot_failed", Anim: "booting", Else: "blank"})},
	"voice_error":       {{Ref: "error"}},
	"voice_muted":       {{Ref: "mute"}},
	"voice_unavailable": {step(scenarioStep{Ring: "unavailable", Phrase: "something_went_wrong", Ms: 2000})},
	"voice_cancelled":   {{Ref: "blink"}},
	"reply_timeout":     {{Ref: "sad"}},
	"wake_busy":         {{Ref: "busy"}},
	"voice_guest":       {{Ref: "angry"}, {Ref: "sad"}},
	"volume_change":     {{Ref: "sound:volume_sound"}},
	"volume_edge":       {},
	"ring_petted":       {{Ref: "happy"}}, // the speaker is being petted (or cleaned)
	"announce":          {{Ref: "sound:notification_sound"}},
	"announce_end":      {},
	"mic_muted":         {held(scenarioStep{Ring: "mute"})},
	"mic_unmuted":       {},
	"ha_lost":           {held(scenarioStep{Ring: "degraded"})},
	"ha_back":           {},
	"power_problem":     {{Ref: "phrase:no_power"}},
	// Grafana alerts (alerts.go): the ring tells the severity, the chime that something came
	"alert_firing":          {step(scenarioStep{Ring: "alert_info", Sound: "notification_sound", Ms: 2000})},
	"alert_firing_warning":  {step(scenarioStep{Ring: "alert_warning", Sound: "notification_sound", Ms: 2000})},
	"alert_firing_critical": {step(scenarioStep{Ring: "alert_critical", Sound: "notification_sound", Ms: 2500})},
	"alert_active":          {held(scenarioStep{Ring: "alert"})},
	"alert_resolved":        {step(scenarioStep{Ring: "success", Ms: 1500})},
	// notifications (notify.go): a flash in the tone's colour, the chime
	"notify_good": {step(scenarioStep{Ring: "success", Sound: "notification_sound", Ms: 1500})},
	"notify_info": {step(scenarioStep{Ring: "notice", Sound: "notification_sound", Ms: 1500})},
	"notify_bad":  {step(scenarioStep{Ring: "notice_bad", Sound: "notification_sound", Ms: 1500})},
	// The firmware's own patterns on Station 3's screen; its ring patterns are blue, so a blue flash.
	"bluetooth_connected":    {step(scenarioStep{Anim: "bluetooth_connected", Ring: "flash", Color: []int{0, 96, 255}})},
	"bluetooth_disconnected": {step(scenarioStep{Anim: "bluetooth_disconnected"})},
	"call_outgoing":          {held(scenarioStep{Ring: "calling", Anim: "call_outgoing", Sound: "calls_ringing_outgoing"})},
	"call_incoming":          {held(scenarioStep{Ring: "call_ringing", Anim: "call_incoming", Sound: "calls_ringing_incoming|notification_sound"})},
	"call_connected": {{Steps: []scenarioStep{ // the sound once, then the ring held
		{Ring: "in_call", Sound: "calls_connected"}, {Ring: "in_call", Hold: true}}}},
	"call_ended":        {step(scenarioStep{Ring: "call_end", Sound: "calls_ended", Ms: 600})},
	"call_cancelled":    {step(scenarioStep{Ring: "call_end", Ms: 600})},
	"call_busy":         {step(scenarioStep{Express: "error", Sound: "calls_busy|calls_ended", Ms: int(errorTTL / time.Millisecond)})},
	"call_failed":       {{Ref: "error"}},
	"call_missed":       {},
	"timer_started":     {},
	"timer_finished":    {held(scenarioStep{Ring: "alarm", Anim: "ringing", Else: "alarm"})},
	"wifi_setup":        {held(scenarioStep{Ring: "setup", Anim: "setup", Else: "setup"})},
	"wifi_setup_failed": {{Ref: "error"}},
	// the built-in scenarios of the same names, no sound: HA's routines run them at bedtime and in
	// the morning, so a sound is the owner's to add. goodnight: a blink, then the sleep face;
	// goodmorning: the sleep face, the eyes open, happy.
	"goodnight":   {{Ref: "scenario:goodnight"}},
	"goodmorning": {{Ref: "scenario:goodmorning"}},
}
