package app

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/display"
)

// showHost is what a running show does on the speaker's surfaces and with its sound.
type showHost interface {
	putRing(slot string, prio int, ttl time.Duration, name string, follow bool, r ringFunc)
	putOuter(slot string, prio int, ttl time.Duration, name string, r ringFunc)
	outerEffect(slot, outer, ring string) string
	marqueeOf(text string) display.RenderFunc[display.FrontFrame]
	playSound(channel, name string, phrase bool) bool
	stopSound(slot string)
	say(text string) // asks Home Assistant to say it (alertState.say)
}

// showEngine is the speaker's shows: the library (what there is to show and play here), the
// theme (what a moment shows, by layer), and the shows running now, one per slot (seqs): it
// starts them (showLayers, runSteps, expressAt) and ends them (endShow, unexpress).
type showEngine struct {
	lib   library
	theme theme
	seqs  sequences

	host  showHost
	stage *stage
	drive func() int // the front display's drive scale now (dimmer.drive)
	log   *slog.Logger
}

// Moments: what happens in the CFW's life that the speaker reacts to (docs/display-expressions.md,
// "Moments"). Code that reacts to an event calls moment(), never express() with a picture: which
// picture fits is a per-platform choice. A moment resolves through the theme stack's packs, top
// first (the owner's editable packs among them, packs.go), then level 0: the board profile's
// moment.<name> (and <cfw>/board.conf), the defaults of the front display's kind (kindTheme), the
// default theme (defaulttheme.go), an expression of the same name; a candidate counts only if this speaker has it.

// show is one candidate of a moment: a reference — an expression ("wink"), a scenario
// ("scenario:startup"), an animation of the front display ("anim:media/Like", or a bare name), a
// sound ("sound:volume_sound"), a sound said as speech ("phrase:no_power"), a ring effect
// ("ring:degraded") — or a sequence of steps of its own. In JSON a reference is a string, a sequence
// {"steps": [...]}.
type show struct {
	Ref   string
	Steps []scenarioStep
}

func (s show) MarshalJSON() ([]byte, error) {
	if s.Steps != nil {
		return json.Marshal(struct {
			Steps []scenarioStep `json:"steps"`
		}{s.Steps})
	}
	return json.Marshal(s.Ref)
}

