package child

import (
	"log/slog"
	"time"
)

// Supervisor keeps a child process running: when it exits it is started again, a second later
// the first time and twice as long after every quick exit, up to about a minute; a child that
// ran for over a minute starts again in a second.
type Supervisor struct {
	Log  *slog.Logger
	What string // for the log: "<What> exited, restarting"
	// Now and After replace the clock (tests); nil = the real one.
	Now   func() time.Time
	After func(time.Duration) <-chan time.Time
}

// Run calls once (which starts the child and returns when it has exited, with what there is to
// say about that: its error, the end of its stderr) again and again until stop closes. once must
// return when stop closes.
func (s Supervisor) Run(stop <-chan struct{}, once func() (stderr string, err error)) {
	now, after := s.Now, s.After
	if now == nil {
		now = time.Now
	}
	if after == nil {
		after = time.After
	}
	backoff := time.Second
	for {
		start := now()
		stderr, err := once()
		select {
		case <-stop:
			return
		default:
		}
		delay := RetryDelay(backoff, start, now())
		s.Log.Warn(s.What+" exited, restarting", "err", err, "in", delay, "stderr", stderr)
		select {
		case <-stop:
			return
		case <-after(delay):
		}
		backoff = NextBackoff(delay)
	}
}

// RetryDelay is the wait before the next start: backoff, or a second after a run of over a minute.
func RetryDelay(backoff time.Duration, start, end time.Time) time.Duration {
	if end.Sub(start) > time.Minute {
		return time.Second
	}
	return backoff
}

// NextBackoff doubles backoff until it has passed a minute.
func NextBackoff(backoff time.Duration) time.Duration {
	if backoff < time.Minute {
		return backoff * 2
	}
	return backoff
}
