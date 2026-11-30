package app

import (
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/display"
	"github.com/celebeing/yastationd/yastationd/internal/hw"
)

// The ring's effects by name: one table. What a name means everywhere — HA's effect list, a
// moment's or a scenario's step, a status indication, display/cmd — is read from its row; a new
// effect is one row.

type ringFunc = display.RenderFunc[display.RingFrame]

// ringEffect is one named effect.
type ringEffect struct {
	name string
	// preset: the effect as it is, colours and timing its own ("listening", "error"); nil for a
	// shape that only exists in a colour given to it.
	preset func() ringFunc
	// shape: the effect in any colour and period (a step's "ring": "pulse" with its "color" and
	// "period_ms"); period is the default.
	shape  func(c hw.RGB, period time.Duration) ringFunc
	period time.Duration
	// scaled, when set, is the preset at a brightness (0..255), for an effect whose colours are its
	// own but which follows the HA light's brightness (rainbow); other presets are scaled frame by
	// frame (scaleEffect).
	scaled func(bright int) ringFunc
	// ha: in HA's effect list, in this order. status: a status moment's ring, listed for the
	// moments editor in this order.
	ha, status bool
	// warning: shines at full whatever the rings' brightness limits and the light sensor say
	// (capRing), and the rear strip follows it (stripfollow.go).
	warning bool
	// overlayPrio raises the effect played as an overlay (display/cmd, ring_animation) above the
	// default scenario priority: error > voice-state > local-transient > scenario.
	overlayPrio int
}

// beaconPeriod is a turning beacon's revolution (real ones turn at 60..120 rpm).
const beaconPeriod = 700 * time.Millisecond

// beaconYellow: a warning beacon's yellow, toward amber (the ring's plain yellow reads as lime on
// these LEDs).
var beaconYellow = hw.RGB{R: 255, G: 160, B: 0}

// rainbow is the hue wheel turning once in three seconds, at a brightness.
func rainbow(bright int) ringFunc { return display.Rainbow(3*time.Second, bright) }

func preset(mk func(hw.RGB, time.Duration) ringFunc, c hw.RGB, period time.Duration) func() ringFunc {
	return func() ringFunc { return mk(c, period) }
}

const msec = time.Millisecond

// ringEffectList: HA's effects first, in the order its list shows them, then the status moments'
// rings in the order the moments editor lists them, then the shapes that are in neither.
var ringEffectList = []ringEffect{
	// "none" is the plain solid colour of the light
	{name: "none", ha: true},
	// the shapes: pulse, comet and blink animate the light's own colour and brightness
	{name: "pulse", ha: true, shape: display.Pulse, period: 1500 * msec},
	{name: "comet", ha: true, shape: display.Comet, period: 1200 * msec},
	{name: "blink", ha: true, shape: display.Blink, period: 500 * msec},
	{name: "beacon", ha: true, warning: true, shape: display.Beacon, period: beaconPeriod},
	// rainbow uses the light's brightness only
	{name: "rainbow", ha: true, preset: func() ringFunc { return rainbow(255) }, scaled: rainbow},
	// the named fixed-colour presets (also usable as display/cmd overlays)
	{name: "listening", ha: true, overlayPrio: display.PrioVoice, preset: preset(display.Pulse, display.Cyan, 1500*msec)},
	{name: "thinking", ha: true, overlayPrio: display.PrioVoice, preset: preset(display.Comet, display.White, 900*msec)},
	{name: "speaking", ha: true, overlayPrio: display.PrioVoice, preset: preset(display.Pulse, display.Green, 700*msec)},
	{name: "error", ha: true, overlayPrio: display.PrioError, preset: preset(display.Blink, display.Red, 300*msec)},
	{name: "boot", ha: true, preset: preset(display.Comet, display.Cyan, 1200*msec)},
	// warning lights: a turning beacon, the emergency strobe
	{name: "beacon_blue", ha: true, warning: true, preset: preset(display.Beacon, display.Blue, beaconPeriod)},
	{name: "beacon_yellow", ha: true, warning: true, preset: preset(display.Beacon, beaconYellow, beaconPeriod)},
	{name: "beacon_red_blue", ha: true, warning: true, preset: func() ringFunc { return display.WigWag(display.Red, display.Blue, 900*msec) }},

	// The status moments' rings (docs/status-indication.md), named so a theme can pick them.
	{name: "mute", status: true, overlayPrio: display.PrioLocal, preset: func() ringFunc { return display.Steady(display.Amber) }},
	{name: "booting", status: true, preset: preset(display.Pulse, display.Blue, 2*time.Second)},
	{name: "boot_failed", status: true, preset: preset(display.Pulse, display.Red, 2*time.Second)},
	{name: "degraded", status: true, preset: preset(display.Pulse, display.Red.Scale(40), 3*time.Second)},
	{name: "unavailable", status: true, preset: preset(display.Pulse, display.Red, 700*msec)},
	{name: "calling", status: true, preset: preset(display.Comet, display.Green, 1200*msec)},
	{name: "call_ringing", status: true, preset: preset(display.Blink, display.Green, time.Second)},
	{name: "in_call", status: true, preset: preset(display.Pulse, display.Blue, 2500*msec)}, // blue is no other state's colour
	{name: "call_end", status: true, preset: preset(display.Flash, display.White, 500*msec)},
	{name: "alarm", status: true, preset: preset(display.Blink, display.Amber, 400*msec)},
	{name: "setup", status: true, preset: preset(display.Comet, display.Yellow, 1200*msec)},
	// a long wait for HA's reply: the thinking comet, slower and dimmer
	{name: "waiting", status: true, preset: preset(display.Comet, display.White.Scale(110), 2400*msec)},
	// heard the wake word, but a reply is still pending
	{name: "busy", status: true, preset: preset(display.Flash, display.White, 500*msec)},
	{name: "success", status: true, preset: preset(display.Flash, display.Green, 800*msec)},
	// Grafana alerts (alerts.go): one on, and a new one by its severity
	{name: "alert", status: true, preset: preset(display.Pulse, display.Red, 2500*msec)},
	{name: "alert_info", status: true, preset: preset(display.Flash, display.White, 600*msec)},
	{name: "alert_warning", status: true, preset: preset(display.Blink, display.Amber, 350*msec)},
	{name: "alert_critical", status: true, preset: preset(display.Blink, display.Red, 250*msec)},
	// notifications (notify.go); good news is "success"
	{name: "notice", status: true, preset: preset(display.Flash, display.White, 800*msec)},
	{name: "notice_bad", status: true, preset: preset(display.Flash, display.Amber, 800*msec)},

	// shapes for steps only
	{name: "flash", shape: display.Flash, period: 500 * msec},
	{name: "solid", shape: func(c hw.RGB, _ time.Duration) ringFunc { return display.Steady(c) }},
}

