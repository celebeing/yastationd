package board

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBergamotBuiltin(t *testing.T) {
	p, err := Builtin("bergamot")
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	if p.Ring.Pixels != 6 || p.Input.Keys[582] != "voice" || p.Input.Switches[14] != "mic_mute" ||
		len(p.Wake.Mics) != 3 || p.Wake.Ref != 6 || len(p.Audio.Unmute) != 1 ||
		p.Platform.CFWRoot != "/bkupgrade/cfw" || p.Platform.UserlandArch != "armhf" {
		t.Fatalf("unexpected profile: %+v", p)
	}
}

// Orion's odd bits: 13ch capture at 96 kHz through the stock plug chain, dot-matrix fb
// screen, three amp unmutes — and the vendor wake: 6 mics + 7 speaker refs (multi-ref,
// passed to spotter-host as -Q).
func TestOrionBuiltin(t *testing.T) {
	p, err := Builtin("orion")
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	if p.Mic.Channels != 13 || p.Mic.Rate != 96000 || p.Mic.Voice != 0 ||
		p.Mic.RouteControl != "Loopback tdmin lb source" || p.Mic.RouteValue != 1 {
		t.Errorf("mic = %+v", p.Mic)
	}
	if len(p.Audio.Unmute) != 3 {
		t.Errorf("unmute = %q", p.Audio.Unmute)
	}
	if !p.Audio.Bluetooth || p.Audio.BluetoothVolume != "Bluetooth Master Playback Volume" || p.Audio.BluetoothVolumeDefault != 255 {
		t.Errorf("Bluetooth volume = %q/%d", p.Audio.BluetoothVolume, p.Audio.BluetoothVolumeDefault)
	}
	if p.Matrix.Kind != "dotmatrix-fb" || p.Ring.Pixels != 36 ||
		p.Ambilight.Kind != "sysfs-rgbw" || p.Ambilight.Pixels != 12 ||
		len(p.Ambilight.Colors) != 4 || len(p.Ambilight.Dies) != 2 ||
		p.Platform.CFWRoot != "/bkupgrade/cfw" || p.Platform.UserlandArch != "aarch64" ||
		len(p.Platform.StopInitd) != 1 || p.Platform.StopInitd[0] != "S31animation" {
		t.Errorf("matrix %q / ring %d / ambilight %+v / platform %+v",
			p.Matrix.Kind, p.Ring.Pixels, p.Ambilight, p.Platform)
	}
	if p.Input.Keys[581] != "panel_gesture" || p.Input.Keys[582] != "voice" ||
		p.Input.Absolute[0] != "volume_ring" ||
		p.Input.AbsoluteRange[0] != (AbsoluteRange{Minimum: 0, Maximum: 1000}) {
		t.Errorf("input = %+v", p.Input)
	}
	if p.Wake.VQEPreset != "orion" || len(p.Wake.Mics) != 6 {
		t.Errorf("wake mics/preset = %+v", p.Wake)
	}
	wantRefs := []int{6, 7, 8, 9, 10, 11, 12}
	if len(p.Wake.Refs) != len(wantRefs) {
		t.Fatalf("wake.refs = %v, want %v", p.Wake.Refs, wantRefs)
	}
	for i, r := range p.Wake.Refs {
		if r != wantRefs[i] {
			t.Errorf("wake.refs[%d] = %d, want %d", i, r, wantRefs[i])
		}
	}
}

func TestDetectAndOverride(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "proc/device-tree"), 0o755)
	os.WriteFile(filepath.Join(root, "proc/device-tree/compatible"), []byte("yandex,bergamot-evt1\x00yandex,bergamot\x00amlogic, axg\x00"), 0o644)
	os.MkdirAll(filepath.Join(root, "etc"), 0o755)
	os.WriteFile(filepath.Join(root, "etc/board.conf"), []byte("audio.mic_gain_value = 36\naudio.unmute = a 1\naudio.unmute = b 2\nkey.582 = none\n"), 0o644)

	if got := Detect(root); got != "bergamot" {
		t.Fatalf("Detect = %q", got)
	}
	p, err := Load(root, "auto", "/etc/board.conf")
	if err != nil {
		t.Fatal(err)
	}
	if p.Audio.MicGainValue != 36 {
		t.Errorf("override not applied: %d", p.Audio.MicGainValue)
	}
	if len(p.Audio.Unmute) != 2 || p.Audio.Unmute[0] != "a 1" { // a repeated key replaces the inherited list
		t.Errorf("unmute = %q", p.Audio.Unmute)
	}
	if _, ok := p.Input.Keys[582]; ok {
		t.Error("key.582 = none should drop the mapping")
	}
}

func TestUnknownBoard(t *testing.T) {
	if _, err := Load(t.TempDir(), "auto", ""); err == nil {
		t.Fatal("expected a detection error")
	}
	if _, err := Load("", "nope", ""); err == nil {
		t.Fatal("expected unknown profile error")
	}
}

// Every embedded profile must parse and validate — a new board's .conf is checked by go test.
func TestAllBuiltinProfilesValid(t *testing.T) {
	names := Names()
	if len(names) == 0 {
		t.Fatal("no built-in profiles")
	}
	for _, n := range names {
		p, err := Builtin(n)
		if err != nil {
			t.Errorf("%s: %v", n, err)
			continue
		}
		if err := p.Validate(); err != nil {
			t.Errorf("%s: %v", n, err)
		}
		if p.Name != n || len(p.Match) == 0 {
			t.Errorf("%s: name %q / match %v — name must equal the file name and match must be set", n, p.Name, p.Match)
		}
	}
}

