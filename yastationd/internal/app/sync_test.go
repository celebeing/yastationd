package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/mqtt"
)

// fakeBroker: retained topics and in-order delivery to every attached speaker, as a broker does.
// Publishing during a delivery queues the message, so the order is the broker's.
type fakeBroker struct {
	mu       sync.Mutex
	retained map[string]string
	queue    [][2]string
	apps     []*App
}

type fakeClient struct {
	b *fakeBroker
}

func (c fakeClient) Publish(topic, payload string) {
	c.b.mu.Lock()
	c.b.queue = append(c.b.queue, [2]string{topic, payload})
	c.b.mu.Unlock()
}

func newBroker() *fakeBroker { return &fakeBroker{retained: map[string]string{}} }

// attach connects a speaker: it gets the retained items first, as on a real connect.
func (b *fakeBroker) attach(a *App) {
	a.shared.bus = fakeClient{b}
	b.mu.Lock()
	b.apps = append(b.apps, a)
	ret := make(map[string]string, len(b.retained))
	for k, v := range b.retained {
		ret[k] = v
	}
	b.mu.Unlock()
	for topic, payload := range ret {
		deliver(a, topic, payload)
	}
	b.flush()
}

func deliver(a *App, topic, payload string) {
	for _, kind := range syncKinds {
		if item := a.topics.SharedItem(kind, topic); item != "" {
			a.shared.onMessage(kind, item, []byte(payload))
		}
	}
}

// flush delivers every queued message, including the ones the deliveries publish.
func (b *fakeBroker) flush() {
	for {
		b.mu.Lock()
		if len(b.queue) == 0 {
			b.mu.Unlock()
			return
		}
		m := b.queue[0]
		b.queue = b.queue[1:]
		if m[1] == "" {
			delete(b.retained, m[0])
		} else {
			b.retained[m[0]] = m[1]
		}
		apps := append([]*App(nil), b.apps...)
		b.mu.Unlock()
		for _, a := range apps {
			deliver(a, m[0], m[1])
		}
	}
}

// speaker: a web test app with its own id and config file.
func speaker(t *testing.T, id string) *App {
	a, _ := newWebApp(t)
	text := "device_id = " + id + "\n"
	os.WriteFile(a.cfg().File, []byte(text), 0o600)
	a.adoptConfig([]byte(text))
	a.prof.Platform.CFWRoot = filepath.Dir(a.cfg().File)
	return a
}

func setKey(t *testing.T, a *App, key, val string) (restart bool) {
	t.Helper()
	old, _ := os.ReadFile(a.cfg().File)
	restart, _, err := a.settings.applyText(configEdit(old, key, val), "test")
	if err != nil {
		t.Fatal(err)
	}
	return restart
}

func configEdit(old []byte, key, val string) []byte {
	return []byte(strings.TrimRight(string(old), "\n") + "\n" + key + " = " + val + "\n")
}

func TestSyncTakesSharedSetting(t *testing.T) {
	a, _ := newWebApp(t)
	a.shared.onMessage("setting", "volume_step", []byte(`{"v":["3"],"at":1,"by":"other"}`))
	if a.cfg().VolumeStep != 3 {
		t.Fatalf("not taken: %d", a.cfg().VolumeStep)
	}
	if b, _ := os.ReadFile(a.cfg().File); !strings.Contains(string(b), "volume_step = 3") {
		t.Fatalf("not written: %q", b)
	}
	if _, ok := a.shared.get("setting", "volume_step"); !ok {
		t.Fatal("not recorded as shared")
	}
	// The same value again changes nothing (no rewrite, so no loop between speakers).
	os.WriteFile(a.cfg().File+".bak", nil, 0o600)
	a.shared.onMessage("setting", "volume_step", []byte(`{"v":["3"],"at":2,"by":"other"}`))
	if b, _ := os.ReadFile(a.cfg().File + ".bak"); len(b) != 0 {
		t.Fatal("rewritten for an equal value")
	}
	// Unshared: the value stays.
	a.shared.onMessage("setting", "volume_step", nil)
	if _, ok := a.shared.get("setting", "volume_step"); ok || a.cfg().VolumeStep != 3 {
		t.Fatal("unshare")
	}
	// Not shareable (a speaker's own), out of range, or garbage: ignored.
	a.shared.onMessage("setting", "device_id", []byte(`{"v":["x"]}`))
	a.shared.onMessage("setting", "volume_max", []byte(`{"v":["300"]}`))
	a.shared.onMessage("setting", "volume_max", []byte(`{"v":`))
	a.shared.onMessage("setting", "no_such_key", []byte(`{"v":["1"]}`))
	if a.cfg().DeviceID != "t1" || a.cfg().VolumeMax != 100 {
		t.Fatalf("took what it must not: %q %d", a.cfg().DeviceID, a.cfg().VolumeMax)
	}
}