// The lists and lookups made from the table.
var (
	ringEffectByName = map[string]*ringEffect{}
	// ringEffects is the HA light's effect_list.
	ringEffects []string
	// statusEffects are the named rings of the status moments, beside ringEffects in the moments
	// editor (not in HA's effect list).
	statusEffects []string
	// colourEffects take a step's colour and period: the shapes of the presets, in any colour
	// (the value: the default period).
	colourEffects = map[string]time.Duration{}
	// warningLights: the beacons, preset or in a colour of the owner's (ringEffect.warning).
	warningLights = map[string]bool{}
)

func init() {
	for i := range ringEffectList {
		e := &ringEffectList[i]
		ringEffectByName[e.name] = e
		if e.ha {
			ringEffects = append(ringEffects, e.name)
		}
		if e.status {
			statusEffects = append(statusEffects, e.name)
		}
		if e.shape != nil {
			colourEffects[e.name] = e.period
		}
		if e.warning {
			warningLights[e.name] = true
		}
	}
}

// effect is the preset name's ring. nil for a name that is not a preset (an unknown one, a shape).
func effect(name string) ringFunc {
	if e := ringEffectByName[name]; e != nil && e.preset != nil {
		return e.preset()
	}
	return nil
}

// stepEffect is a step's ring: a shape in the step's colour (white when none) and period, or a
// preset. nil for an unknown name.
func stepEffect(name string, rgb []int, periodMs int) ringFunc {
	e := ringEffectByName[name]
	if e == nil || e.shape == nil {
		return effect(name)
	}
	c := display.White
	if len(rgb) == 3 {
		c = hw.RGB{R: uint8(clamp(rgb[0], 0, 255)), G: uint8(clamp(rgb[1], 0, 255)), B: uint8(clamp(rgb[2], 0, 255))}
	}
	period := e.period
	if periodMs > 0 {
		period = time.Duration(periodMs) * time.Millisecond
	}
	return e.shape(c, period)
}

// overlayPrio is the priority the effect name asks for as an overlay (0: the caller's).
func overlayPrio(name string) int {
	if e := ringEffectByName[name]; e != nil {
		return e.overlayPrio
	}
	return 0
}

func validRingEffect(name string) bool {
	e := ringEffectByName[name]
	return e != nil && e.ha
}

// baseEffect renders the ring's base layer for an HA-selected effect; c is already
// brightness-scaled. Returns nil for "none" (solid).
func baseEffect(name string, c hw.RGB, bright int) ringFunc {
	e := ringEffectByName[name]
	switch {
	case e == nil:
		return nil
	case e.ha && e.shape != nil: // a shape in HA's list takes the light's own colour
		return e.shape(c, e.period)
	case e.scaled != nil:
		return e.scaled(bright)
	}
	if r := effect(name); r != nil {
		return scaleEffect(r, bright)
	}
	return nil
}

// scaleEffect applies the light brightness to a fixed-colour preset.
func scaleEffect(r ringFunc, bright int) ringFunc {
	return func(now time.Time, below display.RingFrame) (display.RingFrame, bool) {
		f, done := r(now, below)
		for i := range f {
			f[i] = f[i].Scale(bright)
		}
		return f, done
	}
}

// animOff is the ring_animation select's idle option. Not "none": HA's MQTT select treats a
// "None" state payload (any case) as a reset to unknown.
const animOff = "off"
