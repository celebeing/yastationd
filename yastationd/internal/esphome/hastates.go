package esphome

import (
	"log/slog"
	"sync"
)

// Home Assistant's states, pushed to the speaker: the ESPHome `homeassistant` platform's side of
// the API. Home Assistant asks for the subscriptions (SubscribeHomeAssistantStatesRequest), the
// device names each entity (and attribute) it wants (SubscribeHomeAssistantStateResponse), and
// Home Assistant sends each one's value at once and again on every change
// (HomeAssistantStateResponse). Home Assistant serves this to every ESPHome device it has added,
// with no option to switch on (only calling HA's actions needs one). docs/esphome-api.md.

const (
	msgSubscribeHAStateResponse = 39
	msgHAStateResponse          = 40
)

// HAState is one subscription: an entity's state, or one of its attributes.
type HAState struct {
	Entity    string
	Attribute string // "" = the state
}

// HAStates subscribes to States and hands their values to OnState as they come: the value is
// Home Assistant's text of it (a number as "-3.4", a missing entity or attribute not at all).
type HAStates struct {
	States  []HAState
	OnState func(s HAState, value string)
	// OnLink is told when Home Assistant subscribes (true) and when that connection ends (false).
	OnLink func(up bool)
	Log    *slog.Logger

	mu   sync.Mutex
	subs map[*Conn]bool // the connections that subscribed
}

func (h *HAStates) Types() []uint32 { return []uint32{msgSubscribeHAStates, msgHAStateResponse} }

func (h *HAStates) Handle(c *Conn, typ uint32, m msg) {
	switch typ {
	case msgSubscribeHAStates:
		h.mu.Lock()
		if h.subs == nil {
			h.subs = map[*Conn]bool{}
		}
		h.subs[c] = true
		h.mu.Unlock()
		for _, s := range h.States {
			var e enc
			e.String(1, s.Entity)
			e.String(2, s.Attribute)
			if err := c.Send(msgSubscribeHAStateResponse, &e); err != nil {
				return
			}
		}
		h.Log.Info("esphome api: home assistant states subscribed", "remote", c.nc.RemoteAddr().String(), "states", len(h.States))
		if h.OnLink != nil {
			h.OnLink(true)
		}
	case msgHAStateResponse:
		s := HAState{Entity: m.String(1), Attribute: m.String(3)}
		for _, want := range h.States {
			if want == s {
				h.OnState(s, m.String(2))
				return
			}
		}
	}
}

func (h *HAStates) Closed(c *Conn) {
	h.mu.Lock()
	was := h.subs[c]
	delete(h.subs, c)
	left := len(h.subs)
	h.mu.Unlock()
	if was && left == 0 && h.OnLink != nil {
		h.OnLink(false)
	}
}