func TestSyncTwoSpeakersConverge(t *testing.T) {
	b := newBroker()
	s1, s2 := speaker(t, "s1"), speaker(t, "s2")
	b.attach(s1)
	b.attach(s2)
	setKey(t, s1, "volume_step", "2")
	b.flush()
	if s2.cfg().VolumeStep != 1 {
		t.Fatal("an unshared key went across")
	}
	// Sharing gives every speaker s1's value.
	if !s1.shared.publish("setting", "volume_step", true) {
		t.Fatal("share")
	}
	b.flush()
	if s2.cfg().VolumeStep != 2 {
		t.Fatalf("s2 did not take it: %d", s2.cfg().VolumeStep)
	}
	// A change on either side goes to the other.
	setKey(t, s2, "volume_step", "4")
	b.flush()
	if s1.cfg().VolumeStep != 4 {
		t.Fatalf("s1 did not take s2's change: %d", s1.cfg().VolumeStep)
	}
	// Both change at once: both end on the change the broker got last.
	setKey(t, s1, "volume_step", "1")
	setKey(t, s2, "volume_step", "3")
	b.flush()
	if s1.cfg().VolumeStep != 3 || s2.cfg().VolumeStep != 3 {
		t.Fatalf("no convergence: %d %d", s1.cfg().VolumeStep, s2.cfg().VolumeStep)
	}
	// A speaker that connects later takes the shared value.
	s3 := speaker(t, "s3")
	b.attach(s3)
	if s3.cfg().VolumeStep != 3 {
		t.Fatalf("late speaker: %d", s3.cfg().VolumeStep)
	}
	// Stop sharing: every speaker keeps its value, later changes stay local.
	s2.shared.publish("setting", "volume_step", false)
	b.flush()
	if _, ok := s1.shared.get("setting", "volume_step"); ok {
		t.Fatal("s1 still sees it shared")
	}
	setKey(t, s1, "volume_step", "2")
	b.flush()
	if s2.cfg().VolumeStep != 3 || s3.cfg().VolumeStep != 3 {
		t.Fatal("a change went out after sharing stopped")
	}
	// The speakers' own keys never go out, shared or not.
	if s1.shared.publish("setting", "device_name", true) {
		t.Fatal("device_name shared")
	}
}

func TestSyncSettingNeedingRestart(t *testing.T) {
	b := newBroker()
	s1, s2 := speaker(t, "s1"), speaker(t, "s2")
	var quits atomic.Int32
	s2.quit = func() { quits.Add(1) }
	b.attach(s1)
	b.attach(s2)
	s1.shared.publish("setting", "wake_enabled", true)
	b.flush()
	if quits.Load() != 0 {
		t.Fatal("restarted for an equal value")
	}
	// s1 changes it (its own restart: the value goes out first, from the config being applied).
	s1.quit = func() {}
	if !setKey(t, s1, "wake_enabled", "false") {
		t.Fatal("wake_enabled needs a restart")
	}
	b.flush()
	if b2, _ := os.ReadFile(s2.cfg().File); !strings.Contains(string(b2), "wake_enabled = false") {
		t.Fatalf("s2's file: %q", b2)
	}
	if _, err := os.Stat(s2.trialMarker()); err != nil {
		t.Fatal("s2 restarts on trial")
	}
}

