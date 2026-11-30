// Package app wires the hardware, display stacks, MQTT and health monitor into the daemon.
package app

import (
	"context"
	"encoding/json"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/ambifx"
	"github.com/celebeing/yastationd/yastationd/internal/bluetooth"
	"github.com/celebeing/yastationd/yastationd/internal/board"
	"github.com/celebeing/yastationd/yastationd/internal/config"
	"github.com/celebeing/yastationd/yastationd/internal/display"
	"github.com/celebeing/yastationd/yastationd/internal/frametap"
	"github.com/celebeing/yastationd/yastationd/internal/health"
	"github.com/celebeing/yastationd/yastationd/internal/hw"
	"github.com/celebeing/yastationd/yastationd/internal/ledcolor"
	"github.com/celebeing/yastationd/yastationd/internal/logship"
	"github.com/celebeing/yastationd/yastationd/internal/luxcal"
	"github.com/celebeing/yastationd/yastationd/internal/mqtt"
	"github.com/celebeing/yastationd/yastationd/internal/timesync"
	"github.com/celebeing/yastationd/yastationd/internal/version"
	"github.com/celebeing/yastationd/yastationd/internal/wake"
	"github.com/celebeing/yastationd/yastationd/internal/wifisetup"
	"github.com/celebeing/yastationd/yastationd/internal/wyoming"
)

const (
	frameInterval = 66 * time.Millisecond // ~15 Hz render loop
	// The pixel screen runs at the stock patterns' own frame time (20 ms in every orion .led):
	// at 15 Hz two of three frames were dropped and one-frame details (the wink's sparkles) were
	// held three times too long, which reads as noise.
	screenInterval  = 20 * time.Millisecond
	volumeBubbleTTL = 2 * time.Second
	marqueeBaseStep = 350 * time.Millisecond // one character per step, at marquee_speed 1
	telemetryEvery  = 30 * time.Second       // uptime and lux to MQTT
	// daemonLog is where the supervisor writes the daemon's output (the web log view, log_remote).
	daemonLog = "/tmp/yastationd.log"
)

