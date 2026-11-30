package fsutil

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteAtomic(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "f")
	for _, w := range []struct {
		write func(string, []byte) error
		mode  os.FileMode
	}{
		{func(p string, b []byte) error { return WriteAtomic(p, b, 0o640) }, 0o640},
		{WriteAtomicSync, 0o600},
	} {
		os.Remove(p) // a new file: its mode is the writer's
		for _, want := range []string{"one", "two, longer", ""} {
			if err := w.write(p, []byte(want)); err != nil {
				t.Fatal(err)
			}
			if got, _ := os.ReadFile(p); string(got) != want {
				t.Fatalf("read %q, want %q", got, want)
			}
		}
		if st, err := os.Stat(p); err != nil || st.Mode().Perm() != w.mode {
			t.Fatalf("mode %v, want %v (%v)", st.Mode().Perm(), w.mode, err)
		}
		if left, _ := os.ReadDir(dir); len(left) != 1 {
			t.Fatalf("temporary files left: %v", left)
		}
	}
	// a directory that is not there: an error; a target that cannot be replaced (a directory):
	// an error, and the temporary file is not left behind
	if err := WriteAtomic(filepath.Join(dir, "no/such/f"), []byte("x"), 0o644); err == nil {
		t.Fatal("wrote into a missing directory")
	}
	blocked := filepath.Join(dir, "d")
	os.MkdirAll(filepath.Join(blocked, "inside"), 0o755)
	if err := WriteAtomic(blocked, []byte("x"), 0o644); err == nil {
		t.Fatal("replaced a directory that is not empty")
	}
	if _, err := os.Stat(blocked + ".tmp"); err == nil {
		t.Fatal("the temporary file was left behind after a failed rename")
	}
	if err := WriteJSONAtomic(p, map[string]int{"a": 1}, 0o600, false); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(p); string(got) != "{\"a\":1}\n" {
		t.Fatalf("json: %q", got)
	}

}
