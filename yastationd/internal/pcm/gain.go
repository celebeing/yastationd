package pcm

import (
	"encoding/binary"
	"errors"
	"io"
	"math"
)

// A gain on 16-bit PCM: for a sound the speaker plays quieter than its volume (soft replies).

// FromDB is a level in dB as a factor (-6 dB = about 0.5).
func FromDB(db float64) float64 { return math.Pow(10, db/20) }

// scale multiplies the little-endian S16 samples of b by gain in place, clipping at full scale.
func scale(b []byte, gain float64) {
	for i := 0; i+1 < len(b); i += 2 {
		v := math.Round(float64(int16(binary.LittleEndian.Uint16(b[i:]))) * gain)
		binary.LittleEndian.PutUint16(b[i:], uint16(int16(math.Max(math.MinInt16, math.Min(math.MaxInt16, v)))))
	}
}

// ScaleWAV multiplies the samples of a 16-bit PCM WAV by gain, in place. Anything else (another
// sample width, a compressed file, no data chunk) is an error and b is left as it was.
func ScaleWAV(b []byte, gain float64) error {
	if err := CheckWAV(b); err != nil {
		return err
	}
	bits := 0
	for off := 12; off+8 <= len(b); {
		id, n := string(b[off:off+4]), int(binary.LittleEndian.Uint32(b[off+4:]))
		body := off + 8
		switch id {
		case "fmt ":
			if n < 16 || body+16 > len(b) {
				return errors.New("a short fmt chunk")
			}
			bits = int(binary.LittleEndian.Uint16(b[body+14:]))
		case "data":
			if bits != 16 {
				return errors.New("not 16-bit PCM")
			}
			scale(b[body:min(body+n, len(b))], gain)
			return nil
		}
		off = body + n + n%2 // chunks are word-aligned
	}
	return errors.New("no data chunk")
}

// Gain is w with every S16 sample written through it multiplied by gain; w itself when gain is 1.
// Writes may split a sample: the odd byte waits for the next one.
func Gain(w io.WriteCloser, gain float64) io.WriteCloser {
	if gain == 1 {
		return w
	}
	return &gainWriter{w: w, gain: gain}
}

type gainWriter struct {
	w     io.WriteCloser
	gain  float64
	carry []byte // the first byte of a sample split between two writes
	buf   []byte
}

func (g *gainWriter) Write(p []byte) (int, error) {
	g.buf = append(append(g.buf[:0], g.carry...), p...)
	whole := len(g.buf) &^ 1
	g.carry = append(g.carry[:0], g.buf[whole:]...)
	scale(g.buf[:whole], g.gain)
	if _, err := g.w.Write(g.buf[:whole]); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (g *gainWriter) Close() error { return g.w.Close() }