func (s *show) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) > 0 && b[0] == '"' {
		*s = show{}
		return json.Unmarshal(b, &s.Ref)
	}
	var v struct {
		Steps []scenarioStep `json:"steps"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	if len(v.Steps) == 0 {
		return fmt.Errorf("a sequence needs steps")
	}
	*s = show{Steps: v.Steps}
	return nil
}

func refs(names []string) []show {
	out := make([]show, len(names))
	for i, n := range names {
		out[i] = show{Ref: n}
	}
	return out
}

// momentFile is <cfw>/moments.json: where the owner's moments lived before they became the
// editable pack "custom" (v0.22). Found at start, it is folded into that pack and renamed .old.
const momentFile = "moments.json"

func (a *App) momentPath() string {
	return a.cfwFile(momentFile)
}

// foldOldMoments moves an old <cfw>/moments.json into the pack "custom" (its entries go in where
// the pack has none for the moment) and renames the file .old. A broken file is only renamed.
func (a *App) foldOldMoments() {
	b, err := os.ReadFile(a.momentPath())
	if err != nil {
		return
	}
	var m map[string][]show
	if err := json.Unmarshal(b, &m); err != nil {
		a.log.Warn("moments: the old moments.json is broken, left aside", "err", err)
		os.Rename(a.momentPath(), a.momentPath()+".old")
		return
	}
	for name, shows := range m {
		if _, ok := a.packs.moment(customPack, name); !ok {
			if err := a.packs.setMoment(customPack, name, shows); err != nil {
				a.log.Warn("moments: folding the old moments.json", "err", err)
				return
			}
		}
	}
	os.Rename(a.momentPath(), a.momentPath()+".old")
	a.log.Info("moments: the old moments.json is now the pack custom", "moments", len(m))
}

// setMoment stores candidates for name in the pack the Moments page edits (editTarget; nil: the
// pack's entry goes and the layers below show).
func (a *App) setMoment(name string, shows []show) error {
	return a.packs.setMoment(a.editTarget(), name, shows)
}

// frontKind is the front display's kind for the moment defaults ("" without one).
func (lb *library) frontKind() string {
	if lb.front() == nil {
		return ""
	}
	if k := lb.front().Kind(); !strings.HasPrefix(k, "pixels") {
		return k
	}
	return "pixels"
}

// defaults lists what a moment shows without the owner's choice, in order.
func (th *theme) defaults(name string) []show {
	if c, ok := th.board()[name]; ok {
		return refs(c)
	}
	if c, ok := kindTheme[th.lib.frontKind()][name]; ok {
		return c
	}
	if c, ok := defaultTheme[name]; ok {
		return c
	}
	return refs([]string{name})
}

// candidates lists what a moment may show on this speaker, in order.
func (th *theme) candidates(name string) []show {
	if c, _, ok := th.fromPack(name); ok {
		return c
	}
	return th.defaults(name)
}

// A reference is what a moment's candidate names besides steps of its own: "scenario:<name>"
// (a scenario file), "anim:<name>" (a front animation), "sound:<name>", "phrase:<name>",
// "ring:<effect>", or a bare name: an expression (a ring part and a front animation of that
// name), which for a name that is no expression is the front animation alone.
type refKind int

const (
	refBare refKind = iota
	refScenario
	refAnim
	refSound
	refPhrase
	refRing
	refSay
)

type ref struct {
	kind refKind
	name string // what follows the prefix; "a,b" picks one at random (anim, sound, phrase)
}

var refPrefixes = []struct {
	prefix string
	kind   refKind
}{{"scenario:", refScenario}, {"anim:", refAnim}, {"sound:", refSound}, {"phrase:", refPhrase}, {"ring:", refRing}, {"say:", refSay}}

func parseRef(s string) ref {
	for _, p := range refPrefixes {
		if name, ok := strings.CutPrefix(s, p.prefix); ok {
			return ref{p.kind, name}
		}
	}
	return ref{refBare, s}
}

// step is the reference as a step of a sequence; false for a scenario (its file's steps) and a
// bare name (an expression: express() shows it).
func (r ref) step() (scenarioStep, bool) {
	switch r.kind {
	case refAnim:
		return scenarioStep{Anim: r.name}, true
	case refSound:
		return scenarioStep{Sound: r.name}, true
	case refPhrase:
		return scenarioStep{Phrase: r.name}, true
	case refRing:
		return scenarioStep{Ring: r.name}, true
	case refSay:
		return scenarioStep{Say: r.name}, true
	}
	return scenarioStep{}, false
}

// refExpression is the expression a bare reference names (the first of "a,b"; the zero
// expression for a name that is none).
func refExpression(s string) expression { return expressions[strings.Split(s, ",")[0]] }

// refAvailable: the reference exists here — a scenario that loads, an expression with a part on
// one of this speaker's surfaces, or an animation of its front display.
func (lb *library) refAvailable(c string) bool {
	r := parseRef(c)
	switch r.kind {
	case refScenario:
		_, err := lb.scenario(r.name)
		return err == nil
	case refSay: // words: Home Assistant says them, whatever this speaker has
		return r.name != ""
	case refSound, refPhrase:
		return r.name == surfaceNone || anyOf(r.name, lb.soundOK) // "none": a surface emptied on purpose (layers.go)
	case refRing:
		return r.name == surfaceNone || (lb.hasRing() && effect(r.name) != nil)
	}
	c = r.name // an animation, or a bare name: an expression's ring or a front animation
	if r.kind == refAnim && c == surfaceNone {
		return true
	}
	if strings.Contains(c, ",") { // a random choice: one of them
		return anyOf(c, lb.refAvailable)
	}
	if e, ok := expressions[c]; ok && e.ring != "" && lb.hasRing() {
		return true
	}
	if lb.hasFront() {
		_, ok := lb.anim(c)
		return ok
	}
	return false
}

// available: the candidate can show something here (a sequence: one of its steps can).
func (lb *library) available(s show) bool {
	if s.Steps == nil {
		return lb.refAvailable(s.Ref)
	}
	for _, st := range s.Steps {
		if lb.stepAvailable(st) {
			return true
		}
	}
	return false
}

// moment shows the first available candidate of the moment in slot for ttl and reports whether
// anything was shown.
func (a *App) moment(slot, name string, ttl time.Duration) bool {
	return a.shows.momentAt(slot, name, ttl, display.PrioExpression)
}

// momentAt is moment with the front part at prio.
func (se *showEngine) momentAt(slot, name string, ttl time.Duration, prio int) bool {
	if se.renewMoment(slot, name, ttl) {
		return true // the voice stage again (HA's next event of it): its show goes on
	}
	e := expressions[name] // a voice stage: the ring under it, as the built-in layer's
	p := placement{slot: slot, front: prio, ring: display.PrioScenario, kept: cmp.Or(e.ringPrio, display.PrioScenario), ttl: ttl}
	shown, _ := se.showMoment(p, name, false)
	if shown {
		se.seqs.mark(slot, name)
	}
	return shown
}

// steps is what a show runs as steps; false for a bare expression, which express() shows.
func (th *theme) steps(s show) ([]scenarioStep, bool) {
	if s.Steps != nil {
		return s.Steps, true
	}
	r := parseRef(s.Ref)
	if r.kind == refScenario {
		sc, _ := th.lib.scenario(r.name)
		return sc.Steps, true
	}
	if st, ok := r.step(); ok {
		return []scenarioStep{st}, true
	}
	return nil, false
}

// hook fires a moment of the catalogue in its slot, at its priorities (defaulttheme.go).
func (a *App) hook(name string) bool {
	shown, _ := a.fire(name)
	return shown
}

// fire is hook that also reports when the show's last sound ends (0: it plays none), for a caller
// whose own audio waits for it (the announce chime before the announcement).
func (a *App) fire(name string) (shown bool, soundEnd time.Duration) {
	return a.fireAs(name, false)
}

// fireAs is fire, silent: without its sounds (the picture and the ring only).
func (a *App) fireAs(name string, silent bool) (shown bool, soundEnd time.Duration) {
	m := catalogued(name)
	p := m.placement()
	m.arm(a)
	if shown, end := a.shows.showMoment(p, name, silent); shown {
		return true, end
	}
	if m.slot != "" {
		a.shows.unexpress(p.slot) // nothing here: what the shared slot showed ends anyway (a voice stage)
	}
	return false, 0
}

// catalogued is the catalogue's entry of the moment name; a name the catalogue lacks is a plain
// moment of that name (its own slot, the default priorities).
func catalogued(name string) momentInfo {
	m := momentByName[name]
	m.Name = name
	return m
}

// placement is where the catalogue puts the moment: its slot (its own, "moment:<name>", when it
// names none), its priorities and its TTL.
func (m momentInfo) placement() placement {
	// a step's ring: under the voice stages in an ordinary moment (as a scenario's), at the
	// moment's own priority in a status one (booting, a call, the alarm)
	ring := cmp.Or(m.ringPrio, m.prio, display.PrioScenario)
	return placement{slot: cmp.Or(m.slot, "moment:"+m.Name), front: cmp.Or(m.prio, display.PrioExpression),
		ring: ring, kept: ring, ttl: m.ttl}
}

// arm sets the yield of m's slot on a's stage (none when the catalogue gives it none).
func (m momentInfo) arm(a *App) {
	slot := m.placement().slot
	if m.yield != nil {
		a.stage.setYield(slot, func() bool { return m.yield(a) })
	} else {
		a.stage.setYield(slot, nil)
	}
}

// endHook ends a held moment of the catalogue: its layers, its sequence and its sound.
func (a *App) endHook(name string) {
	a.shows.endShow(catalogued(name).placement().slot)
}
