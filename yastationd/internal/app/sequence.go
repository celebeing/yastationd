package app

import (
	"cmp"
	"math"
	"math/rand"
	"strings"
	"sync"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/display"
)

// Sequences: steps played in one slot, one after another (a scenario, a moment's own sequence).
// Each slot runs at most one; showing anything else in the slot (express, unexpress, a new
// sequence) stops it. A step's fields play in parallel on their surfaces; the next step replaces
// them in place, so there is no blank between steps.

// scenarioStep is one step: an expression and/or explicit surface parts.
type scenarioStep struct {
	Express string `json:"express,omitempty"` // an expression (ring + front)
	Anim    string `json:"anim,omitempty"`    // an animation of the front display
	Matrix  string `json:"matrix,omitempty"`  // the same, the older name
	Ring    string `json:"ring,omitempty"`    // a ring effect (effects.go)
	Outer   string `json:"outer,omitempty"`   // the outer ring, where a board has one (Mini 3 Pro): an effect, "off"; "" = the ring's (not for indicators)
	Text    string `json:"text,omitempty"`    // front-display text (scrolls when long)
	Color   []int  `json:"color,omitempty"`   // [r,g,b] of a coloured ring shape (pulse, comet, blink, flash, solid)
	Period  int    `json:"period,omitempty"`  // its period in ms (0 = the shape's own)
	Else    string `json:"else,omitempty"`    // the front when the anim is not on this display: blank, setup, alarm
	Sound   string `json:"sound,omitempty"`   // a sound name (sounds.go), played beside everything else
	Phrase  string `json:"phrase,omitempty"`  // a sound name played as speech: other playback stops
	Ms      int    `json:"ms,omitempty"`      // how long; 0 = the animation's own length
	Hold    bool   `json:"hold,omitempty"`    // the last step stays (looping, its sound too) until the slot moves on
	Strip   string `json:"strip,omitempty"`   // "follow": the rear strip follows this step's ring at the back (stripfollow.go); the warning lights always do
}

// oneOf picks one of a random choice "a,b,c" among the names ok accepts ("" when none does); a
// name without a comma is itself. Each name may still list fallbacks ("a|b", a sound).
func oneOf(names string, ok func(string) bool) string {
	alts := strings.Split(names, ",")
	if len(alts) == 1 {
		return names
	}
	var good []string
	for _, n := range alts {
		if n = strings.TrimSpace(n); n != "" && ok(n) {
			good = append(good, n)
		}
	}
	if len(good) == 0 {
		return ""
	}
	return good[rand.Intn(len(good))]
}

// anyOf: ok accepts one of the names of a random choice (or the name itself).
func anyOf(names string, ok func(string) bool) bool {
	for _, n := range strings.Split(names, ",") {
		if n = strings.TrimSpace(n); n != "" && ok(n) {
			return true
		}
	}
	return false
}

func (a *App) soundOK(n string) bool { return a.soundPath(n) != "" }

func (a *App) animOK(n string) bool {
	_, ok := a.frontAnim(n)
	return ok
}

// rollStep makes a step's random choices (sound, phrase, animation, expression: "a,b,c"), each
// among what this speaker has, once per showing.
func (a *App) rollStep(st scenarioStep) scenarioStep {
	st.Sound = oneOf(st.Sound, a.soundOK)
	st.Phrase = oneOf(st.Phrase, a.soundOK)
	st.Express = oneOf(st.Express, a.refAvailable)
	if st.Anim != "" {
		st.Anim = oneOf(st.Anim, a.animOK)
	} else {
		st.Matrix = oneOf(st.Matrix, a.animOK)
	}
	return st
}

func (st scenarioStep) anim() string {
	if st.Anim != "" {
		return st.Anim
	}
	return st.Matrix
}

const (
	soundLoopGap  = 1500 * time.Millisecond // the pause between repeats of a held step's sound (a ring tone)
	stepDefault   = 2 * time.Second         // a step with no length and no animation to take one from
	maxSequenceMs = 5 * 60 * 1000           // a step is cut at 5 min: a sequence is a show, not a mode
)

// sequences are the shows running as steps, one per slot.
type sequences struct {
	mu   sync.Mutex
	runs map[string]*seqRun
}

