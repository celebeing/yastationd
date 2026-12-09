package mqtt

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the golden files in testdata")

// golden compares got with testdata/<name>; -update rewrites the file.
func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test -update to make it)", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s differs from the golden file: what Home Assistant sees of the speaker changed.\n"+
			"If that is meant, run `go test ./internal/mqtt -update` and review the diff.\n%s", name, firstDiff(got, want))
	}
}

// firstDiff shows the first line that differs.
func firstDiff(got, want []byte) string {
	g, w := bytes.Split(got, []byte("\n")), bytes.Split(want, []byte("\n"))
	for i := 0; i < len(g) || i < len(w); i++ {
		var a, b []byte
		if i < len(g) {
			a = g[i]
		}
		if i < len(w) {
			b = w[i]
		}
		if !bytes.Equal(a, b) {
			return "line " + itoa(i+1) + ":\n  got:  " + string(a) + "\n  want: " + string(b)
		}
	}
	return ""
}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// discoveryDump is every discovery message of b, by topic, as indented JSON.
func discoveryDump(t *testing.T, b *Builder) []byte {
	t.Helper()
	all := map[string]json.RawMessage{}
	var order []string
	for _, e := range b.Entities() {
		if WebOnly[e.Object] {
			continue // not published to HA; listed below with their configs all the same
		}
		topic, payload := b.build(e)
		if _, dup := all[topic]; dup {
			t.Fatalf("two entities on %s", topic)
		}
		all[topic] = payload
		order = append(order, topic)
	}
	for _, e := range b.Entities() {
		if WebOnly[e.Object] {
			_, payload := b.build(e)
			all["web-only/"+e.Component+"/"+e.Object] = payload
		}
	}
	_ = order
	keys := make([]string, 0, len(all))
	for k := range all {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var out bytes.Buffer
	for _, k := range keys {
		var v any
		if err := json.Unmarshal(all[k], &v); err != nil {
			t.Fatal(err)
		}
		pretty, _ := json.MarshalIndent(v, "", "  ")
		out.WriteString(k + "\n")
		out.Write(pretty)
		out.WriteString("\n\n")
	}
	return out.Bytes()
}

// The contract with Home Assistant: every entity's discovery topic and config, for a speaker with
// nothing optional and for one with everything. An entity renamed, a topic moved or a field
// dropped breaks the owners' dashboards and automations, so a refactor must leave these files alone.
func TestDiscoveryGolden(t *testing.T) {
	dev := Device{Identifiers: []string{"yastation_t1"}, Name: "Test", Model: "Station", Manufacturer: "m",
		SWVersion: "v0", Connections: [][2]string{{"mac", "02:00:00:00:00:01"}}}
	topics := NewTopics("yastation", "homeassistant", "t1")

	golden(t, "discovery_min.golden", discoveryDump(t, NewBuilder(topics, dev)))

	b := NewBuilder(topics, dev)
	b.RingEffects = []string{"solid", "pulse"}
	b.FollowModes = []string{"off", "on"}
	b.HasAmbilight, b.HasAmbilightFx = true, true
	b.AmbilightFx = []string{"spectrum", "vu"}
	b.DisplayModes = []string{"clock", "clock_date", "off", "message"}
	b.HARingLight = true
	b.Intercom = true
	b.RoomSound, b.SoundSPL = true, true
	b.VoiceID = true
	b.Alerts = true
	b.AlertsModes = []string{"off", "quiet", "loud"}
	b.MusicVolume = true
	b.QuietVolume = true
	b.SetIntercomPeers([]string{"Kitchen", "Bedroom"})
	golden(t, "discovery_full.golden", discoveryDump(t, b))
}
