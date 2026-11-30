package app

import (
	"errors"
	"slices"
)

// The theme stack: which packs this speaker wears, in what order, and changing that.

// themeHere: this speaker wears a stack of its own (theme_here), not the shared one (theme).
func (a *App) themeHere() bool { return len(a.cfg().ThemesHere) > 0 }

// themeStack is the packs in force, top first: theme_here, else the theme key; custom on top when
// the list does not place it, left out when the list says "-custom".
func (a *App) themeStack() []string {
	if l := a.cfg().ThemesHere; len(l) > 0 {
		return withCustom(l)
	}
	return withCustom(a.cfg().Themes)
}

func withCustom(l []string) []string {
	if slices.Contains(l, customOff) {
		return slices.DeleteFunc(slices.Clone(l), func(s string) bool { return s == customOff })
	}
	if slices.Contains(l, customPack) {
		return slices.Clone(l)
	}
	return append([]string{customPack}, l...)
}

// customOff in a theme list turns custom off (unlisted, it is worn on top).
const customOff = "-" + customPack

// themeMoment is a moment's candidates from the first pack in the stack that has the moment, and
// that pack's id.
func (a *App) themeMoment(name string) ([]show, string, bool) {
	packs := a.packs.all()
	kind := a.packDisplay()
	for _, id := range a.themeStack() {
		p := packs[id]
		if p == nil {
			continue
		}
		for _, k := range []string{kind, "any"} {
			if c, ok := p.Moments[k][name]; ok {
				return c, id, true
			}
		}
	}
	return nil, "", false
}

// themeList is the theme key (here: theme_here) as written.
func (a *App) themeList(here bool) []string {
	if here {
		return a.cfg().ThemesHere
	}
	return a.cfg().Themes
}

// applyPack puts a pack on top of the theme key, or (here) of theme_here, which starts as a copy of
// the stack the speaker wears. The Packs page edits whichever is in force.
func (a *App) applyPack(id string, here bool) error {
	if !a.packs.exists(id) {
		return errors.New("no such pack")
	}
	base := withCustom(a.cfg().Themes)
	if here {
		base = a.themeStack()
	}
	rest := slices.DeleteFunc(base, func(s string) bool { return s == id })
	return a.setThemes(append([]string{id}, rest...), here)
}

// setThemes writes the stack a speaker wears into the theme key, or theme_here (an empty list ends
// it), and points the animations at the result. A stack without custom says "-custom" (unlisted,
// custom would be worn on top).
func (a *App) setThemes(ids []string, here bool) error {
	key := "theme"
	if here {
		key = "theme_here"
	}
	ids = slices.DeleteFunc(slices.Clone(ids), func(s string) bool { return s == customOff })
	if (len(ids) > 0 || !here) && !slices.Contains(ids, customPack) {
		ids = append(ids, customOff)
	}
	if !here && slices.Equal(ids, []string{customPack}) {
		ids = nil // the default: custom alone
	}
	_, _, err := a.settings.applyKeys(map[string][]string{key: ids}, "set from the Packs page", "packs")
	a.refreshPackAnims()
	return err
}

func appendUnique(s []string, v string) []string {
	if slices.Contains(s, v) {
		return s
	}
	return append(s, v)
}
