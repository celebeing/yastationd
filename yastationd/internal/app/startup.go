package app

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"os/exec"
	"sort"
	"strings"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/board"
	"github.com/celebeing/yastationd/yastationd/internal/config"
	"github.com/celebeing/yastationd/yastationd/internal/display"
	"github.com/celebeing/yastationd/yastationd/internal/frametap"
	"github.com/celebeing/yastationd/yastationd/internal/health"
	"github.com/celebeing/yastationd/yastationd/internal/hw"
	"github.com/celebeing/yastationd/yastationd/internal/mqtt"
	"github.com/celebeing/yastationd/yastationd/internal/timesync"
	"github.com/celebeing/yastationd/yastationd/internal/version"
)

// Making the App: the board's hardware opened, the state loaded, the parts wired together.

func New(cfg config.Config, log *slog.Logger) (*App, error) {
	prof, err := resolveBoard(cfg)
	if err != nil {
		return nil, err
	}
	log.Info("board", "profile", prof.Name, "model", prof.Model)
	if cfg.SysRoot == "" {
		stopVendorLeftovers(prof.Platform.StopInitd, log)
	}
	var ring *hw.Ring
	if prof.Ring.Kind == "sysfs-rgb" {
		if ring, err = hw.NewRing(cfg.SysRoot, prof.Ring.Pixels, prof.Ring.LED, prof.Ring.Colors); err != nil {
			return nil, err
		}
	}
	var outer *hw.Ring
	if prof.Outer.Kind == "sysfs-rgb" {
		if outer, err = hw.NewRing(cfg.SysRoot, prof.Outer.Pixels, prof.Outer.LED, prof.Outer.Colors); err != nil {
			return nil, err
		}
	}
	var ambilight *hw.Ambilight
	if p := prof.Ambilight; p.Kind == "sysfs-rgbw" {
		if ambilight, err = hw.NewAmbilight(cfg.SysRoot, p.Pixels, p.LED, p.Colors, p.Dies); err != nil {
			return nil, err
		}
		if p.FB != "" {
			format := p.FBFormat
			if format == "" {
				format = "rgb48"
			}
			err := ambilight.UseFB(cfg.SysRoot, p.FB, format, p.FBCompatible)
			if err != nil && format != "rgb48" {
				log.Warn("ambilight: framebuffer with white unavailable, trying rgb48", "err", err)
				format = "rgb48"
				err = ambilight.UseFB(cfg.SysRoot, p.FB, format, "")
			}
			if err != nil {
				log.Warn("ambilight: framebuffer unavailable, all channels on sysfs", "err", err)
			} else {
				log.Info("ambilight: framebuffer", "format", format)
			}
		}
	}
	var matrix *hw.Matrix
	var screen *hw.DotMatrix
	switch m := prof.Matrix; m.Kind {
	case "seg7":
		matrix = hw.NewMatrix(cfg.SysRoot, m.Segment, m.Colon, m.Dot, m.Degree)
	case "dotmatrix-fb":
		if screen, err = openScreen(cfg, prof); err != nil {
			return nil, err
		}
		w, h := screen.Size()
		if !display.Seg7Fits(w, h) {
			screen.Close()
			return nil, fmt.Errorf("board %s: dot-matrix %dx%d is too small for clock renderer", prof.Name, w, h)
		}
	}
	a := &App{
		prof:   prof,
		log:    log,
		loc:    cfg.Location(),
		start:  time.Now(),
		ring:   ring,
		outer:  outer,
		matrix: matrix,
		screen: screen,
		mixer:  hw.NewMixer(prof.Audio.Card),
		topics: mqtt.NewTopics(cfg.TopicPrefix, cfg.DiscoveryPrefix, cfg.DeviceID),
		store:  newStateStore(cfg.Path(cfg.StateFile), initialState(cfg, prof)),
	}
	a.conf.Store(&cfg)
	a.strip.dev = ambilight
	if screen != nil && prof.Matrix.Backlight != "" {
		a.bright.backlight = hw.NewBacklight(cfg.Path(prof.Matrix.Backlight))
	}
	a.wire()
	a.light.path = cfg.LuxPath
	if a.light.path == "" {
		a.light.path = hw.FindLux(cfg.SysRoot, prof.Lux.IIOPrefix)
	}
	a.pdDir = hw.FindPD(cfg.SysRoot, prof.Power.PD)
	a.player = &hw.Player{Device: prof.Audio.Playback, OnState: a.onPlayState,
		OnExit: func(err error, stderr string) {
			if err != nil || strings.TrimSpace(stderr) != "" {
				log.Warn("aplay exited", "err", err, "stderr", strings.TrimSpace(stderr))
			}
		}}
	a.mic = &hw.Mic{Device: prof.Mic.Device, Channels: prof.Mic.Channels, Rate: prof.Mic.Rate,
		Channel: prof.Mic.Voice, Log: log}
	a.sat = &satellite{a: a}
	a.front = a.newFront()
	a.spot = a.newSpotter()
	a.vid = a.newVoiceID()
	a.vstore = a.newVoiceStore()
	a.music.host = a.newMusic()
	a.setup = a.newWifiSetup()
	a.ic = a.newIntercom()

	if cfg.TimeSync {
		a.clock = &timesync.Syncer{Servers: cfg.NTPServers, ChronyConf: cfg.Path(cfg.ChronyConf),
			Root: cfg.SysRoot, Log: log}
	}

	a.stage.ring = display.NewStack(a.ringBase)
	if a.outer != nil {
		a.stage.outer = display.NewStack(func(time.Time) display.RingFrame { return display.Blank(a.outer.Pixels()) })
	}
	a.stage.front = display.NewStack(a.matrixBase)
	a.packs.load()
	a.foldOldMoments()
	return a, nil
}

