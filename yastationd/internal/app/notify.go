package app

import (
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/alerts"
	"github.com/celebeing/yastationd/yastationd/internal/display"
)

// Notifications (docs/alerts.md): one-off events with a tone — good, info, bad — and no state:
// nothing stays on, nothing resolves. They come from HA (this speaker's Notification entity, or
// notify_topic for every speaker) and from Grafana (a rule labelled kind=notification; a resolve
// with a "resolved" annotation). The Notifications mode, apart from the alerts', decides: off
// ignores them, quiet fires notify_<tone> without its sounds, loud plays it and has HA say the text.

var notifyTones = []string{"good", "info", "bad"}

// notice is one notification.
type notice struct {
	Text  string `json:"text"`
	Tone  string `json:"tone"`
	Speak *bool  `json:"speak"` // nil = say it (in the loud mode)
}

// notifyMode is the persisted mode ("" in an old state file = quiet).
func (st *alertState) notifyMode() string {
	return quietUnless(st.store().get().NotifyMode)
}

func (st *alertState) subscribeNotify() {
	if t := st.cfg().NotifyTopic; t != "" {
		st.sub(t, st.onNotify)
	}
}

// onNotify takes a notification: JSON (a notice; "message" is taken for "text") or plain text,
// an info.
func (st *alertState) onNotify(payload []byte) {
	var n notice
	s := strings.TrimSpace(string(payload))
	if strings.HasPrefix(s, "{") {
		var m struct {
			notice
			Message string `json:"message"`
		}
		if err := json.Unmarshal(payload, &m); err != nil {
			st.log.Warn("notify: bad JSON", "err", err)
			return
		}
		n = m.notice
		if n.Text == "" {
			n.Text = m.Message
		}
	} else {
		n.Text = s
	}
	st.notify(n)
}

// notify shows (and in the loud mode says) a notification.
func (st *alertState) notify(n notice) {
	mode := st.notifyMode()
	if mode == alertsOff {
		return
	}
	n.Text = strings.TrimSpace(n.Text)
	n.Tone = strings.ToLower(strings.TrimSpace(n.Tone))
	if !slices.Contains(notifyTones, n.Tone) {
		n.Tone = "info"
	}
	st.log.Info("notification", "tone", n.Tone, "text", n.Text, "mode", mode)
	st.host.fireAs("notify_"+n.Tone, mode != alertsLoud)
	if n.Text != "" && st.cfg().NotifyShowText {
		st.host.showNoticeText(n.Text)
	}
	if mode == alertsLoud && (n.Speak == nil || *n.Speak) {
		st.say(n.Text)
	}
}

// notice is a Grafana alert labelled kind=notification: its firing is the event (once, not
// on Grafana's repeats); its resolve only forgets it.
func (st *alertState) notice(al alerts.Alert) {
	st.mu.Lock()
	if st.notices == nil {
		st.notices = map[string]bool{}
	}
	seen := st.notices[al.Fingerprint]
	if al.Firing() {
		st.notices[al.Fingerprint] = true
	} else {
		delete(st.notices, al.Fingerprint)
	}
	st.mu.Unlock()
	if !al.Firing() || seen {
		return
	}
	speak := !al.Quiet()
	st.notify(notice{Text: al.Speech(), Tone: al.Tone(), Speak: &speak})
}

// setNotifyMode: the HA select (and the web app's option).
func (st *alertState) setNotifyMode(payload []byte) {
	m := strings.TrimSpace(string(payload))
	if !slices.Contains(alertsModes, m) {
		st.log.Warn("unknown notifications mode", "mode", m)
		st.host.publishState("notify_mode", st.notifyMode())
		return
	}
	st.store().update(func(s *persistState) { s.NotifyMode = m })
	if m == alertsOff {
		st.endShow(slotNotify)
		st.host.hideNoticeText()
	}
	st.host.publishState("notify_mode", m)
}

// showNoticeText scrolls a notification's text on the front display, for text_duration.
func (a *App) showNoticeText(text string) {
	if a.front == nil {
		return
	}
	secs := a.store.get().TextSecs
	a.stage.front.Push(slotNotifyText, display.PrioScenario, time.Duration(secs)*time.Second, a.marqueeOf(text))
}

func (a *App) hideNoticeText() { a.stage.front.Remove(slotNotifyText) }

// say asks Home Assistant to say text in the pipeline's voice (a show's "say": showHost).
func (a *App) say(text string) { a.alerts.say(text) }
