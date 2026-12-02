package app

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// moment/set: Home Assistant fires a moment, and the theme decides what it shows
// (docs/display-expressions.md, "Moments from HA"). The payload is
//   - a bare name, or {"name": …}: a moment of the catalogue (defaulttheme.go) as the worn packs
//     and the built-in theme have it, where the catalogue puts it;
//   - {"shows": [...]}: a moment sent as data, candidates as a pack writes them (references and
//     {"steps": [...]}), the first this speaker can show; by itself, unless a name is given too,
//     where it lies on top of that moment's layers like a pack above all others;
//   - {"silent": true} beside either: the picture and the ring only; {"ttl_ms": …}: how long a
//     bare expression stays (else the catalogue's, else animation_duration);
//   - {"name": …, "stop": true}: ends a held moment ("stop" without a name: the sent one).

// momentHA names a moment sent as data without a name (its slot is "moment:ha").
const momentHA = "ha"

type momentCmd struct {
	Name   string `json:"name"`
	Shows  []show `json:"shows"`
	Silent bool   `json:"silent"`
	Stop   bool   `json:"stop"`
	TTLms  int    `json:"ttl_ms"`
}

func parseMomentCmd(p []byte) (momentCmd, error) {
	var c momentCmd
	p = bytes.TrimSpace(p)
	if len(p) == 0 || p[0] != '{' {
		c.Name = string(p)
	} else if err := json.Unmarshal(p, &c); err != nil {
		return c, err
	}
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" && c.Shows == nil && !c.Stop {
		return c, fmt.Errorf("a moment needs a name or shows")
	}
	if _, ok := momentByName[c.Name]; c.Name != "" && !ok {
		return c, fmt.Errorf("no moment %q", c.Name)
	}
	return c, nil
}

// run fires it on a's speaker.
func (c momentCmd) run(a *App) {
	if c.Stop {
		a.endHook(cmp.Or(c.Name, momentHA))
		return
	}
	if c.Shows == nil && c.TTLms <= 0 {
		if shown, _ := a.fireAs(c.Name, c.Silent); !shown {
			a.log.Info("moment: nothing to show here", "name", c.Name)
		}
		return
	}
	m := catalogued(cmp.Or(c.Name, momentHA))
	p := m.placement()
	switch {
	case c.TTLms > 0:
		p.ttl = time.Duration(c.TTLms) * time.Millisecond
	case c.Name == "":
		p.ttl = time.Duration(a.store.get().AnimSecs) * time.Second
	}
	layers := a.shows.theme.layers(m.Name)
	if c.Shows != nil {
		layers = [][]show{c.Shows}
		if c.Name != "" {
			layers = append(layers, a.shows.theme.layers(c.Name)...)
		}
	}
	m.arm(a)
	if shown, _ := a.shows.showLayers(p, layers, c.Silent); !shown {
		a.log.Info("moment: nothing to show here", "name", m.Name)
	}
}