// A new speaker joins a household that shares several restart keys: it takes them all, and a
// rollback of the trial would bring back its config from before the first of them.
func TestSyncNewSpeakerTakesAll(t *testing.T) {
	b := newBroker()
	s1 := speaker(t, "s1")
	b.attach(s1)
	s1.quit = func() {}
	setKey(t, s1, "volume_step", "3")
	setKey(t, s1, "wake_enabled", "false")
	setKey(t, s1, "room_sound", "false")
	text, _ := os.ReadFile(s1.cfg().File) // as after s1's restart
	s1.adoptConfig(text)
	for _, k := range []string{"volume_step", "wake_enabled", "room_sound"} {
		s1.shared.publish("setting", k, true)
	}
	b.flush()

	s2 := speaker(t, "s2")
	before, _ := os.ReadFile(s2.cfg().File)
	var quits atomic.Int32
	s2.quit = func() { quits.Add(1) }
	b.attach(s2)
	got, _ := os.ReadFile(s2.cfg().File)
	for _, line := range []string{"volume_step = 3", "wake_enabled = false", "room_sound = false"} {
		if !strings.Contains(string(got), line) {
			t.Fatalf("new speaker lacks %q: %q", line, got)
		}
	}
	// (runtime keys taken before the first restart key were applied live and may be in it)
	if bak, _ := os.ReadFile(s2.cfg().File + ".bak"); !strings.HasPrefix(string(bak), string(before)) ||
		strings.Contains(string(bak), "wake_enabled") || strings.Contains(string(bak), "room_sound") {
		t.Fatalf(".bak is not the config from before the restart keys: %q", bak)
	}
	// After its restart the same retained values change nothing.
	text, _ = os.ReadFile(s2.cfg().File)
	s2.adoptConfig(text)
	s2.settings.restartPending.Store(false)
	os.Remove(s2.trialMarker())
	os.Remove(s2.cfg().File + ".bak")
	b.attach(s2)
	if _, err := os.Stat(s2.cfg().File + ".bak"); err == nil {
		t.Fatal("rewritten after the restart")
	}
}

func TestSyncOptions(t *testing.T) {
	b := newBroker()
	s1, s2 := speaker(t, "s1"), speaker(t, "s2")
	b.attach(s1)
	b.attach(s2)
	if !s1.shared.publish("option", "clock_brightness", true) || !s1.shared.publish("option", "auto_brightness", true) {
		t.Fatal("share")
	}
	b.flush()
	// Two shared options go across together.
	s2.commands()["clock_brightness"]([]byte("40"))
	b.flush()
	if st := s1.store.get(); st.ClockBright != 40 || st.ClockAuto {
		t.Fatalf("s1: bright %d auto %v", st.ClockBright, st.ClockAuto)
	}
	s1.commands()["auto_brightness"]([]byte("ON"))
	b.flush()
	if !s2.store.get().ClockAuto {
		t.Fatal("auto brightness did not go across")
	}
	// Unshared options stay local.
	s1.commands()["text_duration"]([]byte("33"))
	b.flush()
	if s2.store.get().TextSecs == 33 {
		t.Fatal("an unshared option went across")
	}
}

func momentSpeaker(t *testing.T, id string) *App {
	a := newExpressApp(t)
	a.topics = mqtt.NewTopics("yastation", "homeassistant", id)
	c := a.cfg()
	c.DeviceID = id
	a.prof.Platform.CFWRoot = t.TempDir()
	return a
}

