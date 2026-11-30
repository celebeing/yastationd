package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/config"
	"github.com/celebeing/yastationd/yastationd/internal/hw"
	"github.com/celebeing/yastationd/yastationd/internal/intercom"
	"github.com/celebeing/yastationd/yastationd/internal/testutil"
	"github.com/celebeing/yastationd/yastationd/internal/wake"
)

// fakeAudio puts an aplay that swallows its input and an arecord that streams silence on PATH.
func fakeAudio(t *testing.T) {
	testutil.FakeBins(t, map[string]string{
		"aplay":   "#!/bin/sh\nexec cat > /dev/null\n",
		"arecord": "#!/bin/sh\nexec cat /dev/zero\n",
	})
}

func testIntercomApp(t *testing.T, id, name string) *App {
	a := newTestApp(t, withRing(12), // a ring to show on (nothing draws it here)
		withState(filepath.Join(t.TempDir(), "state"), defaultState(128, 128, 128, false)),
		withConfig(func(cfg *config.Config) {
			cfg.DeviceID, cfg.DeviceName = id, name
			cfg.Intercom, cfg.IntercomSecret, cfg.MQTTHost = true, "0123456789abcdef-test", "127.0.0.1"
			cfg.WyomingPort = 0
			cfg.AnnounceChime = false
			cfg.IntercomRing = 2 * time.Second
			cfg.IntercomPort = testutil.FreeUDPPort(t)
		}))
	a.mixer = hw.NewMixer("0")
	a.mic = &hw.Mic{Device: "fake", Channels: 1, Rate: 16000, Log: a.log}
	a.sat = &satellite{a: a}
	a.ic = a.newIntercom()
	return a
}

func TestIntercomVoiceScenario(t *testing.T) {
	fakeAudio(t)
	office := testIntercomApp(t, "office", "Кабинет")
	bedroom := testIntercomApp(t, "bedroom", "Спальня")
	// signalling straight across instead of through a broker; peers as their info would announce
	link := func(from, to *App) {
		from.ic.m = intercom.NewManager(intercomOptions(from, func(dst string, b []byte) { go to.ic.m.Handle(b) }))
		from.ic.peers[to.cfg().DeviceID] = intercom.Peer{ID: to.cfg().DeviceID, Name: to.ic.name}
	}
	link(office, bedroom)
	link(bedroom, office)
	t.Cleanup(func() { office.ic.m.Hangup("test"); bedroom.ic.m.Hangup("test") })

	wait := func(a *App, want intercom.State) {
		t.Helper()
		for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			if a.ic.m.Status().State == want {
				return
			}
		}
		t.Fatalf("%s: %v, want %v", a.cfg().DeviceID, a.ic.m.Status(), want)
	}

	cmd := func(a *App, phrase string) { a.onWakeEvent(wake.Event{Kind: "CMD", Phrase: phrase}) }
	alisa := func(a *App) { a.onWakeEvent(wake.Event{Kind: "WAKE", Phrase: "алиса"}) }

	// outgoing by voice: HA's script asks on the shared topic; the speaker that sent HA the
	// request just now takes it, the other one doesn't
	bedroom.cmdIntercomCall([]byte(`{"to":"office"}`))
	time.Sleep(50 * time.Millisecond)
	if bedroom.ic.m.Status().State != intercom.Idle {
		t.Fatal("a speaker nobody talked to took the call request")
	}
	office.sat.lastHeard.Store(time.Now().UnixNano())
	office.cmdIntercomCall([]byte(`{"to":"bedroom"}`))
	wait(office, intercom.Calling)
	wait(bedroom, intercom.Ringing)
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if bedroom.stage.ring.Has("intercom") {
			break
		}
	}
	if !bedroom.stage.ring.Has("intercom") {
		t.Error("no ringing indication")
	}
	cmd(bedroom, "выключи свет") // not a call command
	if bedroom.ic.m.Status().State != intercom.Ringing {
		t.Fatal("«выключи свет» touched the call")
	}
	cmd(bedroom, "продолжи") // answers, with or without «Алиса»
	wait(office, intercom.InCall)
	wait(bedroom, intercom.InCall)
	time.Sleep(200 * time.Millisecond) // a little audio both ways
	bedroom.ic.mu.Lock()
	running := bedroom.ic.stop != nil
	bedroom.ic.mu.Unlock()
	if !running {
		t.Fatal("no call audio on the callee")
	}
	if !office.icActive() || !office.assistantBusy() {
		t.Error("music would not duck during the call")
	}
	cmd(office, "стоп") // in a call only after «Алиса»
	if office.ic.m.Status().State != intercom.InCall {
		t.Fatal("«стоп» without «Алиса» hung up")
	}
	alisa(office)
	cmd(office, "хватит")
	wait(office, intercom.Idle)
	wait(bedroom, intercom.Idle)
	time.Sleep(50 * time.Millisecond)
	bedroom.ic.mu.Lock()
	running = bedroom.ic.stop != nil
	bedroom.ic.mu.Unlock()
	if running || bedroom.stage.ring.Has("intercom") {
		t.Fatal("call audio or ring left after the hang-up")
	}

	// «Алиса, стоп» declines: the command within icRingAnswerAfter takes the «Алиса»
	bedroom.ic.m.Call("office", "Кабинет")
	wait(office, intercom.Ringing)
	alisa(office)
	time.Sleep(100 * time.Millisecond)
	if office.ic.m.Status().State != intercom.Ringing {
		t.Fatal("«Алиса» did something to the ringing call at once")
	}
	cmd(office, "стоп")
	wait(bedroom, intercom.Idle)
	if s := bedroom.ic.m.Status(); s.Ended != "rejected: declined" {
		t.Fatalf("ended %q", s.Ended)
	}
	time.Sleep(icRingAnswerAfter) // the declined «Алиса» must not answer anything later
	if office.ic.m.Status().State != intercom.Idle {
		t.Fatal("a taken «Алиса» acted again")
	}

	// «Алиса» followed by a word the spotter doesn't know («ответь») answers
	bedroom.ic.m.Call("office", "Кабинет")
	wait(office, intercom.Ringing)
	alisa(office)
	time.Sleep(icRingAnswerAfter / 2)
	if office.ic.m.Status().State != intercom.Ringing {
		t.Fatal("«Алиса» answered before its command could come")
	}
	wait(office, intercom.InCall)
	wait(bedroom, intercom.InCall)
	office.ic.m.Hangup("test")
	wait(bedroom, intercom.Idle)

	// both rooms ask HA at once to call each other: a request naming this speaker is the other
	// room's, left alone even though we asked HA too; ours is still taken after it
	office.sat.lastHeard.Store(time.Now().UnixNano())
	bedroom.sat.lastHeard.Store(time.Now().UnixNano())
	office.cmdIntercomCall([]byte(`{"to":"office"}`))  // the bedroom's request, seen by the office
	bedroom.cmdIntercomCall([]byte(`{"to":"office"}`)) // ... and by the bedroom: it calls
	wait(office, intercom.Ringing)
	office.cmdIntercomCall([]byte(`{"to":"Спальня"}`))  // the office's own request: answers
	bedroom.cmdIntercomCall([]byte(`{"to":"Спальня"}`)) // ... seen by the bedroom: not its
	wait(office, intercom.InCall)
	wait(bedroom, intercom.InCall)
	office.ic.m.Hangup("test")
	wait(bedroom, intercom.Idle)

	// the voice key: answer when ringing, hang up otherwise; not ours when idle
	if office.icVoiceKey() {
		t.Error("idle voice key was taken")
	}
	bedroom.ic.m.Call("office", "Кабинет")
	wait(office, intercom.Ringing)
	office.icVoiceKey()
	wait(bedroom, intercom.InCall)
	bedroom.icVoiceKey()
	wait(office, intercom.Idle)

	// the mic-mute switch declines a ringing call and ends a running one
	office.ic.m.Call("bedroom", "Спальня")
	wait(bedroom, intercom.Ringing)
	bedroom.setMute(true)
	wait(office, intercom.Idle)
	if s := office.ic.m.Status(); s.Ended != "rejected: declined" {
		t.Fatalf("mute while ringing: %q", s.Ended)
	}
	bedroom.setMute(false)
	office.ic.m.Call("bedroom", "Спальня")
	wait(bedroom, intercom.Ringing)
	bedroom.icVoiceKey()
	wait(office, intercom.InCall)
	office.setMute(true)
	wait(bedroom, intercom.Idle)
	if s := bedroom.ic.m.Status(); s.Ended != "hung up by the peer" {
		t.Fatalf("mute in a call: %q", s.Ended)
	}
	if office.stage.ring.Has("intercom") {
		t.Error("call indication left after the call")
	}
}

