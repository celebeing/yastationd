package app

import (
	"encoding/json"
	"errors"
	"fmt"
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
	installed atomic.Pointer[map[string]*pack] // by id
	seen      atomic.Value                     // packsStamp of the last scan (string)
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

func (a *App) packDir(id string) string { return filepath.Join(a.cfwFile(packsDir), id) }

// packExists: id is a pack on this speaker: an installed one, or the owner's own (custom), which
// is there whether or not it has a file yet.
func (a *App) packExists(id string) bool { return id == customPack || a.installedPacks()[id] != nil }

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

// loadPacks reads every installed pack's manifest (a broken one is logged and left out).
func (a *App) loadPacks() {
	m := map[string]*pack{}
	ents, _ := os.ReadDir(a.cfwFile(packsDir))
	a.packs.seen.Store(a.packsStamp(ents))
	for _, e := range ents {
		if !e.IsDir() || !packID.MatchString(e.Name()) {
			continue
		}
		b, err := os.ReadFile(filepath.Join(a.packDir(e.Name()), "pack.json"))
		if errors.Is(err, os.ErrNotExist) && e.Name() == customPack {
			continue // the owner's sounds or animations, no manifest of its own
		}
		var p pack
		if err == nil {
			err = json.Unmarshal(b, &p)
		}
		if err != nil || p.ID != e.Name() {
			a.log.Warn("packs: left out", "pack", e.Name(), "err", err)
			continue
		}
		m[p.ID] = &p
	}
	a.packs.installed.Store(&m)
	a.packs.previews.Range(func(k, _ any) bool { a.packs.previews.Delete(k); return true })
	a.refreshPackAnims()
}

// packsStamp sums up what is on disk under packs/ (each pack's manifest time), so a pack put
// there by hand or by a script, not through the API, is seen without a restart.
func (a *App) packsStamp(ents []os.DirEntry) string {
	var b strings.Builder
	for _, e := range ents {
		var t int64
		if fi, err := os.Stat(filepath.Join(a.packDir(e.Name()), "pack.json")); err == nil {
			t = fi.ModTime().UnixNano()
		}
		fmt.Fprintf(&b, "%s:%d;", e.Name(), t)
	}
	return b.String()
}

// rescanPacks reloads the packs when the directory changed since the last load.
func (a *App) rescanPacks() {
	ents, _ := os.ReadDir(a.cfwFile(packsDir))
	if seen, _ := a.packs.seen.Load().(string); seen != a.packsStamp(ents) {
		a.loadPacks()
	}
}

// packAnim loads "@<pack>/<name>": an installed pack's animation for this display, whether the
// pack is in the theme or not (the LED page previews a pack before it is applied).
func (a *App) packAnim(ref string) (display.Anim, bool) {
	id, name, ok := strings.Cut(strings.TrimPrefix(ref, "@"), "/")
	if !ok || !a.packExists(id) {
		return nil, false
	}
	dir := filepath.Join(a.packDir(id), "anims", a.packDisplay())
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

func (a *App) installedPacks() map[string]*pack {
	if m := a.packs.installed.Load(); m != nil {
		return *m
	}
	return nil
}

// packSoundDirs are the stack's sound directories, top first.
func (a *App) packSoundDirs() []string {
	var out []string
	for _, id := range a.themeStack() {
		out = append(out, filepath.Join(a.packDir(id), "sounds"))
	}
	return out
}

// refreshPackAnims points the front display's pack layer at the stack's animation directories
// (on start, on a change of the theme key, on an install or a removal).
func (a *App) refreshPackAnims() {
	kind := a.packDisplay()
	var dirs []string
	for _, id := range a.themeStack() {
		dirs = append(dirs, filepath.Join(a.packDir(id), "anims", kind))
	}
	if a.front != nil {
		a.front.SetPackDirs(dirs)
	}
}