// startFrameTap serves the LED preview stream (internal/frametap) until ctx ends.
func (a *App) startFrameTap(ctx context.Context) {
	cmds := a.commands()
	info := frametap.Info{
		Device: a.cfg().DeviceID, Name: a.cfg().DeviceName, Board: a.prof.Name, Model: a.prof.Model,
		Version: version.Version, Expressions: a.expressionOptions(), RingEffects: ringEffects,
	}
	if a.ring != nil {
		info.Ring = a.ring.Pixels()
	}
	if a.outer != nil {
		info.Outer = a.outer.Pixels()
	}
	if a.strip.dev != nil {
		info.Ambilight = a.strip.dev.Pixels()
	}
	if a.screen != nil {
		info.Screen[0], info.Screen[1] = a.screen.Size()
	}
	if a.front != nil {
		info.Patterns = a.front.Anims()
		if a.screen == nil && a.matrix != nil {
			colon, dot, degree := a.matrix.Elements()
			info.Seg7 = &frametap.Seg7{Digits: hw.Digits, Colon: colon, Dot: dot, Degree: degree}
		}
	}
	for name := range cmds {
		info.Commands = append(info.Commands, name)
	}
	sort.Strings(info.Commands)
	a.tap = frametap.New(info, func(name string, payload []byte) bool {
		fn, ok := cmds[name]
		if ok {
			fn(payload)
		}
		return ok
	}, a.log)
	a.tap.Start(ctx)
	if a.cfg().FrameTapAddr != "" { // its own listener, no login (the host simulator, old configs)
		go func() {
			if err := a.tap.Serve(ctx, a.cfg().FrameTapAddr); err != nil {
				a.log.Warn("frame tap", "err", err)
			}
		}()
	}
}

// openScreen opens the board's dot-matrix framebuffer, or a virtual one for matrix.dev =
// "virtual:WxH" (the host simulator, cmd/ledsim).
func openScreen(cfg config.Config, prof board.Profile) (*hw.DotMatrix, error) {
	dev := prof.Matrix.Dev
	var w, h int
	if _, err := fmt.Sscanf(dev, "virtual:%dx%d", &w, &h); err == nil && w > 0 && h > 0 {
		return hw.NewVirtualDotMatrix(w, h), nil
	}
	if dev == "" {
		dev = hw.FindDotMatrix(cfg.SysRoot)
	} else if cfg.SysRoot != "" {
		dev = cfg.SysRoot + dev
	}
	if dev == "" {
		return nil, fmt.Errorf("board %s: dot-matrix framebuffer not found", prof.Name)
	}
	return hw.OpenDotMatrix(dev)
}

