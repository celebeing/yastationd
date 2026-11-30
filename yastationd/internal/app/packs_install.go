package app

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/celebeing/yastationd/yastationd/internal/display"
	"github.com/celebeing/yastationd/yastationd/internal/pcm"
)

// Installing and removing asset packs: the archive checked, unpacked beside the old copy, swapped in.

// CheckPack checks a pack archive the way a speaker does before it installs it (cmd/packtool),
// and returns its manifest.
func CheckPack(zipData []byte) (id, name string, files int, err error) {
	p, f, err := readPack(zipData)
	if err != nil {
		return "", "", 0, err
	}
	return p.ID, p.Name, len(f), nil
}

// readPack checks a pack archive: its manifest, every file parsed by the loader that will play
// it. It returns the manifest and the files by their path in the pack.
func readPack(zipData []byte) (*pack, map[string][]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(zipData), int64(len(zipData)))
	if err != nil {
		return nil, nil, fmt.Errorf("not a zip archive: %w", err)
	}
	files, err := packFiles(zr)
	if err != nil {
		return nil, nil, err
	}
	man, ok := files["pack.json"]
	if !ok {
		return nil, nil, errors.New("no pack.json in the archive")
	}
	var p pack
	if err := json.Unmarshal(man, &p); err != nil {
		return nil, nil, fmt.Errorf("pack.json: %w", err)
	}
	if !packID.MatchString(p.ID) || p.ID == customPack {
		return nil, nil, fmt.Errorf("pack.json: id %q: lower-case letters, digits and -, up to 40 (not %q)", p.ID, customPack)
	}
	if p.Name == "" {
		p.Name = p.ID
	}
	for kind, ms := range p.Moments {
		if kind != "any" && kind != "seg7" && !packAnimDir.MatchString(kind) {
			return nil, nil, fmt.Errorf("pack.json: moments for an unknown display %q", kind)
		}
		for name := range ms {
			if _, ok := momentByName[name]; !ok {
				return nil, nil, fmt.Errorf("pack.json: no moment %q", name)
			}
		}
	}
	for name, b := range files {
		if err := checkPackFile(name, b); err != nil {
			return nil, nil, fmt.Errorf("%s: %w", name, err)
		}
	}
	return &p, files, nil
}

// installPack checks a pack archive and installs it, replacing an installed one of the same id
// (never one of the owner's). Installed, a pack is read-only: an editable mark in it is dropped.
func (a *App) installPack(zipData []byte) (*pack, error) {
	r, err := a.importPack(zipData, false)
	return r.pack, err
}

// packImport is what importPack did: the pack, and the version it replaced ("" for a new one), or
// that it skipped the archive.
type packImport struct {
	pack    *pack
	was     string // the version replaced
	updated bool   // a pack of this id was installed and is now replaced
	skipped bool   // the same version is installed already: nothing written
}

// importPack checks a pack archive and installs it. With sameSkip an installed pack of the same id
// and version is left as it is (a batch import of archives already here); another version
// replaces it, as an update. The owner's packs are never replaced.
func (a *App) importPack(zipData []byte, sameSkip bool) (packImport, error) {
	p, files, err := readPack(zipData)
	if err != nil {
		return packImport{}, err
	}
	r := packImport{pack: p}
	if old := a.packs.all()[p.ID]; old != nil && !a.packs.editable(p.ID) {
		if sameSkip && old.Version == p.Version {
			r.skipped = true
			return r, nil
		}
		r.updated, r.was = true, old.Version
	}
	if a.packs.editable(p.ID) {
		return packImport{}, fmt.Errorf("%s is one of your packs here: export it under another id, or remove yours first", p.ID)
	}
	if p.Editable {
		p.Editable = false
		man, _ := json.MarshalIndent(p, "", "  ")
		files["pack.json"] = append(man, '\n')
	}
	total := 0
	for _, b := range files {
		total += len(b)
	}
	root := a.cfwFile(packsDir)
	if err := os.MkdirAll(root, 0o755); err != nil {
		return packImport{}, err
	}
	if err := roomFor(root, int64(total)); err != nil {
		return packImport{}, err
	}
	tmp, err := os.MkdirTemp(root, ".install-*")
	if err != nil {
		return packImport{}, err
	}
	defer os.RemoveAll(tmp)
	for name, b := range files {
		dst := filepath.Join(tmp, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return packImport{}, err
		}
		if err := os.WriteFile(dst, b, 0o644); err != nil {
			return packImport{}, err
		}
	}
	dir := a.packs.dir(p.ID)
	old := dir + ".old"
	os.RemoveAll(old)
	if err := os.Rename(dir, old); err != nil && !errors.Is(err, os.ErrNotExist) {
		return packImport{}, err
	}
	if err := os.Rename(tmp, dir); err != nil {
		os.Rename(old, dir)
		return packImport{}, err
	}
	os.RemoveAll(old)
	a.packs.load()
	return r, nil
}

