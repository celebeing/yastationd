package app

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/config"
	"github.com/celebeing/yastationd/yastationd/internal/fsutil"
	"github.com/celebeing/yastationd/yastationd/internal/health"
)

// settingsHost is what a change of the config does on the speaker.
type settingsHost interface {
	keysChanged(changed []string) // runtime keys changed: their consumers are told
	adoptConfig(data []byte)      // the file was edited in place: take it without a trial
	restart()
}

// settingsFile is the config file as the daemon changes it: one writer at a time, and a saved
// config that needs a restart goes on trial (docs/settings.md).
type settingsFile struct {
	mu sync.Mutex // serialises writers of the config file
	// restartPending: a config was saved on trial and the daemon is about to restart
	restartPending atomic.Bool

	host     settingsHost
	conf     *atomic.Pointer[config.Config] // the config in force (App.conf)
	cfg      func() *config.Config
	log      *slog.Logger
	health   func() health.State
	marker   func() string                               // the trial's marker file
	share    func(next *config.Config, changed []string) // a saved config's shared keys go to the other speakers
	accepted func()                                      // a trial passed
}

// Settings (docs/settings.md): the config file stays the one place for settings. Every change —
// the settings page, the config editor, the sync between speakers — rewrites it and is applied
// at once when every changed key is a runtime one (config.Keys), else by a restart on trial.

// applyText makes data the config: written to the file (the old one kept as .bak), then
// applied live, or by a trial restart when a changed key needs one (restart reports that; the
// caller's reply goes out before the daemon quits). Changes in comments only are just written.
func (sf *settingsFile) applyText(data []byte, why string) (restart bool, changed []string, err error) {
	sf.mu.Lock()
	defer sf.mu.Unlock()
	return sf.applyLocked(data, why)
}

// whySync is applyKeys's why for a value taken from the other speakers: it is not a local
// change, so it never goes out again.
const whySync = "sync"

// applyLocked is applyText with the lock held.
func (sf *settingsFile) applyLocked(data []byte, why string) (restart bool, changed []string, err error) {
	cur := sf.cfg()
	if cur.File == "" {
		return false, nil, errors.New("no config file")
	}
	old, err := os.ReadFile(cur.File)
	if err != nil {
		return false, nil, err
	}
	next, err := checkConfigEdit(old, data)
	if err != nil {
		return false, nil, err
	}
	next.File = cur.File
	if string(old) == string(data) {
		return false, nil, nil
	}
	changed = config.Changed(cur, &next)
	if config.NeedsRestart(changed) {
		if err := sf.saveTrial(old, data); err != nil {
			return false, nil, err
		}
		sf.log.Info("config: saved, restarting on trial", "why", why, "keys", changed)
		if why != whySync {
			sf.share(&next, changed)
		}
		go func() {
			time.Sleep(500 * time.Millisecond) // the reply goes out first
			sf.host.restart()                  // the supervisor starts us again with the new config
		}()
		return true, changed, nil
	}
	if err := sf.write(old, data); err != nil {
		return false, nil, err
	}
	sf.conf.Store(&next)
	sf.host.keysChanged(changed)
	if len(changed) > 0 {
		sf.log.Info("config: applied live", "why", why, "keys", changed)
	}
	if why != whySync {
		sf.share(&next, changed)
	}
	return false, changed, nil
}

// onKeyChange: what a runtime key's new value needs done at once, besides being read at its next
// use. Run after the config is in force, whoever changed it (the settings page, the sync, a pack
// applied): each row's action once when any of its keys changed.
var onKeyChange = []struct {
	keys []string
	do   func(*App)
}{
	{[]string{"volume_max"}, (*App).clampVolumeToCap},
	{[]string{"theme", "theme_here"}, (*App).refreshPackAnims}, // the front display's pack animations follow the stack
}

// keysChanged runs onKeyChange for the changed keys.
func (a *App) keysChanged(changed []string) {
	for _, row := range onKeyChange {
		if slices.ContainsFunc(row.keys, func(k string) bool { return slices.Contains(changed, k) }) {
			row.do(a)
		}
	}
}