// stopVendorLeftovers runs the vendor's own "stop" of each init.d script in the board's
// platform.stop_initd, before the daemon takes over the LEDs and the screen.
func stopVendorLeftovers(names []string, log *slog.Logger) {
	for _, n := range names {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		out, err := exec.CommandContext(ctx, "/etc/init.d/"+n, "stop").CombinedOutput()
		cancel()
		log.Info("vendor leftover stopped", "initd", n, "err", err, "out", strings.TrimSpace(string(out)))
	}
}

// wire hands each subsystem what it needs of the speaker: functions and small interfaces, never
// the App itself (docs/code-structure.md). The one place it is done, for a real start and for the
// tests' App alike; a.log, a.prof and a.store are set before it.
func (a *App) wire() {
	a.bright.want = a.brightnessTarget
	a.light.board, a.light.cfg, a.light.log = a.prof.Lux, a.cfg, a.log
	a.light.onLux = func(lux float64) { // the curve may change live
		a.bright.follow(curveLevel(brightnessCurve(*a.cfg(), a.prof), math.Max(lux, 1e-6)))
	}
	a.packs.root, a.packs.kind = func() string { return a.cfwFile(packsDir) }, a.packDisplay
	a.packs.log, a.packs.changed = a.log, a.refreshPackAnims
	a.shared.host, a.shared.cfg, a.shared.log, a.shared.states, a.shared.file = a, a.cfg, a.log, &a.states, a.cfwFile
	a.shared.topics = func() mqtt.Topics { return a.topics }
	a.shared.broker = func() publisher {
		if a.mqtt == nil || !a.mqtt.Connected() {
			return nil
		}
		return a.mqtt
	}
	a.shared.subTopic = func(filter string, fn func(string, []byte)) { a.mqtt.SubscribeTopic(filter, fn) }
	a.settings.host, a.settings.conf, a.settings.cfg, a.settings.log = a, &a.conf, a.cfg, a.log
	a.settings.health = func() health.State { return a.hmon.State() }
	a.settings.marker, a.settings.share, a.settings.accepted = a.trialMarker, a.shared.shareSettings, a.shared.accepted
	a.shared.applyKeys = a.settings.applyKeys
	a.alerts.host, a.alerts.cfg, a.alerts.log, a.alerts.endShow = a, a.cfg, a.log, a.shows.endShow
	a.music.speaker, a.music.log, a.music.feedFx = a, a.log, a.strip.feed
	a.shows.lib.front, a.shows.lib.hasRing = func() display.Front { return a.front }, func() bool { return a.ring != nil }
	a.shows.lib.soundDirs, a.shows.lib.packAnim = a.soundDirs, a.packAnim
	a.shows.theme.lib, a.shows.theme.packs, a.shows.theme.stack, a.shows.theme.kind = &a.shows.lib, &a.packs, a.themeStack, a.packDisplay
	a.shows.theme.board = func() map[string][]string { return a.prof.Moments }
	a.shows.host, a.shows.stage, a.shows.drive, a.shows.log = a, &a.stage, a.bright.drive, a.log
	a.shows.lib.scenarioDir = func() string { return a.cfg().Path(a.cfg().ScenariosDir) }
	a.web.cfg, a.web.log, a.web.prof, a.web.file = a.cfg, a.log, &a.prof, a.cfwFile
	a.web.topics = func() mqtt.Topics { return a.topics }
	a.web.publish, a.web.edit = a.publish, a.settings.edit
	a.strip.cfg, a.strip.log, a.strip.spec = a.cfg, a.log, a.prof.Ambilight
	a.strip.state = func() persistState { return a.store.get() }
	a.strip.followed, a.strip.musicFresh = a.followedStrip, a.music.levelsFresh
	a.strip.tap = func(px []hw.RGBW) { a.tap.Ambilight(px) }
	a.alerts.store = func() *stateStore { return a.store }
	a.volume.soft.cfg, a.volume.soft.log = a.cfg, a.log
	a.volume.soft.levels = softLevels(func() *roomSound { return a.room }, a.splOffset)
	a.volume.soft.over = func() float64 { // Master as last set (the state), not a mixer read
		st := a.store.get()
		if st.Volume < 0 {
			return 0
		}
		return a.prof.Audio.DBBetween(a.volScale().raw(st.QuietLevel), st.Volume)
	}
	a.alerts.sub = func(topic string, fn func([]byte)) { a.mqtt.Subscribe(topic, fn) }
}