// Moments are not shared (v0.22: they travel in packs): none can be offered, and a retained
// shared moment from an older speaker is ignored.
func TestMomentsNotShared(t *testing.T) {
	b := newBroker()
	s1, s2 := momentSpeaker(t, "s1"), momentSpeaker(t, "s2")
	b.attach(s1)
	b.attach(s2)
	const oldKind = "moment/seg7" // the kind an older speaker shared its moments under
	if s1.shared.publish(oldKind, "listening", true) {
		t.Fatal("a moment was offered for sharing")
	}
	s2.shared.onMessage(oldKind, "listening", []byte(`{"v": ["wink"], "at": 1, "by": "old"}`))
	b.flush()
	if c := s2.shows.theme.candidates("listening"); len(c) != 1 || c[0].Ref != "listening" {
		t.Fatalf("a retained shared moment was taken: %v", c)
	}
}

func TestWebSync(t *testing.T) {
	a, srv := newWebApp(t)
	_, out := call(t, "POST", srv.URL+"/api/login", "", `{"user":"admin","password":"yastation"}`)
	tok := out["token"].(string)
	if code, out := call(t, "GET", srv.URL+"/api/sync", tok, ""); code != 200 || out["connected"] != false {
		t.Fatalf("get without a broker: %d %v", code, out)
	}
	if code, _ := call(t, "POST", srv.URL+"/api/sync", tok, `{"kind":"setting","item":"volume_step","on":true}`); code != 503 {
		t.Fatalf("share without a broker: %d", code)
	}
	b := newBroker()
	b.attach(a)
	if code, _ := call(t, "POST", srv.URL+"/api/sync", tok, `{"kind":"setting","item":"device_id","on":true}`); code != 422 {
		t.Fatalf("a speaker's own key: %d", code)
	}
	code, out := call(t, "POST", srv.URL+"/api/sync", tok, `{"kind":"setting","item":"volume_step","on":true}`)
	if code != 200 || out["settings"].(map[string]any)["volume_step"] == nil {
		t.Fatalf("share: %d %v", code, out)
	}
	b.flush()
	var m sharedMsg
	json.Unmarshal([]byte(b.retained["yastation/shared/setting/volume_step"]), &m)
	if string(m.V) != `null` || m.By != "t1" { // at the default: shared as the default
		t.Fatalf("retained: %+v", m)
	}
	code, _ = call(t, "POST", srv.URL+"/api/sync", tok, `{"kind":"setting","item":"volume_step","on":false}`)
	b.flush()
	if _, ok := b.retained["yastation/shared/setting/volume_step"]; code != 200 || ok {
		t.Fatal("unshare clears the retained topic")
	}
}

// A shared restart key whose trial fails here is not taken again on the next connect (that
// would restart the speaker in a loop), until the item changes.
func TestSyncFailedTrialNotRetaken(t *testing.T) {
	b := newBroker()
	s1, s2 := speaker(t, "s1"), speaker(t, "s2")
	s1.quit, s2.quit = func() {}, func() {}
	b.attach(s1)
	b.attach(s2)
	s1.shared.publish("setting", "wake_enabled", true)
	b.flush()
	setKey(t, s1, "wake_enabled", "false")
	b.flush()
	if _, err := os.Stat(s2.trialMarker()); err != nil {
		t.Fatal("s2 should be on trial")
	}
	// s2's trial fails: the old config comes back, the daemon restarts.
	s2.settings.trialFailed("test")
	text, _ := os.ReadFile(s2.cfg().File)
	s2.adoptConfig(text)
	s2.settings.restartPending.Store(false)
	s2.shared.loadRejected()
	os.Remove(s2.cfg().File + ".bak")
	b.attach(s2) // reconnects: the same retained value
	if _, err := os.Stat(s2.trialMarker()); err == nil {
		t.Fatal("took the rejected value again")
	}
	if v := s2.shared.view(); len(v.Rejected) != 1 || v.Rejected[0] != "setting/wake_enabled" {
		t.Fatalf("rejected: %v", v.Rejected)
	}
	// A new change of the item is tried again.
	setKey(t, s1, "wake_enabled", "true")
	text, _ = os.ReadFile(s1.cfg().File)
	s1.adoptConfig(text)
	setKey(t, s1, "wake_enabled", "false")
	b.flush()
	if _, err := os.Stat(s2.trialMarker()); err != nil {
		t.Fatal("a later change was not tried")
	}
	// Its trial passes: nothing stays pending.
	s2.shared.accepted()
	if _, err := os.Stat(s2.cfwFile(syncPendingFile)); err == nil {
		t.Fatal("pending kept after acceptance")
	}
}

