package child

import "testing"

func TestTailKeepsTheEnd(t *testing.T) {
	tl := NewTail(8)
	tl.Write([]byte("0123456789"))
	tl.Write([]byte("ab\n"))
	if got := tl.String(); got != "56789ab" {
		t.Fatalf("tail %q", got)
	}
	if got := NewTail(4).String(); got != "" {
		t.Fatalf("empty tail %q", got)
	}
}