type App struct {
	// conf: the config in force. Keys marked runtime in the registry (config.Keys) change while
	// the daemon runs (applyConfigText), so read it through cfg() at the point of use.
	conf      atomic.Pointer[config.Config]
	weather   weatherState // the weather for the clock_weather display mode (weather.go)
	follow    stripFollow  // the ring layer the rear strip follows (stripfollow.go)
	confMu    sync.Mutex   // serialises writers of the config file
	shared    shared       // the items shared with the other speakers (sync.go)
	forgetBus retainedBus  // tests: the broker for forgetting a speaker (forget.go); nil = a.mqtt
	// restartPending: a config was saved on trial and the daemon is about to restart
	restartPending atomic.Bool
	prof           board.Profile // this station's hardware
	log            *slog.Logger
	loc            *time.Location
	start          time.Time

	ring                 *hw.Ring
	outer                *hw.Ring // the outer ring (pickle's big one); nil on boards without
	ambilight            *hw.Ambilight
	fx                   ambilightFx   // streamed effects on it (ambilightfx.go)
	matrix               *hw.Matrix    // seg7 sysfs display
	screen               *hw.DotMatrix // fbdev pixel display
	mixer                *hw.Mixer
	player               *hw.Player
	mic                  *hw.Mic
	spot                 *wake.Spotter              // nil when the wake word is off
	vid                  *voiceID                   // voice ID (voiceid.go); nil when off
	vstore               *voiceStore                // the voices' store (voicestore.go); nil unless voice_store
	lastSubhit           atomic.Pointer[wake.Event] // the spotter's last near miss of the wake word (wakecapture.go)
	diagBusy             atomic.Bool                // a diagnostics archive is being made (diag.go)
	lifeState            atomic.Int32               // lifecycle (lifecycle.go)
	front                display.Front              // the front display's scenes and animations; nil = no front display
	seqs                 sequences
	music                musicState  // Music Assistant player; music.host nil when off
	playing              atomic.Bool // our aplay is running
	sat                  *satellite
	muted                atomic.Bool      // mic-mute switch latch
	clock                *timesync.Syncer // nil when time_sync is off
	setup                *wifisetup.Mode  // Wi-Fi setup mode; nil when off
	cpu                  cpuMeter         // /proc/stat between two reads
	combo                keyCombo
	ic                   *icState         // intercom; nil when off
	alerts               alertState       // Grafana alerts on here (alerts.go)
	ship                 *logship.Shipper // logs to the LAN syslog server; nil when off
	room                 *roomSound       // mic levels (room sensors, arbitration); nil when not needed
	arb                  arbiter
	states               stateMirror // the last value of every state object (statemirror.go)
	web                  webServer
	btMu                 sync.RWMutex
	bt                   bluetoothControl
	bluetoothVolumeReady atomic.Bool
	bluetoothDuckMu      sync.Mutex
	bluetoothDuckRaw     int
	media                mediaState                 // the music sources (media.go)
	voiceGates           atomic.Int64               // wake words put through voice ID's gate so far (voiceGate)
	lastVoice            atomic.Pointer[heardVoice] // the latest voice verdict here (sharedtimers.go)

	ringStack   *display.Stack[display.RingFrame]
	outerStack  *display.Stack[display.RingFrame] // the outer ring's layers; nil without one
	matrixStack *display.Stack[display.FrontFrame]

	topics  mqtt.Topics
	mqtt    *mqtt.Client
	builder *mqtt.Builder // the HA discovery of what this speaker has; nil in tests without one

	hmon  *health.Monitor
	store *stateStore

	luxPath string
	pdDir   string // USB-C PD sink in sysfs ("" = none)

	autoBright   atomicFloat                      // auto clock brightness target (0 = no reading yet)
	shownBright  atomicFloat                      // the level shown now, gliding to the target
	brightAt     time.Time                        // last stepBrightness; render goroutine only
	backlight    *hw.Backlight                    // the front screen's backlight; nil = dim the frames
	blPrev       int                              // the backlight of the frame written last; render goroutine only
	luxSmooth    atomicFloat                      // smoothed light in lux, published to HA
	luxKnown     atomic.Bool                      // luxSmooth holds a reading (0 lux in the dark is one)
	yields       sync.Map                         // slot -> func() bool: its layers see-through (stage.go)
	packs        atomic.Pointer[map[string]*pack] // the installed asset packs (packs.go)
	packsSeen    atomic.Value                     // packsStamp of the last load (string)
	packPreviews sync.Map                         // pack id -> its animation library, for "@<pack>/<name>"
	luxReading   atomicFloat                      // the same reading before the calibration
	luxUnitCal   atomic.Pointer[[]luxcal.Point]   // set from the web app (lightcal.go); nil = the config's
	luxCalBusy   atomic.Bool                      // a calibration measurement is running
	acousticMu   sync.Mutex
	acoustic     acousticCalView
	acousticStop context.CancelFunc

	baseFx    display.RenderFunc[display.RingFrame] // ring effect layer; render goroutine only
	baseFxKey string

	ambilightFrame      []hw.RGBW // cached solid frame; rebuilt only when the HA state changes
	ambilightFrameKey   ambilightVisual
	ambilightFrameKnown bool
	// The ambilight's colour renderer for the current calibration and white (ambilightcolor.go).
	colorMu       sync.Mutex
	colorKnown    bool
	colorKey      string
	colorRenderer *ledcolor.Renderer
	timers        timers
	animSel       timedSelect // the ring_animation select's return to "off"
	exprSel       timedSelect // the expression select's

	quit context.CancelFunc // ends Run: a deliberate restart (the supervisor starts us again)

	marquee     display.RenderFunc[display.FrontFrame] // message-mode layer; render goroutine only
	marqueeText string
	marqueeAt   time.Duration // the marquee's step (marquee_speed) when it was built

	tap *frametap.Tap // the LED preview stream; nil when frametap_addr is off

	vol     display.VolumeScene // the front display's volume indication, made on first use
	volOnce sync.Once

	video videoState // the video display mode (video.go)
}

type ambilightVisual struct {
	On         bool
	Mode       string
	Hue, Sat   float64
	Kelvin     int
	Brightness int
	Renderer   *ledcolor.Renderer
}

// cfg is the config in force (see App.conf); the defaults when none was stored (tests).
func (a *App) cfg() *config.Config {
	if c := a.conf.Load(); c != nil {
		return c
	}
	d := config.Default()
	a.conf.CompareAndSwap(nil, &d)
	return a.conf.Load()
}

