package app

import (
	"encoding/json"
	"log/slog"
	"math"
	"sort"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/board"
	"github.com/celebeing/yastationd/yastationd/internal/config"
	"github.com/celebeing/yastationd/yastationd/internal/hw"
	"github.com/celebeing/yastationd/yastationd/internal/luxcal"
)

// lightSensor is the ambient light sensor as the daemon reads it: one goroutine measures
// (luxLoop), the render loop and the web API read.
type lightSensor struct {
	path  string                // the sensor's sysfs file ("" = no sensor)
	board board.LuxSpec         // the board's sensor settings and calibration
	cfg   func() *config.Config // the config in force
	log   *slog.Logger
	onLux func(lux float64) // called with every smoothed reading, in lux (the dimmer follows it)

	reading atomicFloat                    // the last reading, before the calibration
	lux     atomicFloat                    // the same smoothed and in lux, published to HA
	known   atomic.Bool                    // lux holds a reading (0 lux in the dark is one)
	unitCal atomic.Pointer[[]luxcal.Point] // this unit's calibration, set from the web app (lightcal.go); nil = the config's
	calBusy atomic.Bool                    // a calibration measurement is running
}

// dimmer is the front display's level: where the light says it should be, where it is now on
// its way there, and the backlight that carries most of it on a screen that has one.
type dimmer struct {
	want func() float64 // the level to reach, 1..255 (App.brightnessTarget)

	target    atomicFloat   // auto brightness's target (0 = no reading yet)
	shown     atomicFloat   // the level shown now, gliding to the target
	at        time.Time     // the last step of the glide; render goroutine only
	backlight *hw.Backlight // the front screen's backlight; nil = dim the frames
	blPrev    int           // the backlight of the frame written last; render goroutine only
}

// Clock auto-brightness: the light sensor is read every second; a median of the last few
// readings drops short spikes (a hand over the sensor, a passing shadow, a TV's flash), and an
// EMA in the log domain smooths what is left. The result goes through the configured curve and,
// past a little hysteresis, becomes the target. Off = the manual level from HA.
//
// The shown level glides to the target in the log domain (perceptually even: a doubling takes
// as long at the dark end as at the bright one), no faster than brightMaxRate, stepped by the
// render loop so a frame and its level match. On a screen with a backlight (orion's
// matrix.backlight) the level is mostly the backlight: frames are drawn near full scale and keep
// their half-tones, which a dimmed frame loses at the dark end (8-bit drive values collapse); the
// backlight takes the level rounded up and the frame the remaining fraction (2/3..1), so the
// level still moves smoothly.

const (
	luxEvery      = time.Second
	luxMedianN    = 5                // readings in the spike-rejecting median
	luxTau        = 10 * time.Second // EMA time constant
	luxMinReading = 0.005            // floor before log(): the sensor reads 0 in the dark
	brightDelta   = 0.08             // relative change needed to move the target (and ≥ 1 step)
	brightGlide   = time.Second      // the shown level's time constant towards the target
	// brightMaxRate caps the glide's speed (ln units per second): a big change runs at an even
	// pace for the eye, a doubling or halving per 1.5 s, however fast the target moved.
	brightMaxRate = math.Ln2 / 1.5
)

// brightnessTarget is the level the display should reach (1..255): auto from the light sensor
// when on and read, else the clock brightness. Auto spans the dimmest (auto_brightness_min, else
// the board's) to the clock brightness: the curve's darkest level maps to the first, 255 to the
// second.
func (a *App) brightnessTarget() float64 {
	s := a.store.get()
	lo := float64(a.autoMin())
	hi := math.Max(float64(s.ClockBright), lo)
	if s.ClockAuto && a.light.path != "" {
		if v := a.bright.target.Load(); v > 0 {
			c := brightnessCurve(*a.cfg(), a.prof)
			l0 := 0.0
			if len(c) > 0 {
				l0 = float64(c[0].Level)
			}
			if l0 >= 255 {
				return hi
			}
			f := min(max((v-l0)/(255-l0), 0), 1)
			return lo + f*(hi-lo)
		}
	}
	return math.Max(float64(s.ClockBright), float64(a.prof.Matrix.MinBrightness))
}

