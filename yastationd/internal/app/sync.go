package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/config"
	"github.com/celebeing/yastationd/yastationd/internal/fsutil"
	"github.com/celebeing/yastationd/yastationd/internal/mqtt"
)

// Sync between speakers (docs/settings.md, "Sync"): an item the owner marks shared lives in a
// retained topic, <prefix>/shared/<kind>/<item>, and every speaker takes its value. Kinds:
// "setting" (a config key with Sync in the registry) and "option" (an HA config entity: clock
// brightness, durations…); moments travel in packs, not here. The broker's order decides between two speakers changing one item at once:
// each takes every message in that order, so all end on the last one. A speaker that was off
// gets the values when it connects. Sharing needs no leader.

// sharedMsg is a shared item's retained payload.
type sharedMsg struct {
	V  json.RawMessage `json:"v"`  // the value: a setting's lines, an option's state (null: a setting at its default)
	At int64           `json:"at"` // unix ms of the change
	By string          `json:"by"` // the speaker it came from
}

// syncHost is what the sync needs of the speaker: to apply what another speaker shared.
type syncHost interface {
	commands() map[string]func([]byte)
	trialMarker() string
}

type shared struct {
	host      syncHost
	applyKeys func(changes map[string][]string, note, why string) (restart bool, changed []string, err error) // settingsFile.applyKeys
	cfg       func() *config.Config
	log       *slog.Logger
	topics    func() mqtt.Topics
	states    *stateMirror             // the options' values as published
	file      func(name string) string // a file under the CFW's root
	broker    func() publisher         // the broker while connected, else nil
	subTopic  func(filter string, fn func(topic string, payload []byte))

	mu       sync.Mutex
	items    map[string]sharedMsg // kind + "/" + item
	rejected map[string]int64     // kind + "/" + item → the At of a shared value whose trial failed here
	lastAt   atomic.Int64         // the last At this speaker gave (stamp)
	bus      publisher            // tests: in place of the MQTT client
	fuse     syncFuse
	// tests: in place of the clock and the timer of a pause
	now        func() time.Time
	afterPause func(time.Duration)
}

func (s *shared) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

type publisher interface {
	Publish(topic, payload string) // retained
}

// busNow is where shared items go: the broker while connected (nil without one).
func (sh *shared) busNow() publisher {
	if sh.bus != nil {
		return sh.bus
	}
	return sh.broker()
}

// stamp: the At of a change, unix ms, never repeating on this speaker (a rejected value is
// known by its At, so two changes in one millisecond must differ).
func (sh *shared) stamp() int64 {
	for {
		last, now := sh.lastAt.Load(), time.Now().UnixMilli()
		if now <= last {
			now = last + 1
		}
		if sh.lastAt.CompareAndSwap(last, now) {
			return now
		}
	}
}

func (sh *shared) get(kind, item string) (sharedMsg, bool) {
	sh.mu.Lock()
	defer sh.mu.Unlock()
	m, ok := sh.items[kind+"/"+item]
	return m, ok
}

func (sh *shared) set(kind, item string, m *sharedMsg) {
	sh.mu.Lock()
	defer sh.mu.Unlock()
	if sh.items == nil {
		sh.items = map[string]sharedMsg{}
	}
	if m == nil {
		delete(sh.items, kind+"/"+item)
	} else {
		sh.items[kind+"/"+item] = *m
	}
}

// local is this speaker's own value of an item, as it would be shared.
func (sh *shared) local(kind, item string) (json.RawMessage, bool) {
	switch {
	case kind == "setting":
		k := config.Lookup(item)
		if k == nil || !k.Sync {
			return nil, false
		}
		return settingShared(k, sh.cfg()), true
	case kind == "option":
		v, ok := sh.states.snapshot()[item]
		if !ok {
			return nil, false
		}
		b, _ := json.Marshal(v.value)
		return b, true
	}
	return nil, false // no other kind (moments were one until v0.22; they travel in packs)
}

