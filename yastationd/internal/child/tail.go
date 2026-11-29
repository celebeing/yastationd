// Package child holds what the daemon's supervised child processes (the voice front-end, the
// music player, arecord) share.
package child

import (
	"strings"
	"sync"
)

// Tail keeps the last max bytes written to it: a child's stderr, to log when the child exits.
// A vendor library may write there all the time, so it is kept, not logged line by line.
type Tail struct {
	mu  sync.Mutex
	max int
	b   []byte
}

// NewTail makes a Tail of max bytes.
func NewTail(max int) *Tail { return &Tail{max: max} }

func (t *Tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	if over := len(t.b) - t.max; over > 0 {
		t.b = append(t.b[:0], t.b[over:]...)
	}
	return len(p), nil
}

// String is what is kept, trimmed.
func (t *Tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(string(t.b))
}