func TestPlatformMetadataValidation(t *testing.T) {
	p, err := Builtin("bergamot")
	if err != nil {
		t.Fatal(err)
	}
	p.Platform.CFWRoot = "relative/cfw"
	if err := p.Validate(); err == nil {
		t.Fatal("relative platform.cfw_root accepted")
	}
	p.Platform.CFWRoot = "/bkupgrade/cfw"
	p.Platform.UserlandArch = "arm64"
	if err := p.Validate(); err == nil {
		t.Fatal("unknown platform.userland_arch accepted")
	}
}

func TestVolumeCurve(t *testing.T) {
	a := AudioSpec{VolumeMax: 255, VolumeMap: []VolumePoint{{0, 0}, {1, 33}, {20, 255}}}
	for _, c := range []struct{ pct, raw int }{{0, 0}, {1, 33}, {5, 33}, {10, 45}, {50, 138}, {100, 255}} {
		if got := a.RawFromPercent(c.pct); got != c.raw {
			t.Errorf("RawFromPercent(%d) = %d, want %d", c.pct, got, c.raw)
		}
	}
	for pct := 5; pct <= 100; pct++ { // 1..4 % land on the first step
		if got := a.PercentFromRaw(a.RawFromPercent(pct)); got != pct {
			t.Errorf("%d%% -> %d -> %d%%", pct, a.RawFromPercent(pct), got)
		}
	}
	if a.PercentFromRaw(0) != 0 || a.PercentFromRaw(17) != 3 {
		t.Error("below the first step")
	}
	// Keys walk the stock grid from anywhere, and stop at the ends.
	for _, c := range []struct{ raw, n, want int }{
		{0, 1, 33}, {33, -1, 0}, {33, 1, 45}, {97, 1, a.RawFromLevel(7)}, {255, 1, 255}, {0, -1, 0}, {255, -2, a.RawFromLevel(18)},
	} {
		if got := a.StepVolume(c.raw, c.n); got != c.want {
			t.Errorf("StepVolume(%d, %d) = %d, want %d", c.raw, c.n, got, c.want)
		}
	}
	// No map: a straight line, as before.
	lin := AudioSpec{VolumeMax: 255}
	for pct := 0; pct <= 100; pct++ {
		if got := lin.PercentFromRaw(lin.RawFromPercent(pct)); got != pct {
			t.Errorf("linear %d%% -> %d%%", pct, got)
		}
	}
}

func TestAbsoluteRangeValidation(t *testing.T) {
	if _, err := Parse(strings.NewReader("abs_range.0 = 3,0\n")); err == nil {
		t.Fatal("reversed abs_range accepted")
	}
}

func TestOrionVolumeCurve(t *testing.T) {
	p, err := Builtin("orion")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ pct, raw int }{{0, 0}, {10, 14}, {30, 102}, {50, 163}, {90, 240}, {100, 255}} {
		if got := p.Audio.RawFromPercent(c.pct); got != c.raw {
			t.Errorf("orion %d %% = raw %d, want %d (the stock platformToAlsaMap)", c.pct, got, c.raw)
		}
	}
}

// A board.conf from an earlier version still loads: its retired keys (the sound paths) are
// accepted and ignored.
func TestRetiredBoardKeysStillLoad(t *testing.T) {
	root := t.TempDir()
	var lines []string
	for k := range retiredKeys {
		lines = append(lines, k+" = /bkupgrade/cfw/sounds/x.wav")
	}
	os.WriteFile(filepath.Join(root, "board.conf"), []byte(strings.Join(lines, "\n")+"\n"), 0o644)
	if _, err := Load(root, "bergamot", "board.conf"); err != nil {
		t.Fatal(err)
	}
}

// Phone pairing (docs/bluetooth.md) is on where it was checked on a unit: orion and pickle.
func TestBluetoothBoards(t *testing.T) {
	for name, want := range map[string]bool{"orion": true, "pickle": true, "bergamot": false} {
		p, err := Builtin(name)
		if err != nil {
			t.Fatal(err)
		}
		if p.Audio.Bluetooth != want {
			t.Errorf("%s: audio.bluetooth = %v, want %v", name, p.Audio.Bluetooth, want)
		}
		if want && p.Audio.BluetoothVolume == "" {
			t.Errorf("%s: no audio.bluetooth_volume", name)
		}
	}
}

// The outer ring is checked like the inner one: a mistyped kind must not silently mean "none".
func TestValidateOuterRing(t *testing.T) {
	p, err := Builtin("pickle")
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	bad := p
	bad.Outer.Kind = "sysfs-rgbb"
	if err := bad.Validate(); err == nil {
		t.Error("an unknown outer.kind passed")
	}
	bad = p
	bad.Outer.Kind, bad.Outer.Pixels = "sysfs-rgb", 0
	if err := bad.Validate(); err == nil {
		t.Error("an outer ring with no pixels passed")
	}
}

// A ring's keys are the ring's and the outer ring's alike, but for the pixel at the back, which
// only the ring has; an unknown one is refused for both.
func TestRingKeys(t *testing.T) {
	base := "platform.cfw_root = /x\nplatform.userland_arch = armhf\nring.kind = none\n"
	for line, ok := range map[string]bool{
		"ring.rear = 3":      true,
		"outer.pixels = 16":  true,
		"outer.rear = 3":     false,
		"ring.bogus = 1":     false,
		"outer.bogus = 1":    false,
		"ring.pixels = many": false,
	} {
		if _, err := Parse(strings.NewReader(base + line + "\n")); (err == nil) != ok {
			t.Errorf("%q: err %v, want accepted=%v", line, err, ok)
		}
	}
}
