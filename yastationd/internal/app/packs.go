package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/celebeing/yastationd/yastationd/internal/display"
)

// packStore is the asset packs on the speaker as last scanned.
type packStore struct {
	root    func() string // the packs' directory on the speaker
	kind    func() string // this speaker's display kind as packs name it (App.packDisplay)
	log     *slog.Logger
	changed func() // called after every scan (the front display's pack layer follows)

	installed atomic.Pointer[map[string]*pack] // by id
	seen      atomic.Value                     // stamp of the last scan (string)
	previews  sync.Map                         // pack id -> its animation library, for "@<pack>/<name>"
}

// Asset packs and the theme stack (docs/asset-packs.md). A pack is <cfw>/packs/<id>/: pack.json
// (its manifest and, optionally, moments) with sounds/<name>.wav and anims/<display>/<name>.led
// or .scled. The stack is the theme key, top first, over level 0 (the built-in behaviour). The
// owner's packs are editable (ownpacks.go); the first, custom ("Your own"), is worn on top unless
// the stack places it or turns it off ("-custom").

const (
	packsDir   = "packs"
	customPack = "custom"
	// maxPackZip bounds an uploaded pack archive, maxPackFiles its unpacked size.
	maxPackZip   = 32 << 20
	maxPackFiles = 64 << 20
)

var (
	packID       = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)
	packFileName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`)
	// packAnimDir is a pack's animation directory per display kind: seg7, or pixels-<w>x<h>.
	packAnimDir = regexp.MustCompile(`^(seg7|pixels-(\d+)x(\d+))$`)
)

// pack is an installed pack's manifest.
type pack struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Version  string   `json:"version,omitempty"`
	Author   string   `json:"author,omitempty"`
	Source   string   `json:"source,omitempty"`
	License  string   `json:"license,omitempty"`
	Displays []string `json:"displays,omitempty"`
	// Editable: one of the owner's packs, made on this speaker (ownpacks.go); an installed one is
	// read-only.
	Editable bool `json:"editable,omitempty"`
	// Moments by display kind ("any" for every one): moment -> candidates.
	Moments map[string]map[string][]show `json:"moments,omitempty"`
}

// packDisplay is this speaker's display kind as packs name it: seg7, pixels-<w>x<h>, "" (none).
func (a *App) packDisplay() string {
	switch {
	case a.screen != nil:
		w, h := a.screen.Size()
		return fmt.Sprintf("pixels-%dx%d", w, h)
	case a.matrix != nil:
		return "seg7"
	}
	return ""
}

func (ps *packStore) dir(id string) string { return filepath.Join(ps.root(), id) }

// exists: id is a pack on this speaker: an installed one, or the owner's own (custom), which
// is there whether or not it has a file yet.
func (ps *packStore) exists(id string) bool { return id == customPack || ps.all()[id] != nil }

// customName is how the owner's own pack is called before it has a manifest.
const customName = "Your own"

// customManifest is the owner's own pack before anything was saved into it.
func customManifest() pack { return pack{ID: customPack, Name: customName, Editable: true} }

// animExt is the file extension of a display kind's animations in a pack.
func animExt(kind string) string {
	if kind == "seg7" {
		return ".scled"
	}
	return ".led"
}

// load reads every installed pack's manifest (a broken one is logged and left out).
func (ps *packStore) load() {
	m := map[string]*pack{}
	ents, _ := os.ReadDir(ps.root())
	ps.seen.Store(ps.stamp(ents))
	for _, e := range ents {
		if !e.IsDir() || !packID.MatchString(e.Name()) {
			continue
		}
		b, err := os.ReadFile(filepath.Join(ps.dir(e.Name()), "pack.json"))
		if errors.Is(err, os.ErrNotExist) && e.Name() == customPack {
			continue // the owner's sounds or animations, no manifest of its own
		}
		var p pack
		if err == nil {
			err = json.Unmarshal(b, &p)
		}
		if err != nil || p.ID != e.Name() {
			ps.log.Warn("packs: left out", "pack", e.Name(), "err", err)
			continue
		}
		m[p.ID] = &p
	}
	ps.installed.Store(&m)
	ps.previews.Range(func(k, _ any) bool { ps.previews.Delete(k); return true })
	ps.changed()
}

// stamp sums up what is on disk under packs/ (each pack's manifest time), so a pack put
// there by hand or by a script, not through the API, is seen without a restart.
func (ps *packStore) stamp(ents []os.DirEntry) string {
	var b strings.Builder
	for _, e := range ents {
		var t int64
		if fi, err := os.Stat(filepath.Join(ps.dir(e.Name()), "pack.json")); err == nil {
			t = fi.ModTime().UnixNano()
		}
		fmt.Fprintf(&b, "%s:%d;", e.Name(), t)
	}
	return b.String()
}

// rescan reloads the packs when the directory changed since the last load.
func (ps *packStore) rescan() {
	ents, _ := os.ReadDir(ps.root())
	if seen, _ := ps.seen.Load().(string); seen != ps.stamp(ents) {
		ps.load()
	}
}

// packAnim loads "@<pack>/<name>": an installed pack's animation for this display, whether the
// pack is in the theme or not (the LED page previews a pack before it is applied).
func (a *App) packAnim(ref string) (display.Anim, bool) {
	id, name, ok := strings.Cut(strings.TrimPrefix(ref, "@"), "/")
	if !ok || !a.packs.exists(id) {
		return nil, false
	}
	dir := filepath.Join(a.packs.dir(id), "anims", a.packDisplay())
	switch f := a.front.(type) {
	case display.PixelFront:
		l, _ := a.packs.previews.LoadOrStore(id, &display.PixelLibrary{Dirs: []string{dir}, W: f.W, H: f.H, Gamma: f.Gamma})
		return l.(*display.PixelLibrary).Load(name)
	case display.Seg7Front:
		l, _ := a.packs.previews.LoadOrStore(id, &display.ClipLibrary{Dirs: []string{dir}, NoBuiltin: true})
		return l.(*display.ClipLibrary).Load(name)
	}
	return nil, false
}

func (ps *packStore) all() map[string]*pack {
	if m := ps.installed.Load(); m != nil {
		return *m
	}
	return nil
}

// packSoundDirs are the stack's sound directories, top first.
func (a *App) packSoundDirs() []string {
	var out []string
	for _, id := range a.themeStack() {
		out = append(out, filepath.Join(a.packs.dir(id), "sounds"))
	}
	return out
}

// refreshPackAnims points the front display's pack layer at the stack's animation directories
// (on start, on a change of the theme key, on an install or a removal).
func (a *App) refreshPackAnims() {
	kind := a.packDisplay()
	var dirs []string
	for _, id := range a.themeStack() {
		dirs = append(dirs, filepath.Join(a.packs.dir(id), "anims", kind))
	}
	if a.front != nil {
		a.front.SetPackDirs(dirs)
	}
}
