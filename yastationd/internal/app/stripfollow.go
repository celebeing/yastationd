package app

import (
	"sync"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/display"
	"github.com/celebeing/yastationd/yastationd/internal/hw"
)

// The rear strip following the ring (Station 3): a ring layer can take the strip along, which
// then shows the light of the ring's pixels at the back (display.StripFromRing), so it swells as a
// beam sweeps past it and flashes with a strobe's rear half. The strip renders the same effect
// at its own, faster tick, so it stays in phase with the ring. It follows only while that layer
// is the ring's top; then the strip shows what it would have (the HA light, a stream, music):
// nothing of its state is touched. The warning lights always take the strip along; a step does
// with "strip": "follow". docs/asset-packs.md, "What a default can use".

type stripFollow struct {
	mu   sync.Mutex
	slot string // the ring layer the strip follows ("" = none; followBaseSlot = the HA light's effect)
	r    display.RenderFunc[display.RingFrame]
}

// followBaseSlot names the ring's base (HA's light with a warning effect selected).
const followBaseSlot = "base"

// stripFollows reports whether a ring effect takes the strip along by itself.
func stripFollows(effect string) bool { return warningLights[effect] }

// followRing makes the strip follow slot's ring layer r.
func (a *App) followRing(slot string, r display.RenderFunc[display.RingFrame]) {
	a.follow.mu.Lock()
	a.follow.slot, a.follow.r = slot, r
	a.follow.mu.Unlock()
}

// unfollowRing lets the strip go if it follows slot (the slot shows something else now).
func (a *App) unfollowRing(slot string) {
	a.follow.mu.Lock()
	if a.follow.slot == slot {
		a.follow.slot, a.follow.r = "", nil
	}
	a.follow.mu.Unlock()
}

// followedStrip is the strip's frame while it follows a ring layer that is the ring's top, else nil.
func (a *App) followedStrip(now time.Time, n int) []hw.RGBW {
	a.follow.mu.Lock()
	slot, r := a.follow.slot, a.follow.r
	a.follow.mu.Unlock()
	if r == nil || a.ring.Pixels() < 3 {
		return nil
	}
	top := a.ringStack.Top().Name
	if slot == followBaseSlot && top != "" || slot != followBaseSlot && top != slot {
		return nil // covered by another layer, or gone
	}
	f, _ := r(now, display.Blank(a.ring.Pixels()))
	return display.StripFromRing(f, a.prof.Ring.Rear, n)
}
