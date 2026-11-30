package app

import (
	"encoding/json"
	"log/slog"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/alerts"
	"github.com/celebeing/yastationd/yastationd/internal/config"
)

// Grafana alerts (docs/alerts.md): Grafana's MQTT contact point publishes its notifications to
// alerts_topic; each speaker takes the alerts alerts_match lets through and reacts by its Alerts
// mode — off (ignores them), quiet (the moments without their sounds), loud (the moments, and the
// alerts alerts_speak picks said aloud through HA). A new alert fires alert_firing (by severity),
// alert_active is held while one is on, a resolve fires alert_resolved. What is on lives in memory
// only: after a restart the speaker learns of an alert from its next repeat, without a reaction.

const (
	alertsOff   = "off"
	alertsQuiet = "quiet"
	alertsLoud  = "loud"
	// alertSayHold: an HA announcement this soon after the speaker asked HA to say an alert is
	// that alert: it plays without the announce chime (the alert's own moment came first).
	alertSayHold = 30 * time.Second
)

var alertsModes = []string{alertsOff, alertsQuiet, alertsLoud}

// alertOn is an alert that is on here.
type alertOn struct {
	title, severity string
	since           time.Time
}

// alertHost is what the alerts and the notifications need of the speaker.
type alertHost interface {
	fireAs(name string, silent bool) (shown bool, soundEnd time.Duration)
	endHook(name string)
	publishState(obj, payload string)
	publishStateEvent(obj, payload string)
	showNoticeText(text string)
	hideNoticeText()
}

// alertState is the alerts and the notifications (notify.go) on this speaker.
type alertState struct {
	host    alertHost
	endShow func(slot string) // ends a show in a slot (showEngine.endShow)
	cfg     func() *config.Config
	log     *slog.Logger
	store   func() *stateStore                          // the persisted state (the modes)
	sub     func(topic string, fn func(payload []byte)) // subscribes on the broker

	mu      sync.Mutex
	on      map[string]alertOn // by fingerprint
	sayAt   time.Time          // when the speaker last asked HA to say something
	notices map[string]bool    // Grafana's kind=notification alerts firing now: not again on a repeat
}

// enabled: the speaker takes alerts at all (a topic is set and there is a broker).
func (st *alertState) enabled() bool { return st.cfg().AlertsTopic != "" && st.cfg().MQTTHost != "" }

// mode is the persisted mode ("" in an old state file = quiet).
func (st *alertState) mode() string {
	return quietUnless(st.store().get().AlertsMode)
}

func (st *alertState) subscribe() {
	if !st.enabled() {
		return
	}
	st.sub(st.cfg().AlertsTopic, st.onMessage)
}

// onMessage handles one notification.
func (st *alertState) onMessage(payload []byte) {
	n, err := alerts.Parse(payload)
	if err != nil {
		st.log.Warn("alerts: not a Grafana notification", "err", err)
		return
	}
	mode := st.mode()
	cfg := st.cfg()
	take, _ := alerts.ParseMatchers(cfg.AlertsMatch) // checked when the config was read
	speak, _ := alerts.ParseMatchers(cfg.AlertsSpeak)
	for _, al := range n.Alerts {
		if !take.Match(al.Labels) {
			continue
		}
		if al.Notification() { // an event, not a state: the notifications' mode decides
			st.notice(al)
			continue
		}
		if mode != alertsOff {
			if al.Firing() {
				st.firing(al, mode, cfg.AlertsRepeat, speak)
			} else {
				st.resolved(al, mode)
			}
		}
		if t := al.ResolvedText(); !al.Firing() && t != "" {
			st.notify(notice{Text: t, Tone: "good"}) // the good news of the end ("the line is back")
		}
	}
	st.publish()
}

