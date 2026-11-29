package fsutil

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteAtomic(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "f")
	for _, write := range []func(string, []byte) error{
		func(p string, b []byte) error { return WriteAtomic(p, b, 0o640) },
		WriteAtomicSync,
	} {
		for _, want := range []string{"one", "two, longer", ""} {
			if err := write(p, []byte(want)); err != nil {
				t.Fatal(err)
			}
			if got, _ := os.ReadFile(p); string(got) != want {
				t.Fatalf("read %q, want %q", got, want)
			}
		}
		if left, _ := os.ReadDir(dir); len(left) != 1 {
			t.Fatalf("temporary files left: %v", left)
		}
	}
	// a directory that is not there: an error, and nothing left behind
	if err := WriteAtomic(filepath.Join(dir, "no/such/f"), []byte("x"), 0o644); err == nil {
		t.Fatal("wrote into a missing directory")
	}
	if err := WriteJSONAtomic(p, map[string]int{"a": 1}, 0o600, false); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(p); string(got) != "{\"a\":1}\n" {
		t.Fatalf("json: %q", got)
	}
	if st, _ := os.Stat(p); st.Mode().Perm() != 0o600 && st.Mode().Perm() != 0o640 {
		t.Fatalf("mode %v", st.Mode())
	}
}