// applyKeys sets keys in the config file (an empty list removes a key) with a note, and
// applies the result as applyText does. The read is under the lock: two edits at once must each
// see the other's result, or the second puts the first's key back, and that reads as a local change
// (two shared keys arriving together made every speaker send old values back, without end).
func (sf *settingsFile) applyKeys(changes map[string][]string, note, why string) (restart bool, changed []string, err error) {
	sf.mu.Lock()
	defer sf.mu.Unlock()
	old, err := os.ReadFile(sf.cfg().File)
	if err != nil {
		return false, nil, err
	}
	return sf.applyLocked(config.EditNote(old, changes, note), why)
}

// checkConfigEdit parses the new text of the config file. A bad line is refused unless it was
// already in the old text (the daemon started with it skipped): an old line a newer build refuses
// must not block every other change.
func checkConfigEdit(old, data []byte) (config.Config, error) {
	next, errs := config.ParseLenient(strings.NewReader(string(data)))
	_, oldErrs := config.ParseLenient(strings.NewReader(string(old)))
	had := map[string]bool{}
	for _, e := range oldErrs {
		had[e.Text] = true
	}
	for _, e := range errs {
		if !had[e.Text] {
			return next, e
		}
	}
	return next, nil
}

// write replaces the config file with data, the old text kept as .bak. While a config is on
// trial the .bak is what a failed trial goes back to (saveTrial wrote it) and stays: a live
// change made in that minute is lost with a rollback, which beats rolling back to the config that
// failed.
func (sf *settingsFile) write(old, data []byte) error {
	path := sf.cfg().File
	if _, err := os.Stat(sf.marker()); err == nil {
		old = nil
	}
	return writeConfigFile(path, old, data)
}

// writeConfigFile replaces the file at path with data; old (nil = leave the .bak) goes to .bak.
func writeConfigFile(path string, old, data []byte) error {
	if old != nil {
		if err := fsutil.WriteAtomic(path+".bak", old, 0o600); err != nil {
			return err
		}
	}
	return fsutil.WriteAtomic(path, data, 0o600)
}

// adoptConfig records that the file now holds data, for writers that apply their own key live
// (the login, the light calibration): the next diff must not see those keys as changes.
func (a *App) adoptConfig(data []byte) {
	next, _ := config.ParseLenient(strings.NewReader(string(data)))
	next.File = a.cfg().File
	a.conf.Store(&next)
	a.refreshPackAnims() // the theme key may have moved
}

// settingView is one config key as the settings page shows it.
type settingView struct {
	Name     string   `json:"name"`
	Group    string   `json:"group"`
	Label    string   `json:"label"`
	Doc      string   `json:"doc"`
	Kind     string   `json:"kind"`
	Min      float64  `json:"min,omitempty"`
	Max      float64  `json:"max,omitempty"`
	Unit     string   `json:"unit,omitempty"`
	Options  []string `json:"options,omitempty"`
	Runtime  bool     `json:"runtime"`
	Sync     bool     `json:"sync"`
	Advanced bool     `json:"advanced,omitempty"`
	Value    []string `json:"value"`           // secrets: [secretMask] when set
	Default  []string `json:"default"`         //
	Board    []string `json:"board,omitempty"` // the board profile's value, where it stands in for the default
	Set      bool     `json:"set"`             // the file sets it (else the default rules)
	Changed  bool     `json:"changed"`         // set to something other than the default (or the board's)
}

// boardHas: this board has the hardware a key needs ("" = any board).
func (a *App) boardHas(needs string) bool {
	switch needs {
	case "ambilight":
		return a.prof.Ambilight.Kind != "" && a.prof.Ambilight.Kind != "none"
	case "pixels":
		return a.prof.Matrix.Kind == "dotmatrix-fb"
	case "bluetooth":
		return a.prof.Audio.Bluetooth
	case "ble_proxy":
		return a.prof.Platform.BLEProxy
	}
	return true
}

// sameLines: two values of a key are the same text (a key set to nothing and a key with no lines
// are: "theme =" against the default of none).
func sameLines(a, b []string) bool { return strings.Join(a, "\n") == strings.Join(b, "\n") }

// secretMask stands for a secret's value both ways: shown for a set secret, and sent back
// unchanged it leaves the secret as it is.
const secretMask = "••••••••"

