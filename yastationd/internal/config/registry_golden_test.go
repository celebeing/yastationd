package config

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var updateGolden = flag.Bool("update", false, "rewrite the golden files in testdata")

// The settings as the registry describes them: every key in order with its section, kind, range,
// options, flags and default, and the sections with their pages. The settings pages, the API, the
// config parser and the sync are all made from this table, so a key that moves, changes its
// range or loses a flag shows here. Meant: `go test ./internal/config -run Golden -update`, then
// read the diff. (The explaining texts are not compared.)
func TestGoldenRegistry(t *testing.T) {
	var b strings.Builder
	b.WriteString("sections:\n")
	for _, g := range Groups {
		fmt.Fprintf(&b, "  %s | %s | page %s\n", g.ID, g.Title, g.Page)
	}
	b.WriteString("\nkeys:\n")
	for _, k := range Keys {
		var flags []string
		for name, on := range map[string]bool{"runtime": k.Runtime, "sync": k.Sync, "hidden": k.Hidden, "advanced": k.Advanced} {
			if on {
				flags = append(flags, name)
			}
		}
		sortStrings(flags)
		fmt.Fprintf(&b, "%s\n  group=%s kind=%s label=%q\n", k.Name, k.Group, k.Kind, k.Label)
		if k.Kind == "int" || k.Kind == "float" {
			fmt.Fprintf(&b, "  range %v..%v unit=%q\n", k.Min, k.Max, k.Unit)
		}
		if len(k.Options) > 0 {
			fmt.Fprintf(&b, "  options %s\n", strings.Join(k.Options, " "))
		}
		if k.Needs != "" {
			fmt.Fprintf(&b, "  needs %s\n", k.Needs)
		}
		fmt.Fprintf(&b, "  flags [%s]\n", strings.Join(flags, " "))
		if k.Kind != "secret" {
			fmt.Fprintf(&b, "  default %q\n", k.Default())
		}
	}
	got := []byte(b.String())
	path := filepath.Join("testdata", "registry.golden")
	if *updateGolden {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test -update to make it)", err)
	}
	if bytes.Equal(got, want) {
		return
	}
	g, w := strings.Split(string(got), "\n"), strings.Split(string(want), "\n")
	for i := 0; i < len(g) || i < len(w); i++ {
		var x, y string
		if i < len(g) {
			x = g[i]
		}
		if i < len(w) {
			y = w[i]
		}
		if x != y {
			t.Fatalf("the registry differs from %s at line %d:\n  got:  %s\n  want: %s\n"+
				"If the change is meant: go test ./internal/config -run Golden -update", path, i+1, x, y)
		}
	}
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}
