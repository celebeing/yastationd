package wyoming

import (
	"bytes"
	"flag"
	"os"
	"testing"
)

var updateGolden = flag.Bool("update", false, "rewrite the golden files in testdata")

// What a satellite puts on the wire for Home Assistant, byte for byte: the events of a voice
// session and the answers to its pings. HA's Wyoming integration reads these names and values.
// Meant to change: `go test ./internal/wyoming -run Golden -update`, then read the diff.
func TestGoldenSatelliteEvents(t *testing.T) {
	mic := AudioFormat{Rate: 16000, Width: 2, Channels: 1}
	var b bytes.Buffer
	for _, ev := range []Event{
		Detection("alisa"),
		RunPipeline("asr", "tts"),
		AudioStart(mic),
		AudioChunk(mic, 0, []byte{1, 2, 3, 4}),
		AudioChunk(mic, 1234, []byte{5, 6}),
		{Type: TypeAudioStop},
		Pong(Event{Type: TypePing}),
		Pong(Event{Type: TypePing, Data: map[string]any{"text": "hi"}}),
		{Type: TypePlayed},
		Info(SatelliteInfo{Name: "Kitchen", Description: "A speaker", Version: "v1"}),
	} {
		if err := Write(&b, ev); err != nil {
			t.Fatal(err)
		}
	}
	const path = "testdata/satellite_events.golden"
	if *updateGolden {
		if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test -update to make it)", err)
	}
	if !bytes.Equal(b.Bytes(), want) {
		t.Fatalf("the events a satellite sends differ from %s:\n%s\nIf the change is meant: go test ./internal/wyoming -run Golden -update", path, b.Bytes())
	}
}

func TestAudioFormatOfAnEvent(t *testing.T) {
	def := AudioFormat{Rate: 22050, Width: 2, Channels: 1}
	if got := (Event{Data: map[string]any{"rate": 48000.0, "channels": 2.0}}).AudioFormat(def); got != (AudioFormat{48000, 2, 2}) {
		t.Fatalf("format %+v", got)
	}
	if got := (Event{}).AudioFormat(def); got != def {
		t.Fatalf("defaults %+v", got)
	}
}