func (a *App) settingViews() []settingView {
	c := a.cfg()
	boardVals := a.boardValues()
	out := []settingView{}
	for _, k := range config.Keys {
		if k.Hidden || !a.boardHas(k.Needs) {
			continue
		}
		v := settingView{Name: k.Name, Group: k.Group, Label: k.Label, Doc: k.Doc, Kind: k.Kind,
			Min: k.Min, Max: k.Max, Unit: k.Unit, Options: k.Options, Runtime: k.Runtime, Sync: k.Sync,
			Advanced: k.Advanced, Value: k.Get(c), Default: k.Default(), Set: c.Has(k.Name)}
		if v.Value == nil {
			v.Value = []string{}
		}
		if v.Default == nil {
			v.Default = []string{}
		}
		v.Board = boardVals[k.Name]
		ref := v.Default
		if v.Board != nil {
			ref = v.Board
		}
		v.Changed = v.Set && !sameLines(v.Value, ref) && !(zeroIsBoard[k.Name] && sameLines(v.Value, []string{"0"}))
		if k.Kind == "secret" {
			v.Default = []string{}
			if len(v.Value) == 1 && v.Value[0] != "" {
				v.Value = []string{secretMask}
			} else {
				v.Value = []string{}
			}
		}
		out = append(out, v)
	}
	return out
}

// apiSettings: GET the keys with their values and descriptions; PUT {"changes": {key: [lines]}}
// sets keys (an empty list removes the key, back to its default) and replies what happened.
func (a *App) apiSettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		_, terr := os.Stat(a.trialMarker())
		skipped := a.cfg().Skipped
		if skipped == nil {
			skipped = []string{}
		}
		writeJSON(w, http.StatusOK, map[string]any{"groups": config.Groups, "keys": a.settingViews(), "trial": terr == nil, "skipped": skipped})
	case http.MethodPut:
		var in struct {
			Changes map[string][]string `json:"changes"`
		}
		if json.NewDecoder(io.LimitReader(r.Body, listBody)).Decode(&in) != nil || len(in.Changes) == 0 {
			writeErr(w, http.StatusBadRequest, "want {\"changes\": {key: [values]}}")
			return
		}
		changes := map[string][]string{}
		for name, vals := range in.Changes {
			k := config.Lookup(name)
			if k == nil || k.Hidden {
				writeErr(w, http.StatusUnprocessableEntity, name+": not a setting")
				return
			}
			if k.Kind == "secret" && len(vals) == 1 && vals[0] == secretMask {
				continue // unchanged
			}
			if !k.List() && len(vals) > 1 {
				writeErr(w, http.StatusUnprocessableEntity, name+": one value")
				return
			}
			changes[name] = vals
		}
		if len(changes) == 0 {
			writeApplied(w, false, nil)
			return
		}
		// read and written under one lock (applyKeys): an edit of the sync's arriving
		// meanwhile must not be undone by this one
		restart, changed, err := a.settings.applyKeys(changes, "set from the web app", "settings")
		var cannotRead *fs.PathError
		if errors.As(err, &cannotRead) { // the config file itself: the speaker's trouble, not the request's
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		if err != nil {
			writeErr(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		writeApplied(w, restart, changed)
	default:
		writeErr(w, http.StatusMethodNotAllowed, "GET or PUT")
	}
}

// edit changes keys in the config file in place (validated, the old file kept as .bak).
func (sf *settingsFile) edit(changes map[string][]string, note string) error {
	sf.mu.Lock()
	defer sf.mu.Unlock()
	if sf.cfg().File == "" {
		return errors.New("no config file")
	}
	old, err := os.ReadFile(sf.cfg().File)
	if err != nil {
		return err
	}
	data := config.EditNote(old, changes, note)
	if _, err := checkConfigEdit(old, data); err != nil {
		return err
	}
	if err := sf.write(old, data); err != nil {
		return err
	}
	sf.host.adoptConfig(data)
	return nil
}

// writeApplied is the reply to a saved config change: whether the daemon restarts on trial, and
// the keys that changed.
func writeApplied(w http.ResponseWriter, restart bool, changed []string) {
	if changed == nil {
		changed = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "restarting": restart, "changed": changed})
}