// seqRun is one run of steps in a slot.
type seqRun struct {
	stop     chan struct{} // closed when another show takes the slot, or the slot is ended
	moment   string        // the moment it shows ("" none: a scenario, a hook's show)
	deadline *time.Timer   // nil: no TTL
	keptRing bool          // a ring kept under the steps for the show's TTL (runSteps's keptRing)
}

// begin registers a new run in slot (the caller has cancelled the one before).
func (q *sequences) begin(slot string, ttl time.Duration, keptRing bool) *seqRun {
	r := &seqRun{stop: make(chan struct{}), keptRing: keptRing}
	if ttl > 0 {
		r.deadline = time.NewTimer(ttl)
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.runs == nil {
		q.runs = map[string]*seqRun{}
	}
	q.runs[slot] = r
	return r
}

// cancel stops the runs of slots, if any.
func (q *sequences) cancel(slots ...string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, s := range slots {
		if r := q.runs[s]; r != nil {
			close(r.stop)
			delete(q.runs, s)
		}
	}
}

// current: r is still the run of slot.
func (q *sequences) current(slot string, r *seqRun) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.runs[slot] == r
}

// running: slot has a run.
func (q *sequences) running(slot string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.runs[slot] != nil
}

// finish forgets r if it is still the run of slot, and then calls then with the registry still
// locked (so a new show of the slot cannot start between the two).
func (q *sequences) finish(slot string, r *seqRun, then func()) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.runs[slot] == r {
		delete(q.runs, slot)
		then()
	}
}

// renewMoment: slot already runs moment name's show (as steps); its TTL starts over (ttl) instead
// of the show starting again. The voice stages are fired again on every HA event of the stage,
// and a show that starts over would play its sound again ("hm" twice at the wake). Hooks (a
// volume key's sound) always start again.
func (a *App) renewMoment(slot, name string, ttl time.Duration) bool {
	a.seqs.mu.Lock()
	defer a.seqs.mu.Unlock()
	r := a.seqs.runs[slot]
	if r == nil || r.moment != name {
		return false
	}
	if r.deadline != nil && ttl > 0 {
		r.deadline.Reset(ttl)
		if r.keptRing { // its layer was pushed for the first TTL: it lives on with the show
			a.ringStack.Keep(slot, ttl)
			if a.outerStack != nil {
				a.outerStack.Keep(slot, ttl)
			}
		}
	}
	return true
}

// markMoment records that slot's running sequence shows moment name.
func (a *App) markMoment(slot, name string) {
	a.seqs.mu.Lock()
	defer a.seqs.mu.Unlock()
	if r := a.seqs.runs[slot]; r != nil {
		r.moment = name
	}
}

// cancelSteps stops the sequence running in slot, if any (its layers stay for the caller), and
// the sound layered beside it (layers.go).
func (a *App) cancelSteps(slot string) { a.seqs.cancel(slot, soundSlot(slot)) }

// ringName is the ring effect the step drives: its own, or its expression's ring part ("" none).
func (st scenarioStep) ringName() string {
	return cmp.Or(st.Ring, expressions[st.Express].ring)
}

// stepsHaveRing: some step drives the ring (a ring effect, or an expression with a ring part).
func stepsHaveRing(steps []scenarioStep) bool {
	for _, st := range steps {
		if st.ringName() != "" {
			return true
		}
	}
	return false
}

// stepAvailable: the step shows or plays something on this speaker.
func (a *App) stepAvailable(st scenarioStep) bool {
	if st.Sound == surfaceNone || st.Phrase == surfaceNone || st.Ring == surfaceNone || st.anim() == surfaceNone {
		return true // a surface emptied on purpose (layers.go)
	}
	if st.Sound != "" && anyOf(st.Sound, a.soundOK) || st.Phrase != "" && anyOf(st.Phrase, a.soundOK) {
		return true
	}
	if st.Express != "" && anyOf(st.Express, a.refAvailable) {
		return true
	}
	if st.Ring != "" && a.ring != nil && stepEffect(st.Ring, st.Color, st.Period) != nil {
		return true
	}
	if n := st.anim(); n != "" && a.frontClips() && anyOf(n, a.animOK) {
		return true
	}
	return st.Text != "" && a.front != nil
}

