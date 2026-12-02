package app

import (
	"strings"
	"testing"
)

// moment/set: HA fires a moment by name and the theme decides, or sends one as data.
func TestMomentCommand(t *testing.T) {
	a := newTestApp(t, withCFW(), withSounds("ding"), withTopics("t1"), withPixels(21, 12))
	said := func() string { return a.states.snapshot()["say"].value }
	set := func(p string) { a.commands()["moment"]([]byte(p)) }
	forget := func(slot string) { a.shows.endShow(slot); a.states = stateMirror{} }

	// the owner's pack gives a moment words: fired by its bare name
	if err := a.packs.setMoment(customPack, "goodmorning", []show{{Steps: []scenarioStep{{Say: "Доброе утро."}}}}); err != nil {
		t.Fatal(err)
	}
	set("goodmorning")
	if s := said(); !strings.Contains(s, "Доброе утро.") {
		t.Fatalf("a pack's moment by name: %q", s)
	}
	forget(slotScenario)
	// silent: the words are a sound surface, so none
	set(`{"name": "goodmorning", "silent": true}`)
	if s := said(); s != "" {
		t.Fatalf("silent: %q", s)
	}
	forget(slotScenario)

	// a moment as data, by itself
	set(`{"shows": ["no-such-thing", {"steps": [{"say": "Привет."}]}]}`)
	if s := said(); !strings.Contains(s, "Привет.") {
		t.Fatalf("a moment as data: %q", s)
	}
	forget("moment:" + momentHA)

	// as data on top of a named moment: a picture on top keeps the words below
	set(`{"name": "goodmorning", "shows": [{"steps": [{"text": "hi", "ms": 50}]}]}`)
	if s := said(); !strings.Contains(s, "Доброе утро.") {
		t.Fatalf("data on top of a moment's layers: %q", s)
	}
	forget(slotScenario)

	// a held moment and its stop
	set(`{"shows": [{"steps": [{"text": "hi", "hold": true}]}]}`)
	if !a.shows.seqs.running("moment:" + momentHA) {
		t.Fatal("the held moment is not running")
	}
	set(`{"stop": true}`)
	if a.shows.seqs.running("moment:" + momentHA) {
		t.Fatal("stop did not end the held moment")
	}

	for _, bad := range []string{"", "{}", `{"shows": [{"steps": []}]}`, "{nope", "no-such-moment"} {
		if _, err := parseMomentCmd([]byte(bad)); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
