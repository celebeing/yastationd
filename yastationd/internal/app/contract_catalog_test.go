package app

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/display"
	"github.com/celebeing/yastationd/yastationd/internal/hw"
)

// The ring effects by name: where each name is known (HA's effect list, a step's "ring", the
// status moments, the light's base layer), its priority as an overlay, and what it draws.
func TestContractRingEffects(t *testing.T) {
	names := map[string]bool{}
	for _, n := range ringEffects {
		names[n] = true
	}
	for _, n := range statusEffects {
		names[n] = true
	}
	for n := range colourEffects {
		names[n] = true
	}
	for n, e := range expressions {
		names[n] = true
		if e.ring != "" {
			names[e.ring] = true
		}
	}
	for n := range warningLights {
		names[n] = true
	}
	names["rainbow"], names["no-such-effect"], names[""] = true, true, true
	var sorted []string
	for n := range names {
		sorted = append(sorted, n)
	}
	sort.Strings(sorted)

	start := time.Date(2026, 10, 26, 12, 0, 0, 0, time.UTC) // every effect made below starts here
	display.TimeNow = func() time.Time { return start }
	defer func() { display.TimeNow = time.Now }()
	var b strings.Builder
	fmt.Fprintf(&b, "HA effect list: %s\n", strings.Join(ringEffects, " "))
	fmt.Fprintf(&b, "status effects: %s\n", strings.Join(statusEffects, " "))
	fmt.Fprintf(&b, "expression select: %s\n\n", strings.Join(expressionNames, " "))
	hex := func(r display.RenderFunc[display.RingFrame], start time.Time, ms int) string {
		f, done := r(start.Add(time.Duration(ms)*time.Millisecond), display.Blank(12))
		var s strings.Builder
		fmt.Fprintf(&s, "+%dms done=%v:", ms, done)
		for _, p := range f {
			fmt.Fprintf(&s, " %02x%02x%02x", p.R, p.G, p.B)
		}
		return s.String()
	}
	for _, n := range sorted {
		fmt.Fprintf(&b, "%q: ha=%v overlay_prio=%d warning=%v strip_follows=%v holds=%v\n",
			n, validRingEffect(n), overlayPrio(n), warningLights[n], stripFollows(n), ringHolds(n))
		if r := effect(n); r != nil {
			fmt.Fprintf(&b, "  effect %s\n  effect %s\n", hex(r, start, 110), hex(r, start, 425)) // off every effect's edges (a blink's flip, a strobe's phase)
		} else {
			b.WriteString("  effect: none\n")
		}
		if r := stepEffect(n, []int{10, 200, 30}, 0); r != nil {
			fmt.Fprintf(&b, "  step (10,200,30) %s\n", hex(r, start, 110))
		} else {
			b.WriteString("  step: none\n")
		}
		if r := baseEffect(n, hw.RGB{R: 100, G: 50, B: 25}, 128); r != nil {
			fmt.Fprintf(&b, "  base (100,50,25)@128 %s\n", hex(r, start, 110))
		} else {
			b.WriteString("  base: none\n")
		}
	}
	b.WriteString("\nexpressions:\n")
	var ex []string
	for n := range expressions {
		ex = append(ex, n)
	}
	sort.Strings(ex)
	for _, n := range ex {
		fmt.Fprintf(&b, "  %s: %+v\n", n, expressions[n])
	}
	golden(t, "contract_ring_effects.golden", []byte(b.String()))
}

// The moments: the catalogue in the web app's order with where each shows, and what each plays by
// default on a 7-segment speaker and on a pixel-screen one (no packs, no owner's moments).
func TestContractMoments(t *testing.T) {
	var b strings.Builder
	seg, px := themeTestApp(t), pixelPackApp(t)
	for _, m := range momentCatalog {
		fmt.Fprintf(&b, "%s\n  when: %s\n  slot=%q prio=%d ring_prio=%d ttl=%v yields=%v indicator=%v\n",
			m.Name, m.When, m.slot, m.prio, m.ringPrio, m.ttl, m.yield != nil, m.indicator)
		for _, k := range []struct {
			kind string
			a    *App
		}{{"seg7", seg}, {"pixels", px}} {
			layers, err := json.Marshal(k.a.momentLayers(m.Name))
			if err != nil {
				t.Fatal(err)
			}
			fmt.Fprintf(&b, "  %s (%s): %s\n", k.kind, k.a.packDisplay(), layers)
		}
	}
	golden(t, "contract_moments.golden", []byte(b.String()))
}

// What a speaker publishes when it connects: every state object and its first value, for a
// speaker fresh from the defaults.
func TestContractInitialState(t *testing.T) {
	r := contractApp(t)
	r.publishAllState()
	states := r.states.snapshot()
	var objs []string
	for o := range states {
		objs = append(objs, o)
	}
	sort.Strings(objs)
	var b strings.Builder
	for _, o := range objs {
		if o == "version" || o == "version_info" {
			continue // the build's
		}
		fmt.Fprintf(&b, "%s = %s\n", o, states[o].value)
	}
	golden(t, "contract_initial_state.golden", []byte(b.String()))
}
