package app

import (
	"encoding/json"
	"strings"
	"time"
)

// HA side of the expressions (docs/display-expressions.md): the Expression select, the
// expression and scenario command topics and the capabilities.

// expressionOptions: the select's options — off plus every expression this speaker can show.
func (a *App) expressionOptions() []string {
	opts := []string{animOff}
	for _, n := range expressionNames {
		_, front := a.shows.lib.anim(n)
		if expressions[n].ring != "" || front {
			opts = append(opts, n)
		}
	}
	return opts
}

// cmdExpressionSelect plays the chosen expression for AnimSecs, then reports "off" again.
func (a *App) cmdExpressionSelect(payload []byte) {
	name := strings.TrimSpace(string(payload))
	if name == animOff {
		a.shows.unexpress(slotHA)
		a.exprSel.chosen(a, "expression", animOff, 0)
		return
	}
	d := time.Duration(a.store.get().AnimSecs) * time.Second
	if !a.shows.express(slotHA, name, d) {
		a.log.Info("expression not available here", "name", name)
		a.exprSel.chosen(a, "expression", animOff, 0)
		return
	}
	a.exprSel.chosen(a, "expression", name, d)
}

// express/set: a bare name, or {"name": …, "ttl_ms": …}; "off" (or an empty name) clears.
func (a *App) cmdExpress(payload []byte) {
	var c struct {
		Name  string `json:"name"`
		TTLms int    `json:"ttl_ms"`
	}
	if err := json.Unmarshal(payload, &c); err != nil {
		c.Name = strings.TrimSpace(string(payload))
	}
	if c.Name == "" || c.Name == animOff {
		a.shows.unexpress(slotHA)
		return
	}
	ttl := time.Duration(c.TTLms) * time.Millisecond
	if ttl <= 0 {
		ttl = time.Duration(a.store.get().AnimSecs) * time.Second
	}
	if !a.shows.express(slotHA, c.Name, ttl) {
		a.log.Info("expression not available here", "name", c.Name)
	}
}

// scenarioMoments are the scenarios HA runs by name that are moments too: scenario/set fires the
// moment, whose default is the scenario (defaulttheme.go), so a pack can give it a sound.
var scenarioMoments = map[string]bool{"goodnight": true, "goodmorning": true}

// scenario/set: a bare name, {"name": …}, {"steps": [...]} (inline) or {"stop": true}.
func (a *App) cmdScenario(payload []byte) {
	var c struct {
		Name string `json:"name"`
		Stop bool   `json:"stop"`
		// Say: the words of this show, for when it plays no sound of its own here (the built-in
		// goodnight is pictures; a pack may give it a voice): the speaker then asks Home Assistant
		// to say them, as it does for an alert. Left out when the show has a sound.
		Say string `json:"say"`
		scenario
	}
	if err := json.Unmarshal(payload, &c); err != nil {
		c.Name = strings.TrimSpace(string(payload))
	}
	var sound time.Duration // when the show's last sound ends; 0: it plays none here
	switch {
	case c.Stop || c.Name == animOff:
		a.stopScenario()
		return
	case len(c.Steps) > 0:
		a.runScenario(c.scenario)
		sound = a.shows.lib.soundEnd(c.Steps)
	case scenarioMoments[c.Name]: // a moment by the scenario's name: the packs may change it
		_, sound = a.fire(c.Name)
	case c.Name != "":
		s, err := a.shows.lib.scenario(c.Name)
		if err != nil {
			a.log.Warn("scenario", "err", err)
			return
		}
		a.runScenario(s)
		sound = a.shows.lib.soundEnd(s.Steps)
	default:
		return
	}
	if c.Say != "" && sound == 0 {
		// Whatever the notifications' mode: this answers a command, it is not a notification.
		a.alerts.say(c.Say)
	}
}

// displayCaps tells HA scripts and an LLM agent what this speaker can show.
func (a *App) displayCaps() string {
	front := "none"
	if a.front != nil {
		front = a.front.Kind()
	}
	m := map[string]any{
		"front":       front,
		"ring_pixels": a.ring.Pixels(),
		"ambilight":   a.strip.dev != nil,
		"expressions": a.expressionOptions()[1:],
		"scenarios":   a.shows.lib.scenarioNames(),
	}
	if a.shows.lib.hasFront() {
		m["clips"] = a.front.Anims()
	}
	b, _ := json.Marshal(m)
	return string(b)
}