// packFiles reads an archive's files, by their path in the pack (a single top directory that
// holds everything, as a zipped folder has, is taken off).
func packFiles(zr *zip.Reader) (map[string][]byte, error) {
	var names []string
	for _, f := range zr.File {
		if !f.FileInfo().IsDir() {
			names = append(names, f.Name)
		}
	}
	prefix := ""
	if !slices.Contains(names, "pack.json") {
		for _, n := range names {
			if d, ok := strings.CutSuffix(n, "/pack.json"); ok && !strings.Contains(d, "/") {
				prefix = d + "/"
			}
		}
	}
	out := map[string][]byte{}
	var total uint64
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		name, ok := strings.CutPrefix(f.Name, prefix)
		if !ok || name != path.Clean(name) || strings.HasPrefix(name, "/") || strings.HasPrefix(name, "..") {
			return nil, fmt.Errorf("%s: outside the pack", f.Name)
		}
		if base := path.Base(name); strings.HasPrefix(base, ".") || strings.HasPrefix(strings.ToUpper(base), "README") || strings.HasPrefix(strings.ToUpper(base), "LICENSE") {
			continue // dot files, a readme, a licence: not installed
		}
		total += f.UncompressedSize64
		if total > maxPackFiles {
			return nil, fmt.Errorf("unpacked over %d MB", maxPackFiles>>20)
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		b, err := io.ReadAll(io.LimitReader(rc, maxPackFiles+1))
		rc.Close()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		out[name] = b
	}
	return out, nil
}

// checkPackFile parses one file of a pack with the loader that will play it.
func checkPackFile(name string, b []byte) error {
	if name == "pack.json" {
		return nil
	}
	parts := strings.Split(name, "/")
	switch {
	case len(parts) == 2 && parts[0] == "sounds":
		n, ok := strings.CutSuffix(parts[1], ".wav")
		if !ok || !packFileName.MatchString(n) {
			return errors.New("a sound is sounds/<name>.wav: lower-case letters, digits, - and _")
		}
		return pcm.CheckWAV(b)
	case len(parts) == 3 && parts[0] == "anims":
		m := packAnimDir.FindStringSubmatch(parts[1])
		if m == nil {
			return errors.New("an animation is anims/seg7/<name>.scled or anims/pixels-<w>x<h>/<name>.led")
		}
		if m[1] == "seg7" {
			n, ok := strings.CutSuffix(parts[2], ".scled")
			if !ok || !packFileName.MatchString(n) {
				return errors.New("a seg7 animation is <name>.scled")
			}
			_, err := display.ParseScled(n, bytes.NewReader(b))
			return err
		}
		n, ok := strings.CutSuffix(parts[2], ".led")
		if !ok || !packFileName.MatchString(n) {
			return errors.New("a pixel animation is <name>.led")
		}
		w, _ := strconv.Atoi(m[2])
		h, _ := strconv.Atoi(m[3])
		_, err := display.ParseLed(n, bytes.NewReader(b), w, h, 1)
		return err
	}
	return errors.New("not a file a pack carries (pack.json, sounds/, anims/)")
}

// removePack deletes a pack (an installed one, or one of the owner's) and takes it out of the
// theme keys.
func (a *App) removePack(id string) error {
	_, err := os.Stat(a.packs.dir(id))
	if a.packs.all()[id] == nil && (id != customPack || err != nil) {
		return errors.New("no such pack")
	}
	if err := os.RemoveAll(a.packs.dir(id)); err != nil {
		return err
	}
	for _, here := range []bool{false, true} {
		l := a.themeList(here)
		if len(l) == 0 && (here || id != customPack) || !slices.Contains(withCustom(l), id) {
			continue
		}
		stack := slices.DeleteFunc(withCustom(l), func(s string) bool { return s == id })
		if err := a.setThemes(stack, here); err != nil {
			return err
		}
	}
	a.packs.load()
	return nil
}