// stepLength is how long a step lasts: its ms, else its animation's (or expression's) one pass,
// else its sound's length.
func (a *App) stepLength(st scenarioStep) time.Duration {
	if st.Ms > 0 {
		return time.Duration(min(st.Ms, maxSequenceMs)) * time.Millisecond
	}
	for _, n := range []string{st.anim(), st.Express} {
		if n == "" || !a.frontClips() {
			continue
		}
		if c, ok := a.frontAnim(n); ok && c.Duration() > 0 {
			return c.Duration()
		}
	}
	if d := max(a.soundLen(st.Sound), a.soundLen(st.Phrase)); d > 0 {
		return d
	}
	return stepDefault
}

// placement is where a show goes and for how long: its slot, the priorities of its front part
// (front), of its steps' rings (ring) and of a ring kept under the whole show (kept), and its
// TTL (0: as long as the show itself, or until the slot moves on).
type placement struct {
	slot              string
	front, ring, kept int
	ttl               time.Duration
}

// placeIn is an ordinary show's placement in slot: the front at the expressions' priority, its
// rings at the scenarios' (under the voice stages).
func placeIn(slot string) placement {
	return placement{slot: slot, front: display.PrioExpression, ring: display.PrioScenario}
}

// lasting is p ending after ttl.
func (p placement) lasting(ttl time.Duration) placement { p.ttl = ttl; return p }

// sound is p for the sounds layered beside the show (layers.go): the slot's sound slot.
func (p placement) sound() placement { p.slot, p.kept = soundSlot(p.slot), 0; return p }

// runSteps plays steps where p says. p.ttl > 0 ends the whole show after it; without it the show
// ends with its last step, or stays on a last step marked hold. keptRing, when set, is a ring
// effect kept under the whole show at p.kept (a voice stage's ring under the owner's front-only
// sequence).
func (a *App) runSteps(p placement, steps []scenarioStep, keptRing string) {
	slot, ttl := p.slot, p.ttl
	a.cancelSteps(slot)
	keepRing := keptRing != ""
	run := a.seqs.begin(slot, ttl, keepRing)
	stop := run.stop
	if keepRing {
		if r := effect(keptRing); r != nil {
			a.pushRing(slot, p.kept, ttl, keptRing, false, r)
		}
		if eff := a.outerEffect(slot, "", keptRing); eff != "" {
			if r := effect(eff); r != nil {
				a.pushOuter(slot, p.kept, ttl, eff, r)
			}
		}
	}
	mine := func() bool { return a.seqs.current(slot, run) } // the slot still runs this show
	end := func() {
		a.seqs.finish(slot, run, func() {
			a.clearSlot(slot)
		})
	}
	var deadline <-chan time.Time
	if run.deadline != nil {
		deadline = run.deadline.C
	}
	// show starts step i (the first one before returning, so the caller's slot is never empty)
	// and reports how long it lasts; held = it stays until the slot moves on.
	show := func(i int) (d time.Duration, held bool) {
		st := a.rollStep(steps[i])
		if i == len(steps)-1 && st.Hold {
			a.showStep(p, st, 0, true, keepRing)
			a.loopSound(slot, steps[i], st, stop, mine)
			return 0, true
		}
		d = a.stepLength(st)
		a.showStep(p, st, d, false, keepRing)
		return d, false
	}
	if len(steps) == 0 {
		end()
		return
	}
	d, held := show(0)
	go func() {
		for i := 1; ; i++ {
			var next <-chan time.Time
			if !held {
				next = time.After(d)
			}
			select {
			case <-stop:
				return
			case <-deadline:
				end()
				return
			case <-next:
			}
			if i == len(steps) {
				end()
				return
			}
			if !mine() {
				return
			}
			d, held = show(i)
		}
	}()
}

