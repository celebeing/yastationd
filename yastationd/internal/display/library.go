package display

import (
	"slices"
	"sync"
)

// What the two animation libraries (ClipLibrary: 7-segment clips, PixelLibrary: screen patterns)
// and the two fronts' animation lookup share.

// libCache is a library's cache of parsed animations by name. A missing one is not remembered:
// it is looked up again next time (a conversion or an install may have run since).
type libCache[C interface{ Blank() bool }] struct {
	mu    sync.Mutex
	cache map[string]C
}

// load returns the first of names that find gives and that lights something (a blank animation
// is skipped in favour of the next name), from the cache when it is there.
func (l *libCache[C]) load(names []string, find func(string) (C, error)) (C, bool) {
	if l.cache == nil {
		l.cache = map[string]C{}
	}
	for _, n := range names {
		if c, ok := l.cache[n]; ok {
			return c, true
		}
		if c, err := find(n); err == nil && !c.Blank() {
			l.cache[n] = c
			return c, true
		}
	}
	var none C
	return none, false
}

// setDirs replaces *dirs and drops the cache (the theme stack or a pack changed).
func (l *libCache[C]) setDirs(dirs *[]string, to []string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	*dirs, l.cache = slices.Clone(to), nil
}

// library is a pointer to a library of animations C (nil = none).
type library[C Anim] interface {
	comparable
	Load(names ...string) (C, bool)
	Names() []string
	SetDirs(dirs []string)
}

// findAnim resolves the animation name on a front: a theme's by the exact name first (packs),
// then the semantic name through table among the display's own (stock).
func findAnim[C Anim, L library[C]](packs, stock L, table map[string][]string, name string) (Anim, bool) {
	var none L
	if packs != none {
		if c, ok := packs.Load(name); ok {
			return c, true
		}
	}
	if stock == none {
		return nil, false
	}
	return pickAnim(table, name, stock.Load)
}

// animNames lists what findAnim can find by its own name: the packs' and the display's.
func animNames[C Anim, L library[C]](packs, stock L) []string {
	var none L
	var out []string
	if packs != none {
		out = packs.Names()
	}
	if stock != none {
		out = append(out, stock.Names()...)
	}
	return uniqueSorted(out)
}

// pickAnim loads the semantic animation name through table (its candidates, in order; a name not
// in the table is a file name itself; an empty entry = none on this display).
func pickAnim[A Anim](table map[string][]string, name string, load func(...string) (A, bool)) (Anim, bool) {
	names, ok := table[name]
	if !ok {
		names = []string{name}
	}
	if len(names) == 0 {
		return nil, false
	}
	a, ok := load(names...)
	if !ok {
		return nil, false
	}
	return a, true
}
