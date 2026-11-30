package app

import (
	"testing"

	"github.com/celebeing/yastationd/yastationd/internal/hw"
)

func TestFoldWhite(t *testing.T) {
	f := []hw.RGBW{{R: 10, B: 250, W: 20}}
	foldWhite(f)
	if f[0] != (hw.RGBW{R: 30, G: 20, B: 255}) {
		t.Fatalf("folded %v", f[0])
	}
}