func (st *alertState) firing(al alerts.Alert, mode string, repeat bool, speak alerts.Matchers) {
	st.mu.Lock()
	if st.on == nil {
		st.on = map[string]alertOn{}
	}
	_, known := st.on[al.Fingerprint]
	st.on[al.Fingerprint] = alertOn{title: al.Title(), severity: al.Severity(), since: time.Now()}
	st.mu.Unlock()
	if known && !repeat {
		return // a repeat of an alert already on: no new reaction
	}
	st.log.Info("alert: firing", "title", al.Title(), "severity", al.Severity(), "repeat", known, "mode", mode)
	name := "alert_firing"
	switch al.Severity() {
	case "critical", "warning":
		name += "_" + al.Severity()
	}
	st.host.fireAs(name, mode != alertsLoud)
	if st.cfg().AlertsHold {
		st.host.fireAs("alert_active", true)
	}
	if mode == alertsLoud && speak.Match(al.Labels) && !al.Quiet() {
		st.say(al.Speech())
	}
}

func (st *alertState) resolved(al alerts.Alert, mode string) {
	st.mu.Lock()
	_, known := st.on[al.Fingerprint]
	delete(st.on, al.Fingerprint)
	left := len(st.on)
	st.mu.Unlock()
	if !known {
		return // resolved before this speaker saw it fire (a restart, a filter change): nothing to undo
	}
	st.log.Info("alert: resolved", "title", al.Title(), "left", left)
	st.host.fireAs("alert_resolved", mode != alertsLoud)
	if left == 0 {
		st.host.endHook("alert_active")
	}
}

// say asks HA to say text on this speaker: an event of the "Say aloud" entity, which the HA
// automation of docs/guides/grafana-alerts.md turns into assist_satellite.announce.
func (st *alertState) say(text string) {
	if text == "" {
		return
	}
	st.mu.Lock()
	st.sayAt = time.Now()
	st.mu.Unlock()
	b, _ := json.Marshal(map[string]string{"event_type": "say", "text": text})
	st.host.publishStateEvent("say", string(b))
}

// speechSoon: an announcement now is the alert the speaker just asked HA to say (it plays
// without the announce chime). Taken once.
func (st *alertState) speechSoon() bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	if !st.sayAt.IsZero() && time.Since(st.sayAt) < alertSayHold {
		st.sayAt = time.Time{}
		return true
	}
	return false
}

// clear forgets every alert on here and ends alert_active (the HA button, the web app's
// Clear): for an alert that will not resolve — Grafana's resolve switched off, a lost message.
// A resolve of a cleared alert is ignored, as one never seen.
func (st *alertState) clear() {
	st.mu.Lock()
	n := len(st.on)
	st.on = nil
	st.mu.Unlock()
	st.log.Info("alerts: cleared", "were", n)
	st.host.endHook("alert_active")
	st.publish()
}

// setMode: the HA select (and the web app's option). Off forgets what is on.
func (st *alertState) setMode(payload []byte) {
	m := strings.TrimSpace(string(payload))
	if !slices.Contains(alertsModes, m) {
		st.log.Warn("unknown alerts mode", "mode", m)
		st.host.publishState("alerts_mode", st.mode())
		return
	}
	st.store().update(func(s *persistState) { s.AlertsMode = m })
	st.host.publishState("alerts_mode", m)
	if m == alertsOff {
		st.endShow(slotAlertFire)
		st.clear()
	}
}

// publish: the count of alerts on here, their titles as an attribute.
func (st *alertState) publish() {
	if !st.enabled() {
		return
	}
	st.mu.Lock()
	type item struct {
		Title    string `json:"title"`
		Severity string `json:"severity,omitempty"`
		Since    string `json:"since"`
	}
	list := make([]item, 0, len(st.on))
	for _, o := range st.on {
		list = append(list, item{o.title, o.severity, o.since.Format(time.RFC3339)})
	}
	st.mu.Unlock()
	sort.Slice(list, func(i, j int) bool { return list[i].Since < list[j].Since })
	b, _ := json.Marshal(map[string]any{"alerts": list})
	st.host.publishState("alerts_active", strconv.Itoa(len(list)))
	st.host.publishState("alerts_attr", string(b))
}