// autoMin is the dimmest auto brightness: the config's, else the board's, at least 1.
func (a *App) autoMin() int {
	if m := a.cfg().AutoBrightnessMin; m > 0 {
		return m
	}
	return max(a.prof.Matrix.MinBrightness, 1)
}

// brightnessCurve is the auto-brightness curve: the configured one, or the default with its
// darkest point at the board's minimum.
func brightnessCurve(cfg config.Config, prof board.Profile) []config.CurvePoint {
	c := cfg.BrightnessCurve
	if cfg.Has("auto_brightness_curve") || prof.Matrix.MinBrightness <= 0 || len(c) == 0 {
		return c
	}
	c = append([]config.CurvePoint(nil), c...)
	c[0].Level = prof.Matrix.MinBrightness
	return c
}

// step moves the shown level towards the wanted one; the render loop calls it once per tick,
// before drawing.
func (d *dimmer) step(now time.Time) {
	target := math.Max(d.want(), 1)
	cur := d.shown.Load()
	if cur <= 0 || d.at.IsZero() {
		cur = target
	} else {
		dt := now.Sub(d.at)
		k := 1 - math.Exp(-float64(dt)/float64(brightGlide))
		step := (math.Log(target) - math.Log(cur)) * min(max(k, 0), 1)
		lim := brightMaxRate * dt.Seconds()
		cur = math.Exp(math.Log(cur) + min(max(step, -lim), lim))
		if math.Abs(cur-target) < 0.01 {
			cur = target
		}
	}
	d.at = now
	d.shown.Store(cur)
}

// level is the level shown now (1..255).
func (d *dimmer) level() float64 {
	if v := d.shown.Load(); v > 0 {
		return v
	}
	return math.Max(d.want(), 1)
}

// splitLevel divides a level (1..255) between a backlight (an integer, rounded up) and the
// frame's drive scale (0..255) that makes up the rest.
func splitLevel(level float64) (backlight, drive int) {
	level = min(max(level, 1), 255)
	backlight = int(math.Ceil(level - 1e-9))
	return backlight, int(math.Round(255 * level / float64(backlight)))
}

// drive is the scale every display layer draws at (0..255): the shown level, or with a
// backlight its frame part.
func (d *dimmer) drive() int {
	l := d.level()
	if d.backlight != nil {
		_, v := splitLevel(l)
		return v
	}
	return max(int(math.Round(l)), 1)
}

// light is the backlight value that goes with the frame being drawn now (0 without a backlight).
func (d *dimmer) light() int {
	if d.backlight == nil {
		return 0
	}
	b, _ := splitLevel(d.level())
	return b
}

// shownWith is called after a frame drawn for the backlight value bl was written. The screen
// shows a frame one write late: this write put the previous frame up, so its backlight goes
// with it now.
func (d *dimmer) shownWith(bl int) {
	if d.backlight == nil {
		return
	}
	if d.blPrev > 0 {
		d.backlight.Set(d.blPrev)
	}
	d.blPrev = bl
}

// follow takes what the curve says for the light now, past the hysteresis.
func (d *dimmer) follow(level float64) {
	cur := d.target.Load()
	if cur == 0 || moveBrightness(cur, level, d.backlight != nil) {
		d.target.Store(level)
	}
}

// run reads the sensor until stop.
func (l *lightSensor) run(stop <-chan struct{}) {
	if l.path == "" {
		return
	}
	if err := hw.ConfigureLux(l.path, l.board.Gain, l.board.IntegrationTime); err != nil {
		l.log.Warn("lux: configure", "err", err)
	}
	alpha := 1 - math.Exp(-float64(luxEvery)/float64(luxTau))
	var ema float64
	var recent []float64
	have := false
	t := time.NewTicker(luxEvery)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
		}
		lx, err := hw.ReadLux(l.path)
		if err != nil {
			continue
		}
		recent = append(recent, math.Log(math.Max(lx, luxMinReading)))
		if len(recent) > luxMedianN {
			recent = recent[1:]
		}
		m := median(recent)
		if !have {
			ema, have = m, true
		} else {
			ema += alpha * (m - ema)
		}
		reading := math.Exp(ema)
		if reading <= luxMinReading*1.0001 {
			reading = 0
		}
		l.reading.Store(reading)
		lux := luxcal.Lux(l.calibration(), reading) // read each time: the web app may set it
		l.lux.Store(lux)
		l.known.Store(true)
		if l.onLux != nil {
			l.onLux(lux)
		}
	}
}

