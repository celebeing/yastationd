package app

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/hw"
	"github.com/celebeing/yastationd/yastationd/internal/mqtt"
)

// Contract tests: what the outside world sees of the speaker (the command objects and what each
// command does, the HTTP routes) written down as golden files, so a refactor that changes one of
// them fails here. A change that is meant: `go test ./internal/app -run Contract -update`, then
// review the diff of testdata/.

var updateGolden = flag.Bool("update", false, "rewrite the golden files in testdata")

func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *updateGolden {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want := readGolden(t, name)
	if bytes.Equal(got, want) {
		return
	}
	g, w := strings.Split(string(got), "\n"), strings.Split(string(want), "\n")
	for i := 0; i < len(g) || i < len(w); i++ {
		var a, b string
		if i < len(g) {
			a = g[i]
		}
		if i < len(w) {
			b = w[i]
		}
		if a != b {
			t.Fatalf("%s differs from the golden file at line %d:\n  got:  %s\n  want: %s\n"+
				"If the change is meant: go test ./internal/app -run Contract -update", name, i+1, a, b)
		}
	}
}

func readGolden(t *testing.T, name string) []byte {
	t.Helper()
	want, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("%v (run go test -update to make it)", err)
	}
	return want
}

// contractApp is the regress app with topics, so published states reach the mirror.
func contractApp(t *testing.T) *regressApp {
	t.Helper()
	r := newRegressApp(t)
	r.topics = mqtt.NewTopics("yastation", "homeassistant", "t1")
	return r
}

