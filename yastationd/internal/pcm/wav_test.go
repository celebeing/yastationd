package pcm

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWAV(t *testing.T) {
	w := WAV(make([]byte, 32000), 16000) // one second
	if len(w) != WAVHeaderLen+32000 || !IsWAV(w) || CheckWAV(w) != nil {
		t.Fatalf("len %d, wav %v, check %v", len(w), IsWAV(w), CheckWAV(w))
	}
	p := filepath.Join(t.TempDir(), "a.wav")
	os.WriteFile(p, w, 0o644)
	if d, err := WAVDuration(p); err != nil || d != time.Second {
		t.Fatalf("duration %v, %v", d, err)
	}
	compressed := append([]byte(nil), w...)
	compressed[20] = 85 // MP3 in a WAV
	if CheckWAV(compressed) == nil {
		t.Error("a compressed WAV passed")
	}
	if CheckWAV([]byte("RIFFxxxxWAVE")) == nil || IsWAV([]byte("OggS")) || CheckWAV(nil) == nil {
		t.Error("a short or foreign file passed")
	}
	os.WriteFile(p, []byte("not a wav at all, just forty-four bytes of text.."), 0o644)
	if _, err := WAVDuration(p); err == nil {
		t.Error("a text file has a duration")
	}
}