// The config editor (docs/web-ui.md, "Saving the config"): the file's text in, validated by the
// daemon's own parser, saved with the old one as .bak and a trial marker, then the daemon
// restarts. It removes the marker after configTrial up; a crash before that makes the supervisor
// put the .bak back.

const configTrial = time.Minute

func (a *App) trialMarker() string {
	return a.cfwFile("config.trial")
}

func (a *App) apiConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		b, err := os.ReadFile(a.cfg().File)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		_, terr := os.Stat(a.trialMarker())
		writeJSON(w, http.StatusOK, map[string]any{"file": a.cfg().File, "text": string(b), "trial": terr == nil})
	case http.MethodPut:
		var in struct{ Text string }
		if json.NewDecoder(io.LimitReader(r.Body, textBody)).Decode(&in) != nil {
			writeErr(w, http.StatusBadRequest, "bad request")
			return
		}
		restart, changed, err := a.settings.applyText([]byte(in.Text), "config editor")
		if err != nil {
			writeErr(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		writeApplied(w, restart, changed)
	default:
		writeErr(w, http.StatusMethodNotAllowed, "GET or PUT")
	}
}

func (sf *settingsFile) saveTrial(old, data []byte) error {
	// A trial already under way — a restart pending (several shared keys arriving at once), or the
	// minute after it (a second restart key saved while the first is judged): the .bak and the
	// marker keep the config and the health from before the first change, so a rollback goes all
	// the way.
	if _, err := os.Stat(sf.marker()); err == nil {
		sf.restartPending.Store(true)
		return fsutil.WriteAtomic(sf.cfg().File, data, 0o600)
	}
	if err := fsutil.WriteAtomic(sf.cfg().File+".bak", old, 0o600); err != nil {
		return err
	}
	// The marker holds the health before the save: the new config must do at least as well.
	if err := fsutil.WriteAtomic(sf.marker(), []byte(strconv.Itoa(int(sf.health()))), 0o644); err != nil {
		return err
	}
	sf.restartPending.Store(true)
	if err := fsutil.WriteAtomic(sf.cfg().File, data, 0o600); err != nil {
		// nothing changed: no trial to judge at the next start, no restart pending
		os.Remove(sf.marker())
		sf.restartPending.Store(false)
		return err
	}
	return nil
}

// trialLoop judges a config on trial after configTrial: accepted when the speaker is at least
// as healthy (broker, HA's pipeline) as before the save, else rolled back.
func (sf *settingsFile) trialLoop(stop <-chan struct{}) {
	b, err := os.ReadFile(sf.marker())
	if err != nil {
		return
	}
	before, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		before = int(health.OfflineNoLAN) // no record: anything goes
	}
	sf.log.Info("config: on trial", "for", configTrial, "health_before", health.State(before).String())
	select {
	case <-stop:
		return
	case <-time.After(configTrial):
	}
	if now := sf.health(); int(now) > before {
		sf.trialFailed("health " + now.String() + ", was " + health.State(before).String())
		return
	}
	// Under the config's lock: a save that found the trial under way keeps this trial's backup
	// and marker (saveTrial), so the marker must not go between its look and its write.
	sf.mu.Lock()
	if sf.restartPending.Load() {
		// a restart key was saved into this trial a moment ago: the daemon restarts with it, and
		// the marker stays for the next start to judge both
		sf.mu.Unlock()
		return
	}
	os.Remove(sf.marker())
	sf.mu.Unlock()
	sf.accepted()
	sf.log.Info("config: accepted")
}

// trialFailed rolls a config on trial back (no-op when none is): the .bak goes back, the marker
// goes, the daemon restarts.
func (sf *settingsFile) trialFailed(why string) {
	sf.mu.Lock() // no save in between: the rollback and a save write the same file
	defer sf.mu.Unlock()
	if _, err := os.Stat(sf.marker()); err != nil {
		return
	}
	sf.log.Error("config: the config on trial fails, rolling back", "why", why)
	if old, err := os.ReadFile(sf.cfg().File + ".bak"); err == nil {
		fsutil.WriteAtomic(sf.cfg().File, old, 0o600)
	}
	os.Remove(sf.marker())
	sf.host.restart()
}
