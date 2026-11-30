package app

import (
	"math"
	"sync"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/display"
)

// stage is where the speaker shows things: the layers on the ring, on the outer ring (a board
// that has one) and on the front display. Each surface is a stack of layers by priority
// (display.Stack); a layer is named by its slot (slots.go), and a slot's layers on the three
// surfaces belong together: they are put by one show and go together (clear).
//
// The front's layers are pushed onto its stack as they are (front.Push). A ring layer goes
// through pushRing, which knows what a ring layer may be: capped by the rings' brightness
// limits, see-through while its slot yields, and leading the rear strip.
type stage struct {
	ring  *display.Stack[display.RingFrame]
	outer *display.Stack[display.RingFrame] // nil without an outer ring
	front *display.Stack[display.FrontFrame]
	// level is the cap of a show's ring layer, 0..1: held for a layer that stays until its slot
	// moves on, else a short one's (App.ledLevel; nil = no cap).
	level func(held bool) float64

	yields sync.Map    // slot -> func() bool: its ring layers are see-through while it is true
	follow stripFollow // the ring layer the rear strip follows (stripfollow.go)
}

// ringLayer is how a layer goes onto the ring (or the outer ring).
type ringLayer struct {
	prio int
	ttl  time.Duration // 0: until the slot moves on
	// full: not capped by the rings' brightness limits (a warning light, which must hold its own
	// beside Station 3's bright ambilight and in a lit room, as a real beacon does).
	full bool
	// follow: the rear strip follows this layer while it is the ring's top (stripfollow.go).
	follow bool
	// plain: as it is — no cap, and it does not yield: what HA or the owner asks for by hand (an
	// overlay, the setup gesture's progress), not a show of the speaker's own.
	plain bool
}

// pushRing puts slot's layer on the ring, replacing the slot's layer there in place. Unless
// plain, it is capped (by led_held_brightness when it stays until the slot moves on, ttl 0; else
// led_moment_brightness) and turns see-through while the slot yields (setYield).
func (s *stage) pushRing(slot string, l ringLayer, r ringFunc) {
	r = s.capped(l, r)
	if l.follow {
		s.followRing(slot, r) // the strip follows what the layer draws, also while the slot yields
	} else {
		s.unfollowRing(slot)
	}
	s.ring.Push(slot, l.prio, l.ttl, s.yieldingIn(slot, l, r))
}

// pushOuter is pushRing for the outer ring (nothing on a board without one; the strip never
// follows it).
func (s *stage) pushOuter(slot string, l ringLayer, r ringFunc) {
	if s.outer != nil {
		s.outer.Push(slot, l.prio, l.ttl, s.yieldingIn(slot, l, s.capped(l, r)))
	}
}

// capped is r under the rings' brightness cap, unless the layer is plain or shines at full.
func (s *stage) capped(l ringLayer, r ringFunc) ringFunc {
	if l.plain || l.full {
		return r
	}
	return s.dim(r, l.ttl == 0)
}

// yieldingIn is r see-through while slot yields, unless the layer is plain.
func (s *stage) yieldingIn(slot string, l ringLayer, r ringFunc) ringFunc {
	if l.plain {
		return r
	}
	return yielding(s.yieldOf(slot), r)
}

// clearRing takes slot's layer off the ring and the outer ring, and lets the rear strip go if
// it followed that layer.
func (s *stage) clearRing(slot string) {
	s.ring.Remove(slot)
	s.removeOuter(slot)
	s.unfollowRing(slot)
}

// clear takes slot's layers off every surface: the ring, the outer ring, the front display. The
// one way a slot's layers go (a removal that forgot a surface left it showing: an alarm's outer
// ring).
func (s *stage) clear(slot string) {
	s.clearRing(slot)
	s.front.Remove(slot)
}

func (s *stage) removeOuter(slot string) {
	if s.outer != nil {
		s.outer.Remove(slot)
	}
}

