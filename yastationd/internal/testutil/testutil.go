// Package testutil holds what the tests of several packages share: a silent logger, stand-ins
// for the programs the daemon runs (aplay, arecord, the vendor hosts), waiting for a condition.
// It is imported by _test files only.
package testutil

import (
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Log is a logger that writes nothing.
func Log() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// FakeBins writes each script (name -> body, a "#!/bin/sh" file) into a new directory and puts it
// first on PATH for the test. It returns the directory.
func FakeBins(t testing.TB, scripts map[string]string) string {
	t.Helper()
	dir := BinDir(t)
	for name, body := range scripts {
		FakeBin(t, dir, name, body)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	return dir
}

// FakeBin writes one executable script into dir and returns its path.
func FakeBin(t testing.TB, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// BinDir is a temporary directory for stand-in programs that may still write into it when the
// test returns (a player started at the test's end logs its argument): removed with retries,
// where t.TempDir would fail the test.
func BinDir(t testing.TB) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "fakebin")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for i := 0; i < 40 && os.RemoveAll(dir) != nil; i++ {
			time.Sleep(50 * time.Millisecond)
		}
	})
	return dir
}

// Eventually waits up to 5 s for cond, polling; it fails the test naming what did not happen.
// Use it instead of a fixed sleep for anything that finishes.
func Eventually(t testing.TB, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

// FreeUDPPort is a UDP port free on the loopback right now.
func FreeUDPPort(t testing.TB) int {
	t.Helper()
	c, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).Port
}
