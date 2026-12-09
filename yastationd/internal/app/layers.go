package app

import (
	"time"
)

// Layers per surface (docs/asset-packs.md, "Layers per surface"): a moment's show is the top
// layer's (the first pack in the theme stack that defines the moment, else the built-in theme),
// but only for the surfaces it names — the front display, the ring, the sound. A surface it
// leaves out comes from the next layer down that names it, down to the built-in theme. So a
// picture-only pack keeps the call's ring tone and ring, and a sound pack keeps the pictures.
// A layer that wants a surface empty says so: "sound": "none", "ring": "none", "anim": "none"
// in a step, or the references "sound:none", "ring:none", "anim:none".

// theme is what a moment shows on this speaker: its definitions by layer (the packs of the stack,
// then the board's and the built-in defaults), and what the layers under the top show add for the
// surfaces it leaves out. It only works out what to show (data: shows and steps); showing it is
// the App's (showLayers).
type theme struct {
	lib   *library
	packs *packStore
	stack func() []string            // the packs worn, top first (App.themeStack)
	kind  func() string              // this speaker's display kind as packs name it
	board func() map[string][]string // the board profile's own moments
}

// surfaceNone is the name that empties a surface on purpose.
const surfaceNone = "none"

type surfaces struct{ front, ring, sound bool }

// stepSurfaces: what a step names (an empty "none" counts: it names the surface as empty).
func stepSurfaces(st scenarioStep) surfaces {
	return surfaces{
		front: st.anim() != "" || st.Text != "" || st.Else != "" || (st.Express != "" && st.Express != surfaceNone),
		ring:  st.ringName() != "" || st.Outer != "",
		sound: st.Sound != "" || st.Phrase != "" || st.Say != "",
	}
}

// surfacesOf: what a show names.
func (th *theme) surfacesOf(s show) surfaces {
	if steps, ok := th.steps(s); ok {
		var u surfaces
		for _, st := range steps {
			v := stepSurfaces(st)
			u.front, u.ring, u.sound = u.front || v.front, u.ring || v.ring, u.sound || v.sound
		}
		return u
	}
	// a bare reference: an expression (front, and its ring part) or a front animation
	return surfaces{front: true, ring: refExpression(s.Ref).ring != ""}
}

// layers: the moment's definitions, top first: each pack of the stack that defines it,
// then the built-in theme.
func (th *theme) layers(name string) [][]show { return th.layersWith(name, "", nil) }

// layersWith is layers as it would be with draft saved as pack's definition of the
// moment (the moments editor's preview): in pack's place in the stack, instead of what pack has
// now; on top when pack is not worn. pack "" = as it is.
func (th *theme) layersWith(name, pack string, draft []show) [][]show {
	var out [][]show
	packs := th.packs.all()
	kind := th.kind()
	placed := pack == ""
	for _, id := range th.stack() {
		if id == pack {
			out, placed = append(out, draft), true
			continue
		}
		p := packs[id]
		if p == nil {
			continue
		}
		for _, k := range []string{kind, "any"} {
			if c, ok := p.Moments[k][name]; ok {
				out = append(out, c)
				break
			}
		}
	}
	if !placed {
		out = append([][]show{draft}, out...)
	}
	return append(out, th.defaults(name))
}

// firstAvailable is a layer's first show this speaker can play.
func (lb *library) firstAvailable(layer []show) (show, bool) {
	for _, s := range layer {
		if lb.available(s) {
			return s, true
		}
	}
	return show{}, false
}

// layered is what a moment adds under the top show for the surfaces the top one leaves out: a
// ring effect kept under the whole show, and steps that play only sound (both "" / nil when the
// top names them, or nothing below has them). top is the index of the top show's layer.
func (th *theme) layered(layers [][]show, top int, s0 show) (ring string, sound []scenarioStep) {
	need := th.surfacesOf(s0)
	for _, layer := range layers[top+1:] {
		if need.ring && need.sound {
			break
		}
		s, ok := th.lib.firstAvailable(layer)
		if !ok {
			continue
		}
		have := th.surfacesOf(s)
		if !need.ring && have.ring {
			need.ring = true
			ring = th.ringOf(s)
		}
		if !need.sound && have.sound {
			need.sound = true
			sound = th.soundOnly(s)
		}
	}
	if ring == surfaceNone {
		ring = ""
	}
	return ring, sound
}

