package app

import (
	"cmp"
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
	Volume  int    `json:"volume,omitempty"`  // the sound's or the phrase's volume, percent of the speaker's (0 = 100: as it is)
	Say     string `json:"say,omitempty"`     // words Home Assistant says in the pipeline's voice (docs/alerts.md, "Saying aloud"); the text as it is, no random choice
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

func (lb *library) soundOK(n string) bool { return lb.soundPath(n) != "" }

func (lb *library) animOK(n string) bool {
	_, ok := lb.anim(n)
	return ok
}

// roll makes a step's random choices (sound, phrase, animation, expression: "a,b,c"), each
// among what this speaker has, once per showing.
func (lb *library) roll(st scenarioStep) scenarioStep {
	st.Sound = oneOf(st.Sound, lb.soundOK)
	st.Phrase = oneOf(st.Phrase, lb.soundOK)
	st.Express = oneOf(st.Express, lb.refAvailable)
	if st.Anim != "" {
		st.Anim = oneOf(st.Anim, lb.animOK)
	} else {
		st.Matrix = oneOf(st.Matrix, lb.animOK)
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
func (se *showEngine) renewMoment(slot, name string, ttl time.Duration) bool {
	se.seqs.mu.Lock()
	defer se.seqs.mu.Unlock()
	r := se.seqs.runs[slot]
	if r == nil || r.moment != name {
		return false
	}
	if r.deadline != nil && ttl > 0 {
		r.deadline.Reset(ttl)
		if r.keptRing { // its layer was pushed for the first TTL: it lives on with the show
			se.stage.ring.Keep(slot, ttl)
			if se.stage.outer != nil {
				se.stage.outer.Keep(slot, ttl)
			}
		}
	}
	return true
}

// mark records that slot's running sequence shows moment name.
func (q *sequences) mark(slot, name string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if r := q.runs[slot]; r != nil {
		r.moment = name
	}
}

// cancelSteps stops the sequence running in slot, if any (its layers stay for the caller), and
// the sound layered beside it (layers.go).
func (q *sequences) cancelSteps(slot string) { q.cancel(slot, soundSlot(slot)) }

// ringName is the ring effect the step drives: its own, or its expression's ring part ("" none).
func (st scenarioStep) ringName() string {
	return cmp.Or(st.Ring, expressions[st.Express].ring)
}

// stepAvailable: the step shows or plays something on this speaker.
func (lb *library) stepAvailable(st scenarioStep) bool {
	if st.Sound == surfaceNone || st.Phrase == surfaceNone || st.Ring == surfaceNone || st.anim() == surfaceNone || st.Say != "" {
		return true // a surface emptied on purpose (layers.go)
	}
	if st.Sound != "" && anyOf(st.Sound, lb.soundOK) || st.Phrase != "" && anyOf(st.Phrase, lb.soundOK) {
		return true
	}
	if st.Express != "" && anyOf(st.Express, lb.refAvailable) {
		return true
	}
	if st.Ring != "" && lb.hasRing() && stepEffect(st.Ring, st.Color, st.Period) != nil {
		return true
	}
	if n := st.anim(); n != "" && lb.hasFront() && anyOf(n, lb.animOK) {
		return true
	}
	return st.Text != "" && lb.front() != nil
}

// stepLength is how long a step lasts: its ms, else its animation's (or expression's) one pass,
// else its sound's length.
func (lb *library) stepLength(st scenarioStep) time.Duration {
	if st.Ms > 0 {
		return time.Duration(min(st.Ms, maxSequenceMs)) * time.Millisecond
	}
	for _, n := range []string{st.anim(), st.Express} {
		if n == "" || !lb.hasFront() {
			continue
		}
		if c, ok := lb.anim(n); ok && c.Duration() > 0 {
			return c.Duration()
		}
	}
	if d := max(lb.soundLen(st.Sound), lb.soundLen(st.Phrase)); d > 0 {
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
func (se *showEngine) runSteps(p placement, steps []scenarioStep, keptRing string) {
	slot, ttl := p.slot, p.ttl
	se.seqs.cancelSteps(slot)
	keepRing := keptRing != ""
	run := se.seqs.begin(slot, ttl, keepRing)
	stop := run.stop
	if keepRing {
		if r := effect(keptRing); r != nil {
			se.host.putRing(slot, p.kept, ttl, keptRing, false, r)
		}
		if eff := se.host.outerEffect(slot, "", keptRing); eff != "" {
			if r := effect(eff); r != nil {
				se.host.putOuter(slot, p.kept, ttl, eff, r)
			}
		}
	}
	mine := func() bool { return se.seqs.current(slot, run) } // the slot still runs this show
	end := func() {
		se.seqs.finish(slot, run, func() {
			se.stage.clear(slot)
		})
	}
	var deadline <-chan time.Time
	if run.deadline != nil {
		deadline = run.deadline.C
	}
	// show starts step i (the first one before returning, so the caller's slot is never empty)
	// and reports how long it lasts; held = it stays until the slot moves on.
	show := func(i int) (d time.Duration, held bool) {
		st := se.lib.roll(steps[i])
		if i == len(steps)-1 && st.Hold {
			se.showStep(p, st, 0, true, keepRing)
			se.loopSound(slot, steps[i], st, stop, mine)
			return 0, true
		}
		d = se.lib.stepLength(st)
		se.showStep(p, st, d, false, keepRing)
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
func (se *showEngine) showStep(p placement, st scenarioStep, d time.Duration, hold, keepRing bool) {
	slot, prio, ringPrio := p.slot, p.front, p.ring
	ring, front := keepRing, false
	if st.Express != "" {
		se.expressIn(slot, st.Express, d, prio, keepRing) // replaces or clears both surfaces itself
		ring, front = true, true
	}
	if st.Ring != "" {
		if r := stepEffect(st.Ring, st.Color, st.Period); r != nil {
			se.host.putRing(slot, ringPrio, d, st.Ring, st.Strip == "follow", r)
			ring = true
		}
	}
	outer := false
	if eff := se.host.outerEffect(slot, st.Outer, st.Ring); eff != "" {
		if r := stepEffect(eff, st.Color, st.Period); r != nil {
			se.host.putOuter(slot, ringPrio, d, eff, r)
			outer = true
		}
	}
	if !outer && !(keepRing && st.Outer == "") { // runSteps' ring keeps its outer mirror too
		se.stage.removeOuter(slot)
	}
	if n := st.anim(); n != "" && se.lib.hasFront() {
		if c, ok := se.lib.anim(n); ok {
			loop := c.Looping() || hold
			se.stage.front.Push(slot, prio, d, c.Play(loop, !loop, se.drive))
			front = true
		}
	}
	if st.Text != "" && se.lib.front() != nil {
		se.stage.front.Push(slot, prio, d, se.host.marqueeOf(st.Text))
		front = true
	}
	if !front && st.Else != "" {
		if r := se.elseFront(st.Else); r != nil {
			se.stage.front.Push(slot, prio, d, r)
			front = true
		}
	}
	if st.Sound != "" {
		se.host.playSound(slot, cue{name: st.Sound, volume: st.Volume})
	}
	if st.Phrase != "" {
		se.host.playSound(slot, cue{name: st.Phrase, phrase: true, volume: st.Volume})
	}
	if st.Say != "" && st.Say != surfaceNone {
		se.host.say(st.Say)
	}
	if !ring { // (the outer ring's layer was dealt with above)
		se.stage.ring.Remove(slot)
		se.stage.unfollowRing(slot)
	}
	if !front {
		se.stage.front.Remove(slot)
	}
}

// elseFront is a step's front when its animation is not on this display: "blank" (a dark front:
// the time is unknown while booting), "setup" (the display's setup-mode scene), "alarm" (a
// blinking 00:00). nil for an unknown one or no front display.
func (se *showEngine) elseFront(name string) display.RenderFunc[display.FrontFrame] {
	if se.lib.front() == nil {
		return nil
	}
	switch name {
	case "blank":
		return func(time.Time, display.FrontFrame) (display.FrontFrame, bool) { return display.FrontFrame{}, false }
	case "setup":
		return func(time.Time, display.FrontFrame) (display.FrontFrame, bool) {
			return se.lib.front().SetupMode(se.drive()), false
		}
	case "alarm":
		return func(now time.Time, _ display.FrontFrame) (display.FrontFrame, bool) {
			if now.UnixMilli()/400%2 == 0 {
				return se.lib.front().Text("00:00", se.drive()), false
			}
			return display.FrontFrame{}, false
		}
	}
	return nil
}

// loopSound repeats a held step's sound (soundLoopGap apart) while the slot runs this show (stop
// open and mine): a ring tone. The step itself played it once already.
func (se *showEngine) loopSound(slot string, step, played scenarioStep, stop <-chan struct{}, mine func() bool) {
	pick := func(st scenarioStep) (string, bool) {
		if st.Sound != "" {
			return st.Sound, false
		}
		return st.Phrase, true
	}
	name, _ := pick(played)
	d := se.lib.soundLen(name)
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
			name, phrase := pick(scenarioStep{Sound: oneOf(step.Sound, se.lib.soundOK), Phrase: oneOf(step.Phrase, se.lib.soundOK)})
			se.host.playSound(slot, cue{name: name, phrase: phrase, volume: step.Volume})
			d = se.lib.soundLen(name)
		}
	}()
}

// endShow ends what slot shows and plays: the sequence, its layers and its sound.
func (se *showEngine) endShow(slot string) {
	se.unexpress(slot)
	se.host.stopSound(slot)
}

// stopSound stops the sounds of a show in slot (its own and its layered one).
func (a *App) stopSound(slot string) {
	if a.player != nil {
		a.player.StopBlipOn(slot)
		a.player.StopBlipOn(soundSlot(slot))
	}
}

// soundEnd is how long after its start a sequence's last sound ends (0: it plays none here): what
// a caller waits for before its own audio (the announce chime before an announcement).
func (lb *library) soundEnd(steps []scenarioStep) time.Duration {
	var at, end time.Duration
	for _, st := range steps {
		if d := max(lb.soundLen(st.Sound), lb.soundLen(st.Phrase)); d > 0 {
			end = max(end, at+d)
		}
		at += lb.stepLength(st)
	}
	return end
}