// A call whose playout cannot open ends by itself: the hang-up from inside the state handler must
// not wait for that handler (it did: the call stayed "in call" for ever, and the next state
// change hung).
func TestIntercomPlayoutFailureEndsTheCall(t *testing.T) {
	dir := t.TempDir() // an arecord, and no aplay anywhere on PATH
	if err := os.WriteFile(filepath.Join(dir, "arecord"), []byte("#!/bin/sh\nexec /bin/cat /dev/zero\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	office := testIntercomApp(t, "office", "Кабинет")
	bedroom := testIntercomApp(t, "bedroom", "Спальня")
	link := func(from, to *App) {
		from.ic.m = intercom.NewManager(intercomOptions(from, func(dst string, b []byte) { go to.ic.m.Handle(b) }))
		from.ic.peers[to.cfg().DeviceID] = intercom.Peer{ID: to.cfg().DeviceID, Name: to.ic.name}
	}
	link(office, bedroom)
	link(bedroom, office)
	office.sat.lastHeard.Store(time.Now().UnixNano())
	office.cmdIntercomCall([]byte(`{"to":"bedroom"}`))
	testutil.Eventually(t, "the call rings", func() bool { return bedroom.ic.m.Status().State == intercom.Ringing })
	done := make(chan struct{})
	go func() {
		bedroom.onWakeEvent(wake.Event{Kind: "CMD", Phrase: "продолжи"}) // answers
		close(done)
	}()
	testutil.Eventually(t, "both sides idle again", func() bool {
		return office.ic.m.Status().State == intercom.Idle && bedroom.ic.m.Status().State == intercom.Idle
	})
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("answering never returned")
	}
	// the state handler is free: a new call gets through
	office.sat.lastHeard.Store(time.Now().UnixNano())
	office.cmdIntercomCall([]byte(`{"to":"bedroom"}`))
	testutil.Eventually(t, "the next call rings", func() bool { return bedroom.ic.m.Status().State == intercom.Ringing })
	office.ic.m.Hangup("test")
	bedroom.ic.m.Hangup("test")
}
