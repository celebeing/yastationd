package child

import (
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"
)

func TestBackoff(t *testing.T) {
	now := time.Unix(1_000, 0)
	if got := RetryDelay(8*time.Second, now, now.Add(time.Minute+time.Nanosecond)); got != time.Second {
		t.Fatalf("stable restart delay = %v, want 1s", got)
	}
	if got := RetryDelay(8*time.Second, now, now.Add(time.Minute)); got != 8*time.Second {
		t.Fatalf("short run delay = %v, want 8s", got)
	}
	if got := NextBackoff(32 * time.Second); got != time.Minute+4*time.Second {
		t.Fatalf("backoff = %v", got)
	}
	if got := NextBackoff(time.Minute + 4*time.Second); got != time.Minute+4*time.Second {
		t.Fatalf("capped backoff = %v", got)
	}
}

// A child that keeps dying is restarted with a doubling wait; one that ran long starts again in a
// second; stop ends the wait.
func TestSupervisorRun(t *testing.T) {
	clock := time.Unix(1_000, 0)
	waits := make(chan time.Duration, 8)
	release := make(chan time.Time)
	stop := make(chan struct{})
	runs := 0
	s := Supervisor{Log: slog.New(slog.NewTextHandler(io.Discard, nil)), What: "test: child",
		Now: func() time.Time { return clock },
		After: func(d time.Duration) <-chan time.Time {
			waits <- d
			return release
		}}
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.Run(stop, func() (string, error) {
			runs++
			if runs == 3 {
				clock = clock.Add(2 * time.Minute) // this one ran long
			}
			return "last words", errors.New("exit 1")
		})
	}()
	for i, want := range []time.Duration{time.Second, 2 * time.Second, time.Second, 2 * time.Second} {
		if got := <-waits; got != want {
			t.Fatalf("wait %d = %v, want %v", i, got, want)
		}
		if i < 3 {
			release <- time.Time{}
		}
	}
	close(stop)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return when stopped during a wait")
	}
	if runs != 4 {
		t.Fatalf("the child ran %d times, want 4", runs)
	}
}