// newBuilder describes this speaker to Home Assistant: the device, and which entities it has (the
// discovery follows from them, internal/mqtt/discovery.go).
func (a *App) newBuilder() *mqtt.Builder {
	dev := mqtt.Device{
		Identifiers:  []string{"yastation_" + a.cfg().DeviceID},
		Name:         a.cfg().DeviceName,
		Model:        a.prof.Model + " (" + a.prof.Name + ")",
		Manufacturer: "Yandex (de-Yandexed)",
		SWVersion:    version.Version,
	}
	if mac := a.wifiMAC(); mac != "" && (a.bluetoothProxyOn() || a.weatherOn()) {
		// The ESPHome entry (the proxy, the weather) names its device by this MAC: with it here too, Home
		// Assistant links the two devices as one piece of hardware (docs/esphome-api.md).
		dev.Connections = [][2]string{{"mac", strings.ToLower(mac)}}
	}
	b := mqtt.NewBuilder(a.topics, dev)
	b.RingEffects = ringEffects
	b.FollowModes = followModes
	b.HasAmbilight = a.ambilight != nil
	b.HasAmbilightFx = a.ambilightFxOn()
	b.AmbilightFx = ambifx.Names
	b.HARingLight = a.cfg().HARingLight
	b.DisplayModes = a.displayModes()
	b.Intercom = a.ic != nil
	b.RoomSound = a.roomSoundEnabled()
	b.SoundSPL = a.splOffset() != 0
	b.VoiceID = a.vid != nil
	b.Alerts = a.alertsOn()
	b.AlertsModes = alertsModes
	return b
}

// newShipper sends the daemon's log and the system's to the LAN syslog server (log_remote), with a
// spool on flash for what is logged while the network is down (docs/storage.md).
func (a *App) newShipper() *logship.Shipper {
	cfw := a.prof.Platform.CFWRoot
	return &logship.Shipper{Addr: a.cfg().LogRemote, Host: a.cfg().DeviceID, Log: a.log,
		Sources: []logship.Source{
			{Path: a.cfg().Path(daemonLog), App: "yastationd"},
			{Path: a.cfg().Path("/var/log/messages"), App: "syslog"},
		},
		Spool: a.cfg().Path(cfw + "/log-spool"), SpoolMax: a.cfg().LogSpoolKB << 10,
		PosFile: a.cfg().Path("/tmp/yastationd.logship")}
}