func sortedCommandNames(a *App) []string {
	var names []string
	for n := range a.commands() {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// The command objects a speaker takes (MQTT <obj>/set, the web's /api/control/<obj>, the frame
// tap), without and with each optional feature.
func TestContractCommandSet(t *testing.T) {
	var out strings.Builder
	base := contractApp(t)
	baseNames := sortedCommandNames(base.App)
	fmt.Fprintf(&out, "base:\n  %s\n", strings.Join(baseNames, "\n  "))
	extra := func(label string, set func(a *App)) {
		r := contractApp(t)
		set(r.App)
		have := map[string]bool{}
		for _, n := range baseNames {
			have[n] = true
		}
		var added []string
		for _, n := range sortedCommandNames(r.App) {
			if !have[n] {
				added = append(added, n)
			}
			delete(have, n)
		}
		fmt.Fprintf(&out, "%s: +[%s]", label, strings.Join(added, " "))
		if len(have) > 0 {
			var gone []string
			for n := range have {
				gone = append(gone, n)
			}
			sort.Strings(gone)
			fmt.Fprintf(&out, " -[%s]", strings.Join(gone, " "))
		}
		out.WriteString("\n")
	}
	extra("ambilight", func(a *App) { a.strip.dev = &hw.Ambilight{} })
	extra("voice id", func(a *App) { a.vid = &voiceID{} })
	extra("intercom", func(a *App) { a.ic = &icState{} })
	extra("alerts", func(a *App) {
		c := *a.cfg()
		c.AlertsTopic, c.MQTTHost = "alerts/#", "broker.invalid"
		a.conf.Store(&c)
	})
	golden(t, "contract_commands.golden", []byte(out.String()))
}

// What each command does: the state objects it publishes, the persisted state it changes and the
// layers it leaves on top of the ring and the front display. One line per fact, a block per case.
func TestContractCommandEffects(t *testing.T) {
	cases := []struct{ obj, payload string }{
		{"ring", `{"state":"ON","brightness":300,"color":{"r":1,"g":2,"b":3},"effect":"pulse"}`},
		{"ring", `{"state":"off"}`},
		{"ring", `{"effect":"no-such-effect"}`},
		{"ring", `not json`},
		{"display_mode", "clock"},
		{"display_mode", " off \n"},
		{"display_mode", "message"},
		{"display_mode", "clock_date"},
		{"display_mode", "clock_analog"},
		{"display_mode", "clock_weather"},
		{"display_mode", "nonsense"},
		{"display_message", "hello"},
		{"display_message", ""},
		{"speaker", "STOP"},
		{"speaker", "http://example.invalid/a.mp3"},
		{"show_text", "hi there"},
		{"text_duration", "30"},
		{"text_duration", "0"},
		{"text_duration", "99999"},
		{"text_duration", "12.9"},
		{"text_duration", "x"},
		{"animation_duration", "5"},
		{"ring_animation", "rainbow"},
		{"ring_animation", "off"},
		{"ring_animation", "no-such-effect"},
		{"follow_up", "off"},
		{"follow_up", "nonsense"},
		{"auto_brightness", "ON"},
		{"auto_brightness", "off"},
		{"clock_brightness", "10"},
		{"clock_brightness", "9999"},
		{"expression", "happy"},
		{"expression", "off"},
		{"expression", "no-such"},
		{"express", `{"name":"happy"}`},
		{"express", `{"name":"happy","ttl_ms":500}`},
		{"express", `happy`},
		{"scenario", `{"steps":[{"ring":"pulse","ms":100}]}`},
		{"reply", "none"},
		{"moment", "goodnight"},
		{"moment", `{"shows":[{"steps":[{"ring":"pulse","ms":100}]}],"ttl_ms":500}`},
		{"moment", `{"name":"goodnight","stop":true}`},
		{"moment", "no-such-moment"},
		{"notify_mode", "quiet"},
		{"notify_mode", "nonsense"},
		{"display", `{"surface":"matrix","op":"text","args":{"text":"abc"},"ttl_ms":1000}`},
		{"display", `{"surface":"matrix","op":"number","args":{"n":42}}`},
		{"display", `{"surface":"matrix","op":"countdown","args":{"seconds":90},"priority":7}`},
		{"display", `{"surface":"matrix","op":"clip","args":{"name":"wink"}}`},
		{"display", `{"surface":"matrix","op":"clip","args":{"name":"no-such-clip"}}`},
		{"display", `{"surface":"matrix","op":"frames","args":{"frames":[]}}`},
		{"display", `{"surface":"matrix","op":"clear"}`},
		{"display", `{"surface":"matrix","op":"nonsense"}`},
		{"display", `{"surface":"ring","op":"effect","args":{"name":"comet","color":[0,255,0],"brightness":128},"ttl_ms":1000}`},
		{"display", `{"surface":"ring","op":"effect","args":{"name":"beacon_blue"}}`},
		{"display", `{"surface":"ring","op":"effect","args":{"name":"solid"}}`},
		{"display", `{"surface":"ring","op":"effect","args":{"name":"no-such-effect"}}`},
		{"display", `{"surface":"ring","op":"solid","args":{"r":9,"g":8,"b":7}}`},
		{"display", `{"surface":"ring","op":"pixels","args":{"pixels":[[1,2,3],[4,5,6]]}}`},
		{"display", `{"surface":"ring","op":"clear"}`},
		{"display", `{"surface":"nowhere","op":"x"}`},
		{"display", `not json`},
	}
	var out strings.Builder
	for _, c := range cases {
		r := contractApp(t)
		a := r.App
		fn := a.commands()[c.obj]
		if fn == nil {
			t.Fatalf("no command %q", c.obj)
		}
		before := a.store.get()
		fn([]byte(c.payload))
		fmt.Fprintf(&out, "%s <- %q\n", c.obj, c.payload)
		states := a.states.snapshot()
		var objs []string
		for o := range states {
			objs = append(objs, o)
		}
		sort.Strings(objs)
		for _, o := range objs {
			fmt.Fprintf(&out, "  publishes %s = %s\n", o, states[o].value)
		}
		for _, d := range stateDiff(t, before, a.store.get()) {
			fmt.Fprintf(&out, "  persists %s\n", d)
		}
		now := time.Now()
		a.stage.ring.Frame(now)
		if top := a.stage.ring.Top(); top.Name != "" {
			fmt.Fprintf(&out, "  ring top %s prio %d, strip follows %v\n", top.Name, top.Prio, a.stage.follow.r != nil)
		}
		a.stage.front.Frame(now)
		if top := a.stage.front.Top(); top.Name != "" {
			fmt.Fprintf(&out, "  front top %s prio %d\n", top.Name, top.Prio)
		}
		out.WriteString("\n")
		a.player.Stop()
	}
	golden(t, "contract_command_effects.golden", []byte(out.String()))
}

// stateDiff lists the persisted fields that differ, by their JSON names.
func stateDiff(t *testing.T, before, after persistState) []string {
	t.Helper()
	flat := func(s persistState) map[string]json.RawMessage {
		b, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]json.RawMessage{}
		json.Unmarshal(b, &m)
		return m
	}
	b, a := flat(before), flat(after)
	var out []string
	for k, v := range a {
		if !bytes.Equal(b[k], v) {
			out = append(out, k+" = "+string(v))
		}
	}
	sort.Strings(out)
	return out
}

// The HTTP API's routes: which exist, which need a login, which methods they refuse, and that an
// error is JSON {"error": …}. Each route is called with no token (GET), and with a token by GET
// (the reads only) and by PATCH, a method no route takes. Nothing that writes is called.
func TestContractHTTPRoutes(t *testing.T) {
	a, srv := newWebApp(t)
	c := *a.cfg()
	c.SysRoot = t.TempDir() // every file the handlers look for is under here
	a.conf.Store(&c)
	a.prof.Platform.CFWRoot = "/cfw"
	_, login := call(t, "POST", srv.URL+"/api/login", "", `{"user":"admin","password":"yastation"}`)
	tok, _ := login["token"].(string)
	if tok == "" {
		t.Fatalf("no token from login: %v", login)
	}
	paths := []string{
		"/api/info", "/api/login", "/api/peers", "/api/peers/x", "/api/state", "/api/control/volume",
		"/api/control/no-such", "/api/password", "/api/config", "/api/settings", "/api/sync", "/api/wifi",
		"/api/wifi/networks", "/api/bluetooth", "/api/bluetooth/pair", "/api/moments", "/api/moments/x",
		"/api/moment/x", "/api/log", "/api/vitals", "/api/diag", "/api/assets", "/api/assets/videos/x",
		"/api/calibrate/light", "/api/calibrate/acoustic", "/api/packs", "/api/packs/x", "/api/voices",
		"/api/voices/x", "/api/no-such", "/metrics",
	}
	var out strings.Builder
	line := func(method, path, tok string) {
		req, _ := http.NewRequest(method, srv.URL+path, nil)
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var body struct {
			Error *string `json:"error"`
		}
		kind := "other"
		if json.NewDecoder(resp.Body).Decode(&body) == nil {
			kind = "json"
			if body.Error != nil {
				kind = fmt.Sprintf("error %q", *body.Error)
			}
		}
		who := "anon"
		if tok != "" {
			who = "user"
		}
		fmt.Fprintf(&out, "%-6s %-26s %s -> %d %s\n", method, path, who, resp.StatusCode, kind)
	}
	for _, p := range paths {
		line("GET", p, "")
		line("GET", p, tok)
		line("PATCH", p, tok)
	}
	golden(t, "contract_http_routes.golden", []byte(out.String()))
}

// Every entity Home Assistant can command has a row in controls (a discovery entity added without
// its control would look writable in HA and do nothing), and a shareable option is one of them.
func TestControlsCoverTheEntities(t *testing.T) {
	topics := mqtt.NewTopics("yastation", "homeassistant", "t1")
	b := mqtt.NewBuilder(topics, mqtt.Device{Name: "t"})
	b.RingEffects, b.FollowModes = ringEffects, followModes
	b.HasAmbilight, b.HasAmbilightFx, b.HARingLight = true, true, true
	b.Intercom, b.RoomSound, b.VoiceID, b.Alerts, b.MusicVolume = true, true, true, true, true
	b.AlertsModes = alertsModes
	have := map[string]bool{}
	for _, c := range controls {
		if have[c.obj] {
			t.Errorf("control %q is listed twice", c.obj)
		}
		have[c.obj] = true
	}
	for _, e := range b.Entities() {
		topic, _ := e.Config["command_topic"].(string)
		if topic == "" {
			continue
		}
		if obj := topics.ObjectOf(topic); !have[obj] {
			t.Errorf("entity %s/%s takes commands on %q, and controls has no row for it", e.Component, e.Object, obj)
		}
	}
	for _, o := range syncOptions {
		if !have[o] {
			t.Errorf("shared option %q is not a control", o)
		}
	}
}
