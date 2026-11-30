package app

import (
	"bytes"
	"cmp"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/celebeing/yastationd/yastationd/internal/display"
	"github.com/celebeing/yastationd/yastationd/internal/frametap"
	"github.com/celebeing/yastationd/yastationd/internal/hw"
)

// The packs over the web API (/api/packs) and what the Packs page shows of them.

// packAnimationView is one installed animation for the browser's preview, in the LED preview
// stream's own terms (internal/frametap: the display described as in /info, each frame as in
// /frames: drive values, hex), so the web app draws it with the LED page's renderer.
type packAnimationView struct {
	Screen [2]int               `json:"screen"`         // w, h; 0, 0 = no pixel screen
	Seg7   *frametap.Seg7       `json:"seg7,omitempty"` // a 7-segment display instead
	Frames []packAnimationFrame `json:"frames"`
}

type packAnimationFrame struct {
	Screen string `json:"screen,omitempty"` // RGB per pixel, as driven (the display's gamma applied)
	Seg7   string `json:"seg7,omitempty"`   // drive level per element, hw.MatrixFrame.Drive order
	MS     int64  `json:"ms"`
}

// packAnimationView reads an installed pack's animation for this display. The upload path already
// validated it; parsing again keeps a hand-copied or later-corrupted file out of the browser.
func (a *App) packAnimationView(id, name string) (packAnimationView, error) {
	a.packs.rescan()
	if !packFileName.MatchString(name) || !a.packs.exists(id) {
		return packAnimationView{}, errors.New("no such pack animation")
	}
	kind := a.packDisplay()
	m := packAnimDir.FindStringSubmatch(kind)
	if m == nil {
		return packAnimationView{}, errors.New("this speaker has no supported display")
	}
	b, err := os.ReadFile(filepath.Join(a.packs.dir(id), "anims", kind, name+animExt(kind)))
	if err != nil {
		return packAnimationView{}, errors.New("no such pack animation")
	}
	var v packAnimationView
	if kind == "seg7" {
		c, err := display.ParseScled(name, bytes.NewReader(b))
		if err != nil {
			return packAnimationView{}, err
		}
		colon, dot, degree := a.matrix.Elements()
		v.Seg7 = &frametap.Seg7{Digits: hw.Digits, Colon: colon, Dot: dot, Degree: degree}
		for _, f := range c.Frames {
			d := f.Drive()
			v.Frames = append(v.Frames, packAnimationFrame{Seg7: hex.EncodeToString(d[:]), MS: f.Dur.Milliseconds()})
		}
		return v, nil
	}
	v.Screen[0], _ = strconv.Atoi(m[2])
	v.Screen[1], _ = strconv.Atoi(m[3])
	gamma := 1.0
	if f, ok := a.front.(display.PixelFront); ok {
		gamma = f.Gamma // as the screen is driven, like the stream: the web app undoes it for a monitor
	}
	c, err := display.ParseLed(name, bytes.NewReader(b), v.Screen[0], v.Screen[1], gamma)
	if err != nil {
		return packAnimationView{}, err
	}
	for _, f := range c.Frames {
		data := make([]byte, 0, len(f.Px)*3)
		for _, p := range f.Px {
			data = append(data, p.R, p.G, p.B)
		}
		v.Frames = append(v.Frames, packAnimationFrame{Screen: hex.EncodeToString(data), MS: f.Dur.Milliseconds()})
	}
	return v, nil
}

// packView is a pack as the Packs page shows it.
type packView struct {
	pack
	Moments  []string `json:"moments"` // the moment names it sets for this speaker
	Sounds   []string `json:"sounds"`
	Anims    []string `json:"anims"` // its animations for this speaker's display
	Fits     bool     `json:"fits"`  // it has something for this speaker
	Bytes    int64    `json:"bytes"`
	Position int      `json:"position"` // in the stack, from 0 at the top; -1 not in it
}