// ringOf: the ring effect a show starts with (its first step's, or a bare expression's).
func (th *theme) ringOf(s show) string {
	steps, ok := th.steps(s)
	if !ok {
		return refExpression(s.Ref).ring
	}
	for _, st := range steps {
		if r := st.ringName(); r != "" {
			return r
		}
	}
	return ""
}

// soundOnly is a show's steps with only their sounds, each lasting as long as before (a step
// that showed something but played nothing becomes a pause).
func (th *theme) soundOnly(s show) []scenarioStep {
	steps, _ := th.steps(s)
	out := make([]scenarioStep, 0, len(steps))
	silent := true
	for _, st := range th.timed(steps) {
		n := scenarioStep{Sound: st.Sound, Phrase: st.Phrase, Volume: st.Volume, Say: st.Say, Ms: st.Ms, Hold: st.Hold}
		if n.Sound == surfaceNone {
			n.Sound = ""
		}
		if n.Phrase == surfaceNone {
			n.Phrase = ""
		}
		if n.Say == surfaceNone {
			n.Say = ""
		}
		if n.Sound != "" || n.Phrase != "" || n.Say != "" {
			silent = false
		}
		out = append(out, n)
	}
	if silent {
		return nil
	}
	return out
}

// withoutSound is steps with their sounds taken out, each lasting as long as before.
func (th *theme) withoutSound(steps []scenarioStep) []scenarioStep {
	out := th.timed(steps)
	for i := range out {
		out[i].Sound, out[i].Phrase, out[i].Say, out[i].Volume = "", "", "", 0
	}
	return out
}

// timed is a copy of steps with each step's length written into it (but a held last step, which
// has none), so a step lasts the same after a part that set its length is taken out of it.
func (th *theme) timed(steps []scenarioStep) []scenarioStep {
	out := make([]scenarioStep, len(steps))
	for i, st := range steps {
		if st.Ms == 0 && !(st.Hold && i == len(steps)-1) {
			st.Ms = int(th.lib.stepLength(st) / time.Millisecond)
		}
		out[i] = st
	}
	return out
}

// soundSlot is the slot a moment's layered sound runs in, beside its own slot.
func soundSlot(slot string) string { return slot + "#sound" }

// bareSteps is a bare reference as one step (so a layered ring or sound can run beside it): held
// when the moment is (ttl 0), else lasting the ttl.
func bareSteps(ref string, ttl time.Duration) []scenarioStep {
	if ttl == 0 {
		return []scenarioStep{{Express: ref, Hold: true}}
	}
	return []scenarioStep{{Express: ref, Ms: int(ttl / time.Millisecond)}}
}

// showMoment shows a moment where p says, from its layers: the top available show, with what the
// layers below give for the surfaces it leaves out. Reports whether it showed anything and when its
// last sound ends.
func (se *showEngine) showMoment(p placement, name string, silent bool) (bool, time.Duration) {
	return se.showLayers(p, se.theme.layers(name), silent)
}

// showLayers is showMoment of the given layers, top first (a moment's own, or with a draft of the
// owner's on top: the moments editor's preview).
func (se *showEngine) showLayers(p placement, layers [][]show, silent bool) (bool, time.Duration) {
	// The top layer is the first that defines the moment: when nothing of it plays here (or it is
	// an empty list, the moment turned off), nothing shows — the surfaces below come only under
	// a show of it.
	if s, ok := se.lib.firstAvailable(layers[0]); ok {
		ring, sound := se.theme.layered(layers, 0, s)
		steps, isSteps := se.theme.steps(s)
		if silent { // the picture and the ring only (alerts in the quiet mode)
			sound = nil
			if isSteps {
				steps = se.theme.withoutSound(steps)
			}
		}
		if !isSteps {
			ref := oneOf(s.Ref, se.lib.refAvailable)
			if ring == "" && sound == nil {
				return se.expressAt(p.slot, ref, p.ttl, p.front), 0
			}
			steps = bareSteps(ref, p.ttl)
		}
		se.runSteps(p, steps, ring)
		if sound != nil {
			se.runSteps(p.sound(), sound, "")
		}
		return true, max(se.lib.soundEnd(steps), se.lib.soundEnd(sound))
	}
	return false, 0
}