// dim scales a ring layer's frames by the cap (level), read on every frame (the sensor moves).
func (s *stage) dim(r ringFunc, held bool) ringFunc {
	if s.level == nil {
		return r
	}
	return func(now time.Time, below display.RingFrame) (display.RingFrame, bool) {
		f, done := r(now, below)
		k := s.level(held)
		if k >= 1 {
			return f, done
		}
		out := make(display.RingFrame, len(f))
		for i, c := range f {
			if i < len(below) && c == below[i] {
				out[i] = c // what shows through from below keeps its own level
				continue
			}
			out[i] = c.Scale(int(math.Round(k * 255)))
		}
		return out, done
	}
}

func yielding[F any](yield func() bool, r display.RenderFunc[F]) display.RenderFunc[F] {
	if yield == nil {
		return r
	}
	return func(now time.Time, below F) (F, bool) {
		if yield() {
			return below, false
		}
		return r(now, below)
	}
}

// setYield makes slot's ring see-through while yield is true (nil: never): a call's ring under
// the voice stages (the listening window after «Алиса», an Assist session in the call).
func (s *stage) setYield(slot string, yield func() bool) {
	if yield == nil {
		s.yields.Delete(slot)
		return
	}
	s.yields.Store(slot, yield)
}

func (s *stage) yieldOf(slot string) func() bool {
	if y, ok := s.yields.Load(slot); ok {
		return y.(func() bool)
	}
	return nil
}

// followRing makes the strip follow slot's ring layer r.
func (s *stage) followRing(slot string, r ringFunc) {
	s.follow.mu.Lock()
	s.follow.slot, s.follow.r = slot, r
	s.follow.mu.Unlock()
}

// unfollowRing lets the strip go if it follows slot (the slot shows something else now).
func (s *stage) unfollowRing(slot string) {
	s.follow.mu.Lock()
	if s.follow.slot == slot {
		s.follow.slot, s.follow.r = "", nil
	}
	s.follow.mu.Unlock()
}

// putRing puts a show's ring layer of the effect name in slot (App's side of stage.pushRing: the
// effects' table says which are warning lights, which shine at full and lead the strip; follow
// makes any other lead it too).
func (a *App) putRing(slot string, prio int, ttl time.Duration, name string, follow bool, r ringFunc) {
	a.stage.pushRing(slot, ringLayer{prio: prio, ttl: ttl, full: warningLights[name], follow: follow || stripFollows(name)}, r)
}

// putOuter is putRing for the outer ring.
func (a *App) putOuter(slot string, prio int, ttl time.Duration, name string, r ringFunc) {
	a.stage.pushOuter(slot, ringLayer{prio: prio, ttl: ttl, full: warningLights[name]}, r)
}

// outerEffect is the effect a step puts on the outer ring: its own outer, "off" for none, else the
// ring's mirrored, except in the indicators' slots (outerSkip). "" = none (or no outer ring).
func (a *App) outerEffect(slot, outer, ring string) string {
	switch {
	case a.outer == nil || outer == "off":
		return ""
	case outer != "":
		return outer
	case outerSkip[slot]:
		return ""
	}
	return ring
}

// ledLevel is the cap of a moment's ring layer, 0..1: led_held_brightness or led_moment_brightness,
// times, with led_auto_brightness, the square root of how far the display is dimmed (the light sensor).
func (a *App) ledLevel(held bool) float64 {
	c := a.cfg()
	pct := c.LEDMomentBrightness
	if held {
		pct = c.LEDHeldBrightness
	}
	k := float64(pct) / 100
	if c.LEDAutoBrightness && a.front != nil {
		// The display's level against its brightest (the clock brightness, which auto-brightness
		// reaches in a bright room), softened by a square root: the rings follow the display down,
		// but less far (a dim room leaves the display near its bottom, and an LED colour near zero
		// loses its hue). 1 in a bright room.
		k *= math.Sqrt(min(a.bright.level()/math.Max(float64(a.store.get().ClockBright), 1), 1))
	}
	return min(max(k, 0), 1)
}