// showStep puts one step on the surfaces where p says, replacing the previous step's layers in place;
// a surface the step does not name is cleared (the ring not when keepRing). d is the step's
// length (0 = until the slot moves on); hold loops its animation.
func (a *App) showStep(p placement, st scenarioStep, d time.Duration, hold, keepRing bool) {
	slot, prio, ringPrio := p.slot, p.front, p.ring
	ring, front := keepRing, false
	if st.Express != "" {
		a.expressIn(slot, st.Express, d, prio, keepRing) // replaces or clears both surfaces itself
		ring, front = true, true
	}
	if st.Ring != "" {
		if r := stepEffect(st.Ring, st.Color, st.Period); r != nil {
			a.pushRing(slot, ringPrio, d, st.Ring, st.Strip == "follow", r)
			ring = true
		}
	}
	outer := false
	if eff := a.outerEffect(slot, st.Outer, st.Ring); eff != "" {
		if r := stepEffect(eff, st.Color, st.Period); r != nil {
			a.pushOuter(slot, ringPrio, d, eff, r)
			outer = true
		}
	}
	if !outer && !(keepRing && st.Outer == "") { // runSteps' ring keeps its outer mirror too
		a.removeOuter(slot)
	}
	if n := st.anim(); n != "" && a.frontClips() {
		if c, ok := a.frontAnim(n); ok {
			loop := c.Looping() || hold
			a.pushFront(slot, prio, d, c.Play(loop, !loop, a.brightness))
			front = true
		}
	}
	if st.Text != "" && a.front != nil {
		a.pushFront(slot, prio, d, a.marqueeOf(st.Text))
		front = true
	}
	if !front && st.Else != "" {
		if r := a.elseFront(st.Else); r != nil {
			a.pushFront(slot, prio, d, r)
			front = true
		}
	}
	if st.Sound != "" {
		a.playSound(slot, st.Sound, false)
	}
	if st.Phrase != "" {
		a.playSound(slot, st.Phrase, true)
	}
	if !ring {
		a.ringStack.Remove(slot)
		a.unfollowRing(slot)
	}
	if !front {
		a.matrixStack.Remove(slot)
	}
}

// elseFront is a step's front when its animation is not on this display: "blank" (a dark front:
// the time is unknown while booting), "setup" (the display's setup-mode scene), "alarm" (a
// blinking 00:00). nil for an unknown one or no front display.
func (a *App) elseFront(name string) display.RenderFunc[display.FrontFrame] {
	if a.front == nil {
		return nil
	}
	switch name {
	case "blank":
		return func(time.Time, display.FrontFrame) (display.FrontFrame, bool) { return display.FrontFrame{}, false }
	case "setup":
		return func(time.Time, display.FrontFrame) (display.FrontFrame, bool) {
			return a.front.SetupMode(a.brightness()), false
		}
	case "alarm":
		return func(now time.Time, _ display.FrontFrame) (display.FrontFrame, bool) {
			if now.UnixMilli()/400%2 == 0 {
				return a.front.Text("00:00", a.brightness()), false
			}
			return display.FrontFrame{}, false
		}
	}
	return nil
}

// pushRing and pushFront put a moment's layer on a surface; in a slot that yields (setYield) its
// ring turns see-through while the slot yields (the front never does). The ring layer is capped by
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

func (a *App) pushFront(slot string, prio int, ttl time.Duration, r display.RenderFunc[display.FrontFrame]) {
	a.matrixStack.Push(slot, prio, ttl, r)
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

// loopSound repeats a held step's sound (soundLoopGap apart) while the slot runs this show (stop
// open and mine): a ring tone. The step itself played it once already.
func (a *App) loopSound(slot string, step, played scenarioStep, stop <-chan struct{}, mine func() bool) {
	pick := func(st scenarioStep) (string, bool) {
		if st.Sound != "" {
			return st.Sound, false
		}
		return st.Phrase, true
	}
	name, _ := pick(played)
	d := a.soundLen(name)
	if d == 0 {
		return
	}
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(d + soundLoopGap):
			}
			if !mine() {
				return
			}
			// a random choice picks again on every repeat
			name, phrase := pick(scenarioStep{Sound: oneOf(step.Sound, a.soundOK), Phrase: oneOf(step.Phrase, a.soundOK)})
			a.playSound(slot, name, phrase)
			d = a.soundLen(name)
		}
	}()
}

// endShow ends what slot shows and plays: the sequence, its layers and its sound.
func (a *App) endShow(slot string) {
	a.unexpress(slot)
	if a.player != nil {
		a.player.StopBlipOn(slot)
		a.player.StopBlipOn(soundSlot(slot))
	}
}

// soundEnd is how long after its start a sequence's last sound ends (0: it plays none here): what
// a caller waits for before its own audio (the announce chime before an announcement).
func (a *App) soundEnd(steps []scenarioStep) time.Duration {
	var at, end time.Duration
	for _, st := range steps {
		if d := max(a.soundLen(st.Sound), a.soundLen(st.Phrase)); d > 0 {
			end = max(end, at+d)
		}
		at += a.stepLength(st)
	}
	return end
}