// Run owns the daemon until ctx is cancelled.
func (a *App) Run(ctx context.Context) error {
	ctx, a.quit = context.WithCancel(ctx)
	defer a.quit()
	a.builder = a.newBuilder()

	a.hmon = health.New(a.cfg().Path(a.cfg().HeartbeatFile), a.onHealthChange)
	for _, p := range a.cfg().Probes {
		name, addr, role := parseProbe(p)
		a.hmon.AddProbe(name, addr, role)
	}

	a.loadSyncRejected() // before the broker hands over the shared values
	if a.cfg().MQTTHost != "" {
		a.mqtt = mqtt.New(mqtt.Options{
			Host: a.cfg().MQTTHost, Port: a.cfg().MQTTPort,
			User: a.cfg().MQTTUser, Pass: a.cfg().MQTTPass,
			ClientID:  "yastationd-" + a.cfg().DeviceID,
			Topics:    a.topics,
			Log:       a.log,
			OnConnect: a.onMQTTConnect,
			OnBroker:  a.hmon.SetBrokerConnected,
		})
		a.mqtt.Connect()
	} else {
		a.log.Warn("no mqtt_host configured; running local-only")
	}
	a.publishAllState() // fills the state mirror for the web too, broker or not
	a.startBluetooth(ctx)
	a.startESPHome(ctx) // the Bluetooth proxy for Home Assistant, when on (esphome.go)

	if a.cfg().HTTPAddr != "" {
		if err := a.startWeb(ctx); err != nil {
			a.log.Warn("web: cannot listen", "addr", a.cfg().HTTPAddr, "err", err)
			a.trialFailed("the web server cannot listen on " + a.cfg().HTTPAddr)
		}
	}

	if a.setup != nil {
		a.setup.Recover() // a previous run that died in setup mode left the Wi-Fi client stopped
	}
	go a.restoreVolume()
	if g := a.prof.Audio; g.MicGain != "" && g.MicGainValue >= 0 {
		if err := a.mixer.Set(g.MicGain, g.MicGainValue); err != nil {
			a.log.Warn("set mic gain", "control", g.MicGain, "err", err)
		}
	}

	if a.cfg().FrameTapAddr != "" || (a.cfg().LEDPreview && a.cfg().HTTPAddr != "") {
		a.startFrameTap(ctx)
	}

	a.startAmbilightFx(ctx) // before the render loop: it waits on the receiver's kicks

	stop := make(chan struct{})
	renderDone := make(chan struct{})
	go func() {
		a.renderLoop(stop)
		close(renderDone)
	}()
	for _, dev := range a.prof.Input.Devices {
		go a.inputLoop(stop, dev)
	}
	go a.statusLoop(stop)
	if a.setup != nil {
		go a.setupSignalLoop(stop)
		go a.setupWhenNoNetworks(stop)
	}
	go a.hmon.Run(stop, 10*time.Second, 2*time.Second)
	go a.telemetryLoop(stop)
	go a.powerLoop(stop)
	go a.luxLoop(stop)
	if a.cfg().LogRemote != "" {
		a.ship = a.newShipper()
		go a.ship.Run(stop)
	}
	go a.netWatchLoop(stop)
	go a.configTrialLoop(stop)
	if a.micLevelsNeeded() {
		p := a.prof.Mic
		a.room = newRoomSound(p.Rate, p.Channels, p.Voice, func() bool { return a.speaking() || a.micMuted() })
		go a.roomSoundLoop(stop)
	}
	if a.clock != nil {
		go a.clock.Run(stop)
	}
	if a.music.host != nil {
		go a.music.host.Run(stop)
		a.addMedia(maSource{a})
	}
	if b, ok := a.bluetoothControl().(*bluetooth.Manager); ok && b != nil {
		a.addMedia(&btSource{a: a, bt: b})
	}
	go a.mediaLoop(stop) // ducking and the overlap policy for the sources above (media.go)
	if a.spot != nil {
		go a.spot.Run(stop)
		unsubRaw := a.mic.SubscribeRaw(a.spot.Feed) // the mic stays open while the wake word is on
		defer unsubRaw()
	}

	var wy *wyoming.Server
	if a.cfg().WyomingPort > 0 {
		wy = &wyoming.Server{Handler: a.sat, Log: a.log}
		go func() {
			if err := wy.Serve(":" + strconv.Itoa(a.cfg().WyomingPort)); err != nil && ctx.Err() == nil {
				a.log.Error("wyoming server", "err", err)
				a.trialFailed("the Wyoming server cannot listen")
			}
		}()
	}

	<-ctx.Done()
	if a.ic != nil {
		a.ic.m.Hangup("shutdown") // tells the peer
	}
	if a.setup != nil {
		a.setup.Leave() // never leave the speaker as an access point without its daemon
	}
	a.stopVideo("shutdown")
	if b := a.bluetoothControl(); b != nil {
		b.Close()
	}
	close(stop)
	<-renderDone // no final clock frame may race with the screen blank below
	// A failed blank is only logged: an error from Run means exit 1, which the supervisor
	// counts as a crash, and this is a deliberate stop.
	if a.screen != nil {
		w, h := a.screen.Size()
		for _, step := range []struct {
			op  string
			err error
		}{
			{"blank", a.screen.Show(make([]hw.RGB, w*h))},
			{"flush", a.screen.Flush()}, // glass is one write behind
			{"close", a.screen.Close()},
		} {
			if step.err != nil {
				a.log.Warn("dot-matrix shutdown", "op", step.op, "err", step.err)
			}
		}
	}
	if wy != nil {
		wy.Close()
	}
	if a.mqtt != nil {
		a.mqtt.Disconnect()
	}
	a.player.Stop()
	a.store.flush()
	return nil
}