// settingShared is a key's value as shared: null while c leaves it at the default (the file does
// not set it, or sets the default), so every speaker keeps its own build's default and a newer
// default reaches them all; its lines otherwise.
func settingShared(k *config.Key, c *config.Config) json.RawMessage {
	v := k.Get(c)
	d := config.Default()
	if !c.Has(k.Name) || slices.Equal(v, k.Get(&d)) {
		return json.RawMessage("null")
	}
	b, _ := json.Marshal(v)
	return b
}

// normShared: a shared setting equal to this build's default counts as the default (null), so a
// value shared before the default changed doesn't pin it here.
func normShared(kind, item string, v json.RawMessage) json.RawMessage {
	k := config.Lookup(item)
	var vals []string
	if kind != "setting" || k == nil || json.Unmarshal(v, &vals) != nil || vals == nil {
		return v
	}
	if d := config.Default(); slices.Equal(vals, k.Get(&d)) {
		return json.RawMessage("null")
	}
	return v
}

func sameJSON(a, b json.RawMessage) bool {
	var x, y bytes.Buffer
	if json.Compact(&x, a) != nil || json.Compact(&y, b) != nil {
		return false
	}
	return bytes.Equal(x.Bytes(), y.Bytes())
}

// publish shares this speaker's value of an item (on = false: stops sharing it).
func (sh *shared) publish(kind, item string, on bool) bool {
	bus := sh.busNow()
	if bus == nil {
		return false
	}
	if !on {
		sh.set(kind, item, nil)
		bus.Publish(sh.topics().Shared(kind, item), "")
		return true
	}
	v, ok := sh.local(kind, item)
	if !ok {
		return false
	}
	sh.send(bus, kind, item, v)
	return true
}

// send stamps v as this speaker's change of an item, keeps it, and publishes it.
func (sh *shared) send(bus publisher, kind, item string, v json.RawMessage) {
	if sh.fuse.paused(sh.clock()) || sh.fuseNote(kind+"/"+item, sh.cfg().DeviceID) {
		return // stays local; the shared value comes back when the pause ends
	}
	m := sharedMsg{V: v, At: sh.stamp(), By: sh.cfg().DeviceID}
	b, _ := json.Marshal(m)
	sh.set(kind, item, &m)
	bus.Publish(sh.topics().Shared(kind, item), string(b))
}

// changed: after a local change of an item, a shared one goes out to the others (nothing
// when it already holds the shared value, e.g. it was just taken from there).
func (sh *shared) changed(kind, item string) {
	m, ok := sh.get(kind, item)
	if !ok {
		return
	}
	if v, ok := sh.local(kind, item); ok && !sameJSON(v, normShared(kind, item, m.V)) {
		sh.publish(kind, item, true)
	}
}

// syncKinds: the kinds of shared items.
var syncKinds = []string{"setting", "option"}

func (sh *shared) subscribe() {
	for _, kind := range syncKinds {
		sh.subTopic(sh.topics().SharedAll(kind), func(topic string, payload []byte) {
			if item := sh.topics().SharedItem(kind, topic); item != "" {
				sh.onMessage(kind, item, payload)
			}
		})
	}
}

// onMessage takes a shared item's value (an empty payload: no longer shared; the value stays).
func (sh *shared) onMessage(kind, item string, payload []byte) {
	if len(payload) == 0 {
		sh.set(kind, item, nil)
		return
	}
	var m sharedMsg
	if json.Unmarshal(payload, &m) != nil || len(m.V) == 0 {
		return
	}
	sh.set(kind, item, &m)
	sh.take(kind, item, m)
}

