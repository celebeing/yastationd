package app

import (
	"math"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/display"
)

// The stage: how a show's layers get onto the ring, the outer ring and the front display, and off
// them. A ring layer is capped by the rings' brightness limits, may yield to what is below, and
// may take the rear strip along (stripfollow.go); a slot's layers go together (clearSlot).

// pushRing puts a moment's layer on the ring; in a slot that yields (setYield) it turns
// see-through while the slot yields (the front never does). The ring layer is capped by
// led_held_brightness when it stays until the slot moves on (ttl 0), else led_moment_brightness.
func (a *App) pushRing(slot string, prio int, ttl time.Duration, name string, follow bool, r display.RenderFunc[display.RingFrame]) {
	r = a.capRing(name, r, ttl == 0)
	if follow || stripFollows(name) {
		a.followRing(slot, r)
	} else {
		a.unfollowRing(slot)
	}
	a.ringStack.Push(slot, prio, ttl, yielding(a.yieldOf(slot), r))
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

// pushOuter puts a moment's layer on the outer ring, capped as pushRing's.
func (a *App) pushOuter(slot string, prio int, ttl time.Duration, name string, r display.RenderFunc[display.RingFrame]) {
	a.outerStack.Push(slot, prio, ttl, yielding(a.yieldOf(slot), a.capRing(name, r, ttl == 0)))
}

// clearRing takes slot's layer off the ring and the outer ring, and lets the rear strip go if
// it followed that layer.
func (a *App) clearRing(slot string) {
	a.ringStack.Remove(slot)
	a.removeOuter(slot)
	a.unfollowRing(slot)
}

// clearSlot takes slot's layers off every surface: the ring, the outer ring, the front display.
// The one way a slot's layers go (a removal that forgot a surface left it showing: an alarm's
// outer ring).
func (a *App) clearSlot(slot string) {
	a.clearRing(slot)
	a.matrixStack.Remove(slot)
}

func (a *App) removeOuter(slot string) {
	if a.outerStack != nil {
		a.outerStack.Remove(slot)
	}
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
		k *= math.Sqrt(min(a.shownLevel()/math.Max(float64(a.store.get().ClockBright), 1), 1))
	}
	return min(max(k, 0), 1)
}

// capRing is dimRing, except for the warning lights (warningLights), which always shine at full:
// they must hold their own beside Station 3's bright ambilight and in a lit room, as a real
// beacon does.
func (a *App) capRing(name string, r display.RenderFunc[display.RingFrame], held bool) display.RenderFunc[display.RingFrame] {
	if warningLights[name] {
		return r
	}
	return a.dimRing(r, held)
}

// dimRing scales a ring layer's frames by ledLevel, read on every frame (the sensor moves).
func (a *App) dimRing(r display.RenderFunc[display.RingFrame], held bool) display.RenderFunc[display.RingFrame] {
	return func(now time.Time, below display.RingFrame) (display.RingFrame, bool) {
		f, done := r(now, below)
		k := a.ledLevel(held)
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
func (a *App) setYield(slot string, yield func() bool) {
	if yield == nil {
		a.yields.Delete(slot)
		return
	}
	a.yields.Store(slot, yield)
}

func (a *App) yieldOf(slot string) func() bool {
	if y, ok := a.yields.Load(slot); ok {
		return y.(func() bool)
	}
	return nil
}
