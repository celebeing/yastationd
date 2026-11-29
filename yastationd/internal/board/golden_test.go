package board

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"
)

var updateGolden = flag.Bool("update", false, "rewrite the golden files in testdata")

// Every built-in board profile as the parser reads it, field by field. A rework of the parser
// (Profile.set) must give the same profiles; a profile changed on purpose shows as a diff here:
// `go test ./internal/board -run Golden -update`, then read it.
func TestGoldenProfiles(t *testing.T) {
	for _, name := range Names() {
		p, err := Builtin(name)
		if err != nil {
			t.Fatal(err)
		}
		got, err := json.MarshalIndent(p, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, '\n')
		path := filepath.Join("testdata", name+".golden")
		if *updateGolden {
			if err := os.WriteFile(path, got, 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%v (run go test -update to make it)", err)
		}
		if !bytes.Equal(got, want) {
			t.Errorf("profile %s differs from %s; if the change is meant: go test ./internal/board -run Golden -update", name, path)
		}
	}
}
