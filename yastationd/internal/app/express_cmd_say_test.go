package app

import (
	"strings"
	"testing"
)

// scenario/set with "say": the text is the reply when the show has no sound of its own here (the
// speaker asks HA to say it), and is left out when the show speaks for itself.
func TestScenarioSaysWhenSilent(t *testing.T) {
	a := newTestApp(t, withCFW(), withSounds("ding"), withTopics("t1"), withPixels(21, 12))
	said := func() string { return a.states.snapshot()["say"].value }

	// the built-in goodnight: pictures only
	a.cmdScenario([]byte(`{"name":"goodnight","say":"Спокойной ночи."}`))
	if s := said(); !strings.Contains(s, "Спокойной ночи.") || !strings.Contains(s, `"event_type":"say"`) {
		t.Fatalf("a silent moment with a text to say: %q", s)
	}
	if !a.alerts.speechSoon() {
		t.Error("the announcement that follows would play the announce chime")
	}
	a.stopScenario()

	// steps with a sound this speaker has: the sound is the reply
	a.states = stateMirror{}
	a.cmdScenario([]byte(`{"steps":[{"sound":"ding"}],"say":"Спокойной ночи."}`))
	if s := said(); s != "" {
		t.Fatalf("a show with a sound was also said: %q", s)
	}
	// a sound it has not: said after all
	a.cmdScenario([]byte(`{"steps":[{"sound":"no_such_sound"}],"say":"Доброе утро."}`))
	if s := said(); !strings.Contains(s, "Доброе утро.") {
		t.Fatalf("a show whose sound is missing here: %q", s)
	}
	// no text: nothing said, as before
	a.states = stateMirror{}
	a.cmdScenario([]byte(`goodnight`))
	a.cmdScenario([]byte(`{"name":"goodmorning"}`))
	if s := said(); s != "" {
		t.Fatalf("no text, and yet: %q", s)
	}
	// the notifications' mode does not gate it: it answers a voice command
	a.store.update(func(s *persistState) { s.NotifyMode = alertsOff })
	a.cmdScenario([]byte(`{"name":"goodmorning","say":"Доброе утро."}`))
	if s := said(); !strings.Contains(s, "Доброе утро.") {
		t.Fatalf("with notifications off: %q", s)
	}
}