// A setting left at the default is shared as null: every speaker keeps (or goes back to) its own
// build's default, so a newer default reaches them all; a value shared before the default changed
// that equals this build's default counts as the default too.
func TestSyncDefaultsStayDefaults(t *testing.T) {
	b := newBroker()
	s1, s2 := speaker(t, "s1"), speaker(t, "s2")
	b.attach(s1)
	b.attach(s2)
	setKey(t, s2, "volume_step", "4")
	s1.shared.publish("setting", "volume_step", true) // s1 is at the default
	b.flush()
	if got := b.retained["yastation/shared/setting/volume_step"]; !strings.Contains(got, `"v":null`) {
		t.Fatalf("retained %q", got)
	}
	f, _ := os.ReadFile(s2.cfg().File)
	if s2.cfg().VolumeStep != 1 || s2.cfg().Has("volume_step") || strings.Contains(string(f), "volume_step") {
		t.Fatalf("s2 kept its override: %d %q", s2.cfg().VolumeStep, f)
	}

	// An override goes out as a value; Reset (the key leaves the file) as null again.
	setKey(t, s1, "volume_step", "3")
	b.flush()
	if s2.cfg().VolumeStep != 3 {
		t.Fatalf("override not taken: %d", s2.cfg().VolumeStep)
	}
	old, _ := os.ReadFile(s1.cfg().File)
	if _, _, err := s1.settings.applyText([]byte(strings.ReplaceAll(string(old), "volume_step = 3\n", "")), "test"); err != nil {
		t.Fatal(err)
	}
	b.flush()
	if s2.cfg().Has("volume_step") || s2.cfg().VolumeStep != 1 {
		t.Fatalf("reset not taken: %d", s2.cfg().VolumeStep)
	}

	// Set explicitly to the default value: still the default, nothing pinned.
	setKey(t, s1, "volume_step", "1")
	b.flush()
	if s2.cfg().Has("volume_step") {
		t.Fatal("an explicit default pinned the key")
	}

	// An old retained value equal to this build's default (shared before it changed): not written.
	s3 := speaker(t, "s3")
	s3.shared.onMessage("setting", "volume_step", []byte(`{"v":["1"],"at":1,"by":"old"}`))
	if s3.cfg().Has("volume_step") {
		t.Fatal("an old default-valued share was written into the file")
	}
	s3.shared.onMessage("setting", "volume_step", []byte(`{"v":["2"],"at":2,"by":"old"}`))
	if s3.cfg().VolumeStep != 2 {
		t.Fatalf("a real override not taken: %d", s3.cfg().VolumeStep)
	}
}

// Two shared keys arriving at once: neither edit undoes the other, and nothing goes back out. Before
// the fix the second edit put the first key back, which read as a local change and was published;
// on a real broker every speaker then answered every other, without end.
func TestSyncConcurrentTakesDoNotEcho(t *testing.T) {
	a := speaker(t, "a")
	b := newBroker()
	b.attach(a)
	msg := func(v string) []byte { return []byte(`{"v":["` + v + `"],"at":1,"by":"b"}`) }
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		speed, wake := "2.25", "ignore"
		if i%2 == 1 {
			speed, wake = "1.5", "interrupt"
		}
		if i == 49 {
			speed, wake = "2.25", "ignore"
		}
		wg.Add(2)
		go func() { defer wg.Done(); a.shared.onMessage("setting", "marquee_speed", msg(speed)) }()
		go func() { defer wg.Done(); a.shared.onMessage("setting", "wake_while_waiting", msg(wake)) }()
		wg.Wait()
	}
	b.mu.Lock()
	sent := len(b.queue)
	b.mu.Unlock()
	if sent != 0 {
		t.Errorf("a speaker taking values sent %d messages back", sent)
	}
	data, err := os.ReadFile(a.cfg().File)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"marquee_speed = 2.25", "wake_while_waiting = ignore"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("config lost %q:\n%s", want, data)
		}
	}
}