// calibration: the unit's own (config, or set from the web app since) or the board's (profile).
func (l *lightSensor) calibration() []luxcal.Point {
	if c := l.unitCalibration(); c != nil {
		return c
	}
	return l.board.Calibration
}

// unitCalibration: this speaker's own calibration, nil without one.
func (l *lightSensor) unitCalibration() []luxcal.Point {
	if p := l.unitCal.Load(); p != nil {
		if len(*p) == 0 {
			return nil // removed from the web app
		}
		return *p
	}
	return l.cfg().LuxCalibration
}

// attrs are the Illuminance sensor's attributes: the smoothed raw reading (what a calibration is
// made from) and where the calibration came from.
func (l *lightSensor) attrs() string {
	src := "none"
	switch {
	case l.unitCalibration() != nil:
		src = "unit: " + luxcal.String(l.unitCalibration())
	case len(l.board.Calibration) > 0:
		src = "board: " + luxcal.String(l.board.Calibration)
	}
	b, _ := json.Marshal(map[string]any{
		"reading":     math.Round(l.reading.Load()*10000) / 10000,
		"calibration": src,
	})
	return string(b)
}

func median(v []float64) float64 {
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	if n := len(s); n%2 == 0 {
		return (s[n/2-1] + s[n/2]) / 2
	}
	return s[len(s)/2]
}

// moveBrightness: hysteresis — follow the target only once it differs enough. Levels that
// show only as whole steps (no backlight) also need a whole step; with a backlight the level is
// continuous and the small moves glide unseen.
func moveBrightness(cur, target float64, continuous bool) bool {
	d := math.Abs(target - cur)
	return d >= brightDelta*cur && (continuous || d >= 1)
}

// curveLevel interpolates the brightness for a light reading between the curve's points,
// log(level) on log(lux) — even steps for the eye between the calibrated points — clamped at
// the ends.
func curveLevel(c []config.CurvePoint, lux float64) float64 {
	if len(c) == 0 {
		return 128
	}
	if lux <= c[0].Lux {
		return float64(max(c[0].Level, 1))
	}
	for i := 1; i < len(c); i++ {
		if lux <= c[i].Lux {
			p, q := c[i-1], c[i]
			f := (math.Log(lux) - math.Log(p.Lux)) / (math.Log(q.Lux) - math.Log(p.Lux))
			lp, lq := math.Log(float64(max(p.Level, 1))), math.Log(float64(max(q.Level, 1)))
			return math.Exp(lp + f*(lq-lp))
		}
	}
	return float64(max(c[len(c)-1].Level, 1))
}

// HA: switch "Auto brightness" (ON/OFF) and number "Clock brightness" (1..255: the fixed level,
// and auto's maximum; setting it leaves auto brightness as it is). Each publishes both states.
func (a *App) cmdAutoBrightness(payload []byte) {
	on := parseOnOff(payload)
	a.store.update(func(s *persistState) { s.ClockAuto = on })
	a.publishBrightness()
}

func (a *App) cmdClockBrightness(payload []byte) {
	v, ok := parseNumber(payload, 1, 255)
	if !ok {
		return
	}
	a.store.update(func(s *persistState) { s.ClockBright = v })
	a.publishBrightness()
}

func (a *App) publishBrightness() {
	s := a.store.get()
	a.publishState("auto_brightness", onOff(s.ClockAuto))
	a.publishState("clock_brightness", strconv.Itoa(s.ClockBright))
}

// luxGate keeps the Illuminance sensor from writing a row to HA's recorder every 30 s: the
// smoothed reading is re-published when it moved by luxReportRel (and by more than the dark
// end's noise, luxReportAbs) or after roomRefresh.
type luxGate struct {
	last float64
	at   time.Time
}

const (
	luxReportRel = 0.10
	luxReportAbs = 0.02
)

func (g *luxGate) due(v float64, now time.Time) bool {
	d := math.Abs(v - g.last)
	if !g.at.IsZero() && now.Sub(g.at) < roomRefresh && (d < luxReportAbs || d < luxReportRel*g.last) {
		return false
	}
	g.last, g.at = v, now
	return true
}