// packsNow is GET /api/packs: the installed packs, the stack, the ids it names but this speaker
// lacks.
func (a *App) packsNow() map[string]any {
	a.packs.rescan()
	stack := a.themeStack()
	kind := a.packDisplay()
	views := []packView{}
	all := a.packs.all()
	ids := make([]string, 0, len(all)+1)
	for id := range all {
		if id != customPack {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	ids = append([]string{customPack}, ids...)
	for _, id := range ids {
		v := packView{Position: slices.Index(stack, id)}
		if p := all[id]; p != nil {
			v.pack = *p
		} else {
			v.pack = customManifest()
		}
		for _, k := range []string{"any", kind} {
			for n := range v.pack.Moments[k] {
				v.Moments = appendUnique(v.Moments, n)
			}
		}
		v.pack.Moments = nil
		sort.Strings(v.Moments)
		v.Sounds = listNames(filepath.Join(a.packs.dir(id), "sounds"), ".wav")
		v.Anims = listNames(filepath.Join(a.packs.dir(id), "anims", kind), animExt(kind))
		v.Fits = len(v.Moments)+len(v.Sounds)+len(v.Anims) > 0
		v.Bytes = dirBytes(a.packs.dir(id))
		views = append(views, v)
	}
	var missing []string
	for _, id := range stack {
		if id != customPack && all[id] == nil {
			missing = append(missing, id)
		}
	}
	return map[string]any{"packs": views, "stack": stack, "display": kind, "missing": missing,
		"here": a.themeHere(), "target": a.editTarget(),
		"free": freeBytes(a.cfwFile("")), "max_bytes": maxPackZip}
}

// listNames lists dir's files with ext, without it, sorted.
func listNames(dir, ext string) []string {
	out := []string{}
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if n, ok := strings.CutSuffix(e.Name(), ext); ok && !e.IsDir() {
			out = append(out, n)
		}
	}
	return out
}

func dirBytes(dir string) int64 {
	var n int64
	filepath.WalkDir(dir, func(_ string, e os.DirEntry, err error) error {
		if err == nil && !e.IsDir() {
			if fi, err := e.Info(); err == nil {
				n += fi.Size()
			}
		}
		return nil
	})
	return n
}

// apiPacks serves the Packs page (docs/asset-packs.md):
//
//	GET    /api/packs                       the packs, the stack, what the stack names but is missing
//	PUT    /api/packs[?same=skip]           install a pack (the zip as the body; read-only here), or
//	                                        update one of its id; same=skip leaves the same version
//	                                        as it is. imported: {id, version, updated, was, skipped}
//	POST   /api/packs/new {"name"}          a new pack of the owner's, worn on top
//	PUT    /api/packs/stack                 {"stack": [ids], "here": bool}: the stack worn, top first
//	                                        (here: theme_here; [] ends it); custom left out = off
//	POST   /api/packs/<id>/apply[?here=1]   put it on top
//	POST   /api/packs/<id>/copy             an editable copy of it, in its place in the stack
//	POST   /api/packs/<id>/rename {"name"}  rename one of the owner's
//	DELETE /api/packs/<id>                  remove it
//	GET    /api/packs/<id>/export?id=&name= the pack as an archive (read-only where installed)
//	GET    /api/packs/<id>/anims/<name>     parsed frames for browser preview
//	PUT|DELETE /api/packs/<id>/sounds/<name>  a sound of one of the owner's packs (a WAV)
//	PUT|DELETE /api/packs/<id>/anims/<name>   an animation of one of them, for this display
func (a *App) apiPacks(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/packs"), "/"), "/")
	if parts[0] == "" {
		parts = nil
	}
	var name struct{ Name string }
	readName := func() error {
		if json.NewDecoder(io.LimitReader(r.Body, smallBody)).Decode(&name) != nil {
			return errors.New(`want {"name": …}`)
		}
		return nil
	}
	var (
		err      error
		imported map[string]any // PUT: what the import did
	)
	switch {
	case len(parts) == 0 && r.Method == http.MethodGet:
	case len(parts) == 0 && r.Method == http.MethodPut:
		var b []byte
		b, err = io.ReadAll(io.LimitReader(r.Body, maxPackZip+1))
		if err == nil && len(b) > maxPackZip {
			err = fmt.Errorf("over %d MB", maxPackZip>>20)
		}
		if err == nil {
			var res packImport
			if res, err = a.importPack(b, r.URL.Query().Get("same") == "skip"); err == nil {
				p := res.pack
				imported = map[string]any{"id": p.ID, "version": p.Version, "updated": res.updated, "skipped": res.skipped}
				if res.updated {
					imported["was"] = res.was
				}
				switch {
				case res.skipped:
				case res.updated:
					a.log.Info("packs: updated", "pack", p.ID, "from", res.was, "to", p.Version)
				default:
					a.log.Info("packs: installed", "pack", p.ID, "version", p.Version)
				}
			}
		}
	case len(parts) == 1 && parts[0] == "new" && r.Method == http.MethodPost:
		if err = readName(); err == nil {
			_, err = a.createPack(name.Name)
		}
	case len(parts) == 1 && parts[0] == "stack" && r.Method == http.MethodPut:
		var in struct {
			Stack []string
			Here  bool
		}
		if json.NewDecoder(io.LimitReader(r.Body, smallBody)).Decode(&in) != nil {
			err = errors.New(`want {"stack": [ids], "here": bool}`)
			break
		}
		for _, id := range in.Stack {
			if !a.packs.exists(id) {
				err = fmt.Errorf("no pack %q here", id)
			}
		}
		if err == nil {
			err = a.setThemes(in.Stack, in.Here)
		}
	case len(parts) == 2 && r.Method == http.MethodPost && parts[1] == "apply":
		err = a.applyPack(parts[0], r.URL.Query().Get("here") == "1")
	case len(parts) == 2 && r.Method == http.MethodPost && parts[1] == "copy":
		_, err = a.copyPack(parts[0])
	case len(parts) == 2 && r.Method == http.MethodPost && parts[1] == "rename":
		if err = readName(); err == nil {
			err = a.packs.rename(parts[0], name.Name)
		}
	case len(parts) == 1 && r.Method == http.MethodDelete:
		err = a.removePack(parts[0])
	case len(parts) == 2 && parts[1] == "export" && r.Method == http.MethodGet:
		q := r.URL.Query()
		b, err := a.packs.export(parts[0], q.Get("id"), q.Get("name"))
		if err != nil {
			writeErr(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="`+cmp.Or(q.Get("id"), parts[0])+`.zip"`)
		w.Write(b)
		return
	case len(parts) == 3 && parts[1] == "anims" && r.Method == http.MethodGet:
		v, err := a.packAnimationView(parts[0], parts[2])
		if err != nil {
			writeErr(w, http.StatusUnprocessableEntity, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, v)
		return
	case len(parts) == 3 && (parts[1] == "sounds" || parts[1] == "anims"):
		err = a.packs.putAsset(r, parts[0], parts[1], parts[2])
	default:
		writeErr(w, http.StatusNotFound, "no such packs call")
		return
	}
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	out := a.packsNow()
	if imported != nil {
		out["imported"] = imported
	}
	writeJSON(w, http.StatusOK, out)
}
