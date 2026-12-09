package pcm

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func samples(v ...int16) []byte {
	b := make([]byte, 2*len(v))
	for i, s := range v {
		binary.LittleEndian.PutUint16(b[2*i:], uint16(s))
	}
	return b
}

func TestScaleWAV(t *testing.T) {
	w := WAV(samples(1000, -1000, 32767, -32768), 16000)
	head := append([]byte{}, w[:WAVHeaderLen]...)
	if err := ScaleWAV(w, 0.5); err != nil {
		t.Fatal(err)
	}
	if got, want := w[WAVHeaderLen:], samples(500, -500, 16384, -16384); !bytes.Equal(got, want) {
		t.Errorf("halved: % x, want % x", got, want)
	}
	if !bytes.Equal(w[:WAVHeaderLen], head) {
		t.Errorf("the header changed: % x", w[:WAVHeaderLen])
	}

	// a gain above 1 clips instead of wrapping round
	w = WAV(samples(30000, -30000), 16000)
	ScaleWAV(w, 2)
	if got, want := w[WAVHeaderLen:], samples(32767, -32768); !bytes.Equal(got, want) {
		t.Errorf("clipped: % x, want % x", got, want)
	}

	// a chunk before the data (ffmpeg's LIST) is stepped over, not scaled
	plain := WAV(samples(1000, 2000), 16000)
	list := append([]byte("LIST\x03\x00\x00\x00abc\x00"), plain[36:]...)
	w = append(append([]byte{}, plain[:36]...), list...)
	if err := ScaleWAV(w, 0.5); err != nil {
		t.Fatal(err)
	}
	if got := w[len(w)-4:]; !bytes.Equal(got, samples(500, 1000)) || string(w[44:47]) != "abc" {
		t.Errorf("with a LIST chunk: % x", w[36:])
	}

	// what is not 16-bit PCM is refused and left alone
	eight := WAV(samples(1000), 16000)
	eight[34] = 8
	was := append([]byte{}, eight...)
	if err := ScaleWAV(eight, 0.5); err == nil || !bytes.Equal(eight, was) {
		t.Errorf("8-bit: err %v, changed %v", err, !bytes.Equal(eight, was))
	}
	if ScaleWAV([]byte("not a wav"), 0.5) == nil {
		t.Error("not a WAV: no error")
	}
}

type closeBuf struct {
	bytes.Buffer
	closed bool
}

func (c *closeBuf) Close() error { c.closed = true; return nil }

func TestGain(t *testing.T) {
	var out closeBuf
	if Gain(&out, 1) != &out {
		t.Error("a gain of 1 wraps the writer")
	}
	w := Gain(&out, 0.5)
	in := samples(1000, -2000, 3000)
	for _, part := range [][]byte{in[:1], in[1:4], in[4:5], in[5:]} { // samples split between writes
		if n, err := w.Write(part); n != len(part) || err != nil {
			t.Fatalf("write: %d, %v", n, err)
		}
	}
	w.Close()
	if !bytes.Equal(out.Bytes(), samples(500, -1000, 1500)) || !out.closed {
		t.Errorf("got % x, closed %v", out.Bytes(), out.closed)
	}
	if d := FromDB(-6); d < 0.50 || d > 0.51 {
		t.Errorf("-6 dB = %v", d)
	}
}
