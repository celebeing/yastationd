package app

import (
	"strings"
	"testing"
)

// A step's "say" is words Home Assistant says: a sound surface like any other, so a layer with a
// sound of its own on top wins, and a picture-only layer leaves the words of the layer below.
func TestShowSays(t *testing.T) {
	a := newTestApp(t, withCFW(), withSounds("ding"), withTopics("t1"), withPixels(21, 12))
	said := func() string { return a.states.snapshot()["say"].value }
	forget := func() { a.shows.endShow("x"); a.states = stateMirror{} }
	words := []show{{Steps: []scenarioStep{{Say: "Спокойной ночи."}}}}

	// the owner's pack gives goodnight words: HA's bedtime routine only fires the moment
	if err := a.packs.setMoment(customPack, "goodnight", words); err != nil {
		t.Fatal(err)
	}
	a.cmdScenario([]byte("goodnight"))
	if s := said(); !strings.Contains(s, "Спокойной ночи.") || !strings.Contains(s, `"event_type":"say"`) {
		t.Fatalf("a moment with words: %q", s)
	}
	if !a.alerts.speechSoon() {
		t.Error("the announcement that follows would play the announce chime")
	}
	a.stopScenario()
	a.states = stateMirror{}

	// as a reference, on top of a layer with a sound: the words are the sound surface, the
	// sound below stays out
	p := placeIn("x")
	a.shows.showLayers(p, [][]show{{{Ref: "say:Доброе утро."}}, {{Ref: "sound:ding"}}}, false)
	if s := said(); !strings.Contains(s, "Доброе утро.") {
		t.Fatalf("say: as a reference: %q", s)
	}
	forget()
	// a sound on top: the words below are not said
	a.shows.showLayers(p, [][]show{{{Ref: "sound:ding"}}, words}, false)
	if s := said(); s != "" {
		t.Fatalf("a sound on top, and the words below were said: %q", s)
	}
	forget()
	// a picture on top: the words below come with it
	a.shows.showLayers(p, [][]show{{{Steps: []scenarioStep{{Text: "hi", Ms: 50}}}}, words}, false)
	if s := said(); !strings.Contains(s, "Спокойной ночи.") {
		t.Fatalf("a picture on top: the words below: %q", s)
	}
	forget()
	// "say": "none" on top empties the surface
	a.shows.showLayers(p, [][]show{{{Steps: []scenarioStep{{Text: "hi", Say: surfaceNone, Ms: 50}}}}, words}, false)
	if s := said(); s != "" {
		t.Fatalf("say none: %q", s)
	}
	forget()
	// without its sounds (an alert in the quiet mode): no words either
	a.shows.showLayers(p, [][]show{words}, true)
	if s := said(); s != "" {
		t.Fatalf("silent: %q", s)
	}
}