func fuseSpeaker(t *testing.T) (*App, *fakeBroker, *time.Time, *[]time.Duration) {
	t.Helper()
	a := speaker(t, "a")
	b := newBroker()
	b.attach(a)
	now := time.Unix(1000, 0)
	pauses := &[]time.Duration{}
	a.shared.now = func() time.Time { return now }
	a.shared.afterPause = func(d time.Duration) { *pauses = append(*pauses, d) }
	return a, b, &now, pauses
}

func sharedSpeed(v, by string) []byte {
	return []byte(`{"v":["` + v + `"],"at":1,"by":"` + by + `"}`)
}

func TestSyncFuseAuthorsTakingTurns(t *testing.T) {
	a, _, now, pauses := fuseSpeaker(t)
	for i := 0; i < 12; i++ {
		*now = now.Add(100 * time.Millisecond)
		a.shared.onMessage("setting", "marquee_speed", sharedSpeed(fmt.Sprintf("1.%d", i+1), []string{"b", "c"}[i%2]))
	}
	if len(*pauses) != 1 || (*pauses)[0] != fusePause {
		t.Fatalf("pauses %v", *pauses)
	}
	if v := a.cfg().MarqueeSpeed; v == 1.12 {
		t.Fatalf("speed %v: the change that blew the fuse was taken", v)
	}
	// Paused: a new value is kept, not taken, and comes in at the end.
	a.shared.onMessage("setting", "marquee_speed", sharedSpeed("3", "b"))
	if a.cfg().MarqueeSpeed == 3 {
		t.Fatal("taken during the pause")
	}
	if a.shared.view().PausedUntil == 0 {
		t.Error("the sync view shows no pause")
	}
	*now = now.Add(fusePause + time.Second)
	a.shared.resume()
	if a.cfg().MarqueeSpeed != 3 {
		t.Fatalf("speed %v after the pause", a.cfg().MarqueeSpeed)
	}
}

func TestSyncFuseSliderIsNoStorm(t *testing.T) {
	a, _, now, pauses := fuseSpeaker(t)
	for i := 0; i < 100; i++ { // a drag: one author, ten changes a second
		*now = now.Add(100 * time.Millisecond)
		a.shared.onMessage("setting", "marquee_speed", sharedSpeed(fmt.Sprintf("%.2f", 1+float64(i)/100), "b"))
	}
	if len(*pauses) != 0 {
		t.Fatalf("a slider blew the fuse: %v", *pauses)
	}
}

func TestSyncFuseCeilingAndBackoff(t *testing.T) {
	f := &syncFuse{}
	now := time.Unix(1000, 0)
	blow := func() time.Duration {
		for i := 0; i < 2*fuseChanges; i++ {
			now = now.Add(10 * time.Millisecond)
			if d := f.note("setting/x", "a", now); d != 0 {
				return d
			}
		}
		return 0
	}
	want := []time.Duration{fusePause, 2 * fusePause, 4 * fusePause, fusePauseMax, fusePauseMax}
	for i, w := range want {
		if d := blow(); d != w {
			t.Fatalf("trip %d: %v, want %v", i, d, w)
		}
		now = f.until.Add(time.Minute)
	}
	now = now.Add(fuseForgetsIn + time.Minute)
	if d := blow(); d != fusePause {
		t.Fatalf("after quiet hours: %v", d)
	}
}