// take applies a shared value this speaker doesn't hold, unless the fuse says otherwise.
func (sh *shared) take(kind, item string, m sharedMsg) {
	if v, ok := sh.local(kind, item); !ok || sameJSON(v, normShared(kind, item, m.V)) {
		return
	}
	if sh.rejectedList(kind+"/"+item) == m.At {
		return // this value failed its trial here; a later change is tried again
	}
	if sh.fuse.paused(sh.clock()) || sh.fuseNote(kind+"/"+item, m.By) {
		return // kept in the items: resume takes the latest
	}
	if err := sh.apply(kind, item, m.V); err != nil {
		sh.log.Warn("sync: not taken", "kind", kind, "item", item, "from", m.By, "err", err)
		return
	}
	sh.log.Info("sync: taken", "kind", kind, "item", item, "from", m.By)
}

func (sh *shared) apply(kind, item string, v json.RawMessage) error {
	switch {
	case kind == "setting":
		var vals []string // nil (null, or this build's default): the key leaves the file
		if err := json.Unmarshal(normShared(kind, item, v), &vals); err != nil {
			return err
		}
		restart, _, err := sh.applyKeys(map[string][]string{item: vals}, "shared by the other speakers", whySync)
		if err == nil && restart {
			m, _ := sh.get(kind, item)
			sh.notePending(kind+"/"+item, m.At)
		}
		return err
	case kind == "option":
		var s string
		if err := json.Unmarshal(v, &s); err != nil {
			return err
		}
		if fn := sh.host.commands()[item]; fn != nil {
			fn([]byte(s))
		}
		return nil
	}
	return fmt.Errorf("%s is not shared", kind)
}

// shareOptions wraps the shareable options' handlers so a local change goes out when shared.
func (sh *shared) shareOptions(c map[string]func([]byte)) {
	for _, obj := range syncOptions {
		fn := c[obj]
		if fn == nil {
			continue
		}
		c[obj] = func(p []byte) {
			fn(p)
			// every shared option: a handler may change another option too
			for _, o := range syncOptions {
				sh.changed("option", o)
			}
		}
	}
}

// syncView: what this speaker shares, for the settings page.
type syncView struct {
	Connected bool                `json:"connected"`
	Settings  map[string]sharedAt `json:"settings"`
	Options   map[string]sharedAt `json:"options"`
	Moments   map[string]sharedAt `json:"moments"`    // always empty (moments are not shared since v0.22); the web app reads it
	OptionIDs []string            `json:"option_ids"` // the options this speaker can share
	// Rejected: shared settings whose value failed its trial here and is not taken
	// ("setting/<key>"; until the item changes again).
	Rejected []string `json:"rejected"`
	// PausedUntil: unix ms while the sync's fuse holds it (0: not paused).
	PausedUntil int64 `json:"paused_until"`
}

type sharedAt struct {
	At int64  `json:"at"`
	By string `json:"by"`
}

func (sh *shared) view() syncView {
	v := syncView{Connected: sh.busNow() != nil, Settings: map[string]sharedAt{},
		Options: map[string]sharedAt{}, Moments: map[string]sharedAt{}, OptionIDs: []string{}}
	sh.mu.Lock()
	v.Rejected = []string{}
	for key, at := range sh.rejected {
		if m, ok := sh.items[key]; ok && m.At == at {
			v.Rejected = append(v.Rejected, key)
		}
	}
	for key, m := range sh.items {
		at := sharedAt{m.At, m.By}
		switch kind, item := splitShared(key); {
		case kind == "setting":
			v.Settings[item] = at
		case kind == "option":
			v.Options[item] = at
		}
	}
	sh.mu.Unlock()
	if sh.fuse.paused(sh.clock()) {
		sh.fuse.mu.Lock()
		v.PausedUntil = sh.fuse.until.UnixMilli()
		sh.fuse.mu.Unlock()
	}
	cmds := sh.host.commands()
	for _, o := range syncOptions {
		if cmds[o] != nil {
			v.OptionIDs = append(v.OptionIDs, o)
		}
	}
	sort.Strings(v.OptionIDs)
	return v
}

// splitShared splits a shared item's key (kind + "/" + item).
func splitShared(key string) (kind, item string) {
	kind, item, _ = strings.Cut(key, "/")
	return kind, item
}

