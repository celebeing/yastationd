package app

import (
	"strconv"
	"strings"
)

// The HA options kept in the persisted state (a switch, a number, a select): what their command
// handlers share. A payload comes from HA's entity or the web app's control.

// parseOnOff is a switch's payload: "ON" in any case is on, anything else off.
func parseOnOff(p []byte) bool { return strings.EqualFold(strings.TrimSpace(string(p)), "ON") }

// parseNumber is a number's payload cut to lo..hi (HA sends "12" or "12.0"); false when it is
// not a number.
func parseNumber(p []byte, lo, hi int) (int, bool) {
	f, err := strconv.ParseFloat(strings.TrimSpace(string(p)), 64)
	if err != nil {
		return 0, false
	}
	return clamp(int(f), lo, hi), true
}

// setSwitch stores a switch's payload in its field of the state and publishes obj's state.
func (a *App) setSwitch(obj string, payload []byte, field func(*persistState) *bool) {
	on := parseOnOff(payload)
	a.store.update(func(s *persistState) { *field(s) = on })
	a.publishState(obj, onOff(on))
}

// setNumber stores a number's payload, cut to lo..hi, in its field of the state and publishes
// obj's state; a payload that is not a number changes nothing.
func (a *App) setNumber(obj string, payload []byte, lo, hi int, field func(*persistState) *int) {
	v, ok := parseNumber(payload, lo, hi)
	if !ok {
		return
	}
	a.store.update(func(s *persistState) { *field(s) = v })
	a.publishState(obj, strconv.Itoa(v))
}

// quietUnless is a persisted off/quiet/loud mode (the alerts', the notifications'): "" in a state
// file from before the mode, or anything else unknown, is quiet.
func quietUnless(m string) string {
	if m == alertsOff || m == alertsLoud {
		return m
	}
	return alertsQuiet
}
