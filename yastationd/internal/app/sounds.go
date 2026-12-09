package app

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/display"
	"github.com/celebeing/yastationd/yastationd/internal/pcm"
)

// Sounds by name (docs/asset-packs.md): a moment's step plays a sound named, not a file. A name
// resolves through soundDirs, the first that has <name>.wav; none = silent. The stock sounds are
// decoded into <cfw>/sounds by `make sounds`; packs add their own directories in front.

// library is what this speaker has to show and play: the sounds by name, the front display's
// animations (its own and the packs'), the scenarios, and whether a reference or a step has
// anything to give here and for how long. It only looks things up; nothing is shown or played
// through it.
type library struct {
	front       func() display.Front                  // the front display; nil = none
	hasRing     func() bool                           // the speaker has a ring
	soundDirs   func() []string                       // where a sound name is looked up, first match wins
	packAnim    func(ref string) (display.Anim, bool) // "@<pack>/<name>"
	scenarioDir func() string                         // the owner's scenarios
}

// soundName is what a sound may be called: it is a file name in every sound directory.
var soundName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`)

// soundDirs are the directories a sound name is looked up in, first match wins: the theme
// stack's packs, then the decoded stock sounds.
func (a *App) soundDirs() []string {
	return append(a.packSoundDirs(), a.cfwFile("sounds"))
}

// soundPath is the WAV a sound name plays; "" when no directory has it. A name may list
// fallbacks, "calls_ringing_incoming|notification_sound": the first one found plays.
func (lb *library) soundPath(name string) string {
	for _, n := range strings.Split(name, "|") {
		if !soundName.MatchString(n) {
			continue
		}
		for _, d := range lb.soundDirs() {
			p := filepath.Join(d, n+".wav")
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}
	}
	return ""
}

// soundLen is how long a sound name plays (0: none, or not a readable WAV); of a random pick
// ("a,b"), the longest.
func (lb *library) soundLen(name string) time.Duration {
	if alts := strings.Split(name, ","); len(alts) > 1 {
		var d time.Duration
		for _, n := range alts {
			d = max(d, lb.soundLen(strings.TrimSpace(n)))
		}
		return d
	}
	p := lb.soundPath(name)
	if p == "" {
		return 0
	}
	d, err := pcm.WAVDuration(p)
	if err != nil {
		return 0
	}
	return d
}

// soundNames lists every sound name this speaker can play, sorted.
func (lb *library) soundNames() []string {
	seen := map[string]bool{}
	for _, d := range lb.soundDirs() {
		ents, _ := os.ReadDir(d)
		for _, e := range ents {
			if n, ok := strings.CutSuffix(e.Name(), ".wav"); ok && soundName.MatchString(n) {
				seen[n] = true
			}
		}
	}
	out := make([]string, 0, len(seen))
	for n := range seen {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// cue is a sound a show plays: its name, whether it is said as speech (other playback stops
// first), and its volume in percent of the speaker's (a step's "volume"; 0 = 100).
type cue struct {
	name   string
	phrase bool
	volume int
}

// gain is the cue's own volume as a factor: the square of its share of the speaker's volume, as
// the music's volume under Master is (musicGain), so 50 sounds about half as loud.
func (c cue) gain() float64 {
	if c.volume <= 0 || c.volume >= 100 {
		return 1
	}
	f := float64(c.volume) / 100
	return f * f
}

// playSound plays a cue on channel beside everything else (a newer sound on the same channel
// cuts it), or as speech. False when its name has no sound here. The voice dialog's sounds
// follow its soft reply too (softreply.go).
func (a *App) playSound(channel string, c cue) bool {
	p := a.shows.lib.soundPath(c.name)
	if p == "" || a.player == nil {
		return false
	}
	gain := c.gain()
	if channel == slotVoice || channel == soundSlot(slotVoice) {
		gain *= a.volume.soft.gain(false)
	}
	if c.phrase {
		a.announce(p, gain)
		return true
	}
	a.unmute()
	if err := a.player.BlipOn(channel, p, gain); err != nil {
		a.log.Warn("sound", "name", c.name, "err", err)
		return false
	}
	return true
}