// apiSync: GET what is shared; POST {"kind": "setting"|"option", "item": …, "on": bool}
// starts sharing this speaker's value of the item, or stops sharing it.
func (a *App) apiSync(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, a.shared.view())
	case http.MethodPost:
		var in struct {
			Kind string `json:"kind"`
			Item string `json:"item"`
			On   bool   `json:"on"`
		}
		if json.NewDecoder(io.LimitReader(r.Body, smallBody)).Decode(&in) != nil || in.Item == "" {
			writeErr(w, http.StatusBadRequest, "want {kind, item, on}")
			return
		}
		kind := in.Kind
		if _, ok := a.shared.local(kind, in.Item); !ok {
			writeErr(w, http.StatusUnprocessableEntity, in.Kind+" "+in.Item+": cannot be shared")
			return
		}
		if !a.shared.publish(kind, in.Item, in.On) {
			writeErr(w, http.StatusServiceUnavailable, "no MQTT broker: sharing goes through it")
			return
		}
		writeJSON(w, http.StatusOK, a.shared.view())
	default:
		writeErr(w, http.StatusMethodNotAllowed, "GET or POST")
	}
}

// shareSettings: changed keys that are shared go out with their values in c (the config being
// applied; on a restart it is not in force yet).
func (sh *shared) shareSettings(c *config.Config, changed []string) {
	bus := sh.busNow()
	if bus == nil {
		return
	}
	for _, name := range changed {
		m, ok := sh.get("setting", name)
		k := config.Lookup(name)
		if !ok || k == nil || !k.Sync {
			continue
		}
		v := settingShared(k, c)
		if sameJSON(v, normShared("setting", name, m.V)) {
			continue
		}
		sh.send(bus, "setting", name, v)
	}
}

// A shared restart key goes through the trial like any other; when the trial fails, the speaker
// must not take the same value again on the next connect (a restart loop). <cfw>/sync.pending
// lists the shared values a running trial came from; the trial's acceptance removes it. Found at
// start with no trial running, the trial was rolled back (by the daemon or the supervisor): its
// values go to <cfw>/sync.rejected and are skipped until the item changes again.
const (
	syncPendingFile  = "sync.pending"
	syncRejectedFile = "sync.rejected"
)

func (a *App) cfwFile(name string) string {
	return a.cfg().Path(a.prof.Platform.CFWRoot + "/" + name)
}

func readSyncMap(path string) map[string]int64 {
	m := map[string]int64{}
	if b, err := os.ReadFile(path); err == nil {
		json.Unmarshal(b, &m)
	}
	return m
}

func writeSyncMap(path string, m map[string]int64) {
	fsutil.WriteJSONAtomic(path, m, 0o644, false)
}

func (sh *shared) notePending(key string, at int64) {
	path := sh.file(syncPendingFile)
	m := readSyncMap(path)
	m[key] = at
	writeSyncMap(path, m)
}

// accepted: the trial passed; its shared values stay.
func (sh *shared) accepted() { os.Remove(sh.file(syncPendingFile)) }

// loadRejected runs at start, before the broker: a pending list without a running trial means
// the trial was rolled back.
func (sh *shared) loadRejected() {
	rejected := readSyncMap(sh.file(syncRejectedFile))
	if _, err := os.Stat(sh.host.trialMarker()); err != nil {
		if pending := readSyncMap(sh.file(syncPendingFile)); len(pending) > 0 {
			for k, at := range pending {
				rejected[k] = at
				sh.log.Warn("sync: a shared value failed its trial here, not taken again until it changes", "item", k)
			}
			writeSyncMap(sh.file(syncRejectedFile), rejected)
			os.Remove(sh.file(syncPendingFile))
		}
	}
	sh.mu.Lock()
	sh.rejected = rejected
	sh.mu.Unlock()
}

func (sh *shared) rejectedList(key string) int64 {
	sh.mu.Lock()
	defer sh.mu.Unlock()
	return sh.rejected[key]
}