// restoreVolume puts back the last volume after boot. hardvold creates the Master control
// itself (with its own default), so retry briefly in case we start before it. Before the user
// ever set a volume, the board's volume_default applies (pickle boots at the amp's maximum).
func (a *App) restoreVolume() {
	v := a.store.get().Volume
	if v < 0 {
		v = a.prof.Audio.VolumeDefault
	}
	if v <= 0 {
		return
	}
	v = min(v, a.volumeCap()) // a state saved before volume_max was lowered
	for i := 0; i < 20; i++ {
		if err := a.mixer.Set(a.prof.Audio.Volume, v); err == nil {
			a.restoreBluetoothVolume()
			a.log.Info("volume restored", "master", v, "pct", a.percentFromRaw(v))
			a.publishState("volume", strconv.Itoa(a.percentFromRaw(v)))
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
	a.log.Warn("volume restore failed: no Master control")
}

// restoreBluetoothVolume removes only the board-declared Bluetooth softvol attenuation. It runs
// after the capped Master write, so Bluetooth can never briefly bypass volume_max at startup.
func (a *App) restoreBluetoothVolume() {
	g := a.prof.Audio
	if g.BluetoothVolume == "" || g.BluetoothVolumeDefault == 0 {
		return
	}
	if err := a.mixer.Set(g.BluetoothVolume, g.BluetoothVolumeDefault); err != nil {
		a.log.Warn("set Bluetooth volume", "control", g.BluetoothVolume, "err", err)
		return
	}
	a.bluetoothDuckMu.Lock()
	a.bluetoothDuckRaw = g.BluetoothVolumeDefault
	a.bluetoothDuckMu.Unlock()
	a.bluetoothVolumeReady.Store(true)
}

// Front-display transitions: a layer coming on top fades in fast, a lower one coming back slowly;
// a plain picture changing within a layer (digits, scrolling text) morphs.
const (
	frontFadeUp   = 80 * time.Millisecond
	frontFadeDown = 400 * time.Millisecond
	frontMorph    = 120 * time.Millisecond
)

// onMQTTConnect re-publishes discovery and the current state on every (re)connect.
func (a *App) onMQTTConnect() {
	a.hmon.Recheck(2 * time.Second)
	a.builder.Publish(a.mqtt)
	a.subscribe()
	a.publishAllState()
	a.publishWebInfo()
	a.voiceFlush()
	if a.vstore != nil {
		a.voiceAnnounce()
	}
}

// publishAllState publishes every state object (on connect, and at start for the web's mirror).
func (a *App) publishAllState() {
	s := a.store.get()
	a.publishState("ring", ringStateJSON(s))
	if a.ambilight != nil {
		a.publishState("ambilight", ambilightStateJSON(s))
	}
	a.publishState("display_mode", a.displayMode())
	a.publishState("display_message", s.Message)
	a.publishState("ring_animation", animOff)
	a.publishState("expression", animOff)
	a.publishState("display_caps", a.displayCaps())
	a.publishVersion()
	a.publishAmbilightFx()
	a.publishState("follow_up", s.FollowUp)
	a.publishState("text_duration", strconv.Itoa(s.TextSecs))
	a.publishState("animation_duration", strconv.Itoa(s.AnimSecs))
	a.publishBrightness()
	a.publishState("health", a.hmon.State().String())
	a.publishState("pipeline_ok", onOff(a.hmon.State() == health.Online))
	if pct, err := a.volumePct(); err == nil {
		a.publishState("volume", strconv.Itoa(pct))
	}
	a.publishMicMute()
	if a.vid != nil {
		a.publishState("voice_ignore_guests", onOff(s.VoiceIgnoreGuests))
	}
	if a.alertsOn() {
		a.publishState("alerts_mode", a.alertsMode())
		a.publishAlerts()
	}
	a.publishState("notify_mode", a.notifyMode())
}

// telemetryLoop publishes the uptime, and the light level when it moved enough (luxGate).
func (a *App) telemetryLoop(stop <-chan struct{}) {
	t := time.NewTicker(telemetryEvery)
	defer t.Stop()
	var lux luxGate
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			a.publishState("uptime", strconv.Itoa(int(time.Since(a.start).Seconds())))
			if a.luxPath != "" {
				if b := a.luxSmooth.Load(); a.luxKnown.Load() && lux.due(b, time.Now()) {
					a.publishState("lux", strconv.FormatFloat(b, 'f', 2, 64))
					a.publishState("lux_attr", a.luxAttrs())
				}
			}
		}
	}
}

func (a *App) onHealthChange(s health.State) {
	a.log.Info("health", "state", s) // the ring indication follows in statusLoop
	a.publishState("health", s.String())
	a.publishState("pipeline_ok", onOff(s == health.Online))
}

func (a *App) onPlayState(playing bool) {
	a.playing.Store(playing)
	st := "idle"
	if playing {
		st = "playing"
	}
	a.publishState("speaker", st) // with no broker too: the web app reads the mirror
}

// parseProbe parses a probes entry, "name=host:port@role"; role in broker|pipeline|lan (default
// lan), name defaulting to the address.
func parseProbe(s string) (name, addr string, role health.Role) {
	role = health.RoleLAN
	if n, rest, ok := strings.Cut(s, "="); ok {
		name, s = n, rest
	}
	if rest, r, ok := strings.Cut(s, "@"); ok {
		s = rest
		switch r {
		case "broker":
			role = health.RoleBroker
		case "pipeline":
			role = health.RolePipeline
		}
	}
	addr = s
	if name == "" {
		name = addr
	}
	return
}

func onOff(b bool) string {
	if b {
		return "ON"
	}
	return "OFF"
}

// publishVersion: the daemon's version as the Version sensor, the helpers' and the board as its
// attributes.
func (a *App) publishVersion() {
	info := map[string]string{"yastationd": version.Version, "board": a.prof.Name}
	if v, ok := a.music.version.Load().(string); ok {
		info["sendspin_host"] = v
	}
	b, _ := json.Marshal(info)
	a.publishState("version_info", string(b))
	a.publishState("version", version.Version)
}
