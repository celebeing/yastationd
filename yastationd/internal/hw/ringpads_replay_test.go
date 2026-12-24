package hw

import (
	"bufio"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// The owner's capture of 2026-12-24 (testdata/ring-touch-2026-12-24.txt): turning the ring with
// a finger slowly, fast, "with misses" and from an awkward angle, a palm laid on and slid, slaps,
// center presses. Replayed through RingPads and the ring's axis as the daemon uses them: a
// finger's phase never makes a palm and keeps turning, every palm phase makes one.
func TestRingPadsReplayCapture(t *testing.T) {
	f, err := os.Open("testdata/ring-touch-2026-12-24.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	type phase struct {
		name, kind   string
		palms, steps int
	}
	var phases []*phase
	cur := &phase{name: "start", kind: "none"}
	var r *RingPads
	var axis *CircularAxis
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if rest, ok := strings.CutPrefix(line, "# part "); ok {
			r, axis = NewRingPads(3, 1500*time.Millisecond), NewCircularAxis(AbsInfo{Maximum: 1000}, 10, 750*time.Millisecond)
			cur = &phase{name: rest, kind: "none"}
			continue
		}
		if rest, ok := strings.CutPrefix(line, "# phase "); ok {
			fs := strings.Fields(rest)
			cur = &phase{name: fs[0], kind: fs[1]}
			phases = append(phases, cur)
			continue
		}
		if strings.HasPrefix(line, "#") {
			continue
		}
		var ms int64
		var typ, code uint16
		var v int32
		if _, err := fmt.Sscan(line, &ms, &typ, &code, &v); err != nil {
			t.Fatalf("%q: %v", line, err)
		}
		now := time.Unix(0, 0).Add(time.Duration(ms) * time.Millisecond)
		switch {
		case typ == EvAbs && code == 47:
			r.Slot(v)
		case typ == EvAbs && code == 53:
			r.Touch(v)
		case typ == EvSyn && code == SynReport:
			if r.Report(now) {
				cur.palms++
			}
		case typ == EvAbs && code == 0:
			if r.Palm(now) {
				axis.Reset()
			} else if s := axis.Move(v, now); s != 0 {
				cur.steps += max(s, -s)
			}
		}
	}
	for _, p := range phases {
		t.Logf("%-15s %-6s palms=%d steps=%d", p.name, p.kind, p.palms, p.steps)
		switch p.kind {
		case "finger":
			if p.palms != 0 || p.steps < 10 {
				t.Errorf("%s: a finger's turn made %d palms, %d steps", p.name, p.palms, p.steps)
			}
		case "palm":
			if p.palms == 0 {
				t.Errorf("%s: no palm", p.name)
			}
		}
	}
}
