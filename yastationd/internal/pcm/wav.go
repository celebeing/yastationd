// Package pcm has what the daemon's audio code shares about 16-bit PCM: the WAV container for
// now (the files aplay plays and the captures we keep).
package pcm

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"time"
)

// WAVHeaderLen is the canonical PCM WAV header (RIFF + fmt + data chunk headers).
const WAVHeaderLen = 44

// WAV wraps 16-bit mono PCM at rate in a WAV header.
func WAV(pcm []byte, rate int) []byte {
	h := make([]byte, WAVHeaderLen, WAVHeaderLen+len(pcm))
	copy(h, "RIFF")
	binary.LittleEndian.PutUint32(h[4:], uint32(36+len(pcm)))
	copy(h[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(h[16:], 16)
	binary.LittleEndian.PutUint16(h[20:], 1) // PCM
	binary.LittleEndian.PutUint16(h[22:], 1) // mono
	binary.LittleEndian.PutUint32(h[24:], uint32(rate))
	binary.LittleEndian.PutUint32(h[28:], uint32(rate*2))
	binary.LittleEndian.PutUint16(h[32:], 2)
	binary.LittleEndian.PutUint16(h[34:], 16)
	copy(h[36:], "data")
	binary.LittleEndian.PutUint32(h[40:], uint32(len(pcm)))
	return append(h, pcm...)
}

// IsWAV: head (the file's first 12 bytes or more) is a RIFF/WAVE file's.
func IsWAV(head []byte) bool {
	return len(head) >= 12 && string(head[:4]) == "RIFF" && string(head[8:12]) == "WAVE"
}

// CheckWAV: b is a PCM WAV aplay plays (RIFF/WAVE, format 1).
func CheckWAV(b []byte) error {
	if len(b) < WAVHeaderLen || !IsWAV(b) {
		return errors.New("not a WAV file")
	}
	if string(b[12:16]) == "fmt " {
		if f := binary.LittleEndian.Uint16(b[20:]); f != 1 {
			return errors.New("not PCM (compressed WAV)")
		}
	}
	return nil
}

// WAVDuration estimates a PCM wav's length from its byte rate and file size (ffmpeg's few extra
// header bytes add microseconds).
func WAVDuration(path string) (time.Duration, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	h := make([]byte, WAVHeaderLen)
	if _, err := io.ReadFull(f, h); err != nil {
		return 0, err
	}
	fi, err := f.Stat()
	if err != nil {
		return 0, err
	}
	byteRate := binary.LittleEndian.Uint32(h[28:32])
	if string(h[:4]) != "RIFF" || byteRate == 0 {
		return 0, fmt.Errorf("%s: not a PCM wav", path)
	}
	return time.Duration(fi.Size()-WAVHeaderLen) * time.Second / time.Duration(byteRate), nil
}
