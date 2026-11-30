package app

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/ambifx"
	"github.com/celebeing/yastationd/yastationd/internal/ddp"
	"github.com/celebeing/yastationd/yastationd/internal/hw"
)

// Effects on the rear ambilight (docs/ambilight-stream.md): frames streamed over DDP (LedFx,
// WLED tools, xLights) take the strip over while they keep coming, exactly as sent (whoever
// streams wants that; ddp_port = 0 turns the receiver off), and the strip goes back to its HA
// light state when they stop. Without a stream, the music effects (package ambifx) draw it
// while music plays: the "Ambilight effects" switch, effect and brightness are runtime settings
// (persisted, HA, the web app).

// fxStale: without a new frame this long the stream is over and the light state is back.
const fxStale = 2500 * time.Millisecond

type ambilightFx struct {
	mu    sync.Mutex
	frame []hw.RGBW
	at    time.Time
	kick  chan struct{} // a new frame: the render loop shows it now, not on its next tick

	music     ambifx.Effect // the music effect in use (package ambifx), nil = none
	musicName string
}

// ambilightTick: the strip's render rate (its effects move; an unchanged frame costs nothing).
const ambilightTick = 25 * time.Millisecond

// musicEffect returns the selected music effect, made anew when the selection changed.
func (sl *stripLight) musicEffect() ambifx.Effect {
	name := sl.state().AmbilightFxEffect
	sl.fx.mu.Lock()
	defer sl.fx.mu.Unlock()
	if name != sl.fx.musicName {
		sl.fx.musicName, sl.fx.music = name, ambifx.New(name)
	}
	return sl.fx.music
}

func (sl *stripLight) feed(bands []float64, now time.Time) {
	if !sl.fxOn() || !sl.state().AmbilightFx {
		return
	}
	if fx := sl.musicEffect(); fx != nil {
		fx.Feed(bands, now, sl.dev.Pixels())
	}
}

// fxOn: this speaker takes effects (a strip, a DDP port).
func (sl *stripLight) fxOn() bool { return sl.dev != nil && sl.cfg().DDPPort > 0 }

func (sl *stripLight) startFx(ctx context.Context) {
	if !sl.fxOn() {
		return
	}
	sl.fx.kick = make(chan struct{}, 1)
	go func() {
		err := ddp.Listen(ctx, ddp.Addr(sl.cfg().DDPPort), sl.dev.Pixels(), sl.log, sl.onDDPFrame)
		if err != nil {
			sl.log.Warn("ddp: receiver stopped", "err", err)
		}
	}()
}

func (sl *stripLight) onDDPFrame(f ddp.Frame) {
	n := sl.dev.Pixels()
	px := make([]hw.RGBW, n)
	for i := 0; i < n && (i+1)*f.Channels <= len(f.Data); i++ {
		d := f.Data[i*f.Channels:]
		px[i] = hw.RGBW{R: d[0], G: d[1], B: d[2]}
		if f.Channels == 4 {
			px[i].W = d[3]
		}
	}
	sl.fx.mu.Lock()
	fresh := sl.fx.at.IsZero() || time.Since(sl.fx.at) > fxStale
	sl.fx.frame, sl.fx.at = px, time.Now()
	sl.fx.mu.Unlock()
	if fresh {
		sl.log.Info("ambilight: stream started")
	}
	select {
	case sl.fx.kick <- struct{}{}:
	default:
	}
}

// shown is what the strip shows at now: a warning light on the ring (stripfollow.go), else a fresh DDP frame as sent (a sender takes the
// strip over: no switch, no brightness of ours), else the music effect at the effects'
// brightness while music plays and effects are on, else the HA light state.
func (sl *stripLight) shown(now time.Time) []hw.RGBW {
	if w := sl.followed(now, sl.dev.Pixels()); w != nil { // a warning light outshines the rest
		return w
	}
	sl.fx.mu.Lock()
	f, at := sl.fx.frame, sl.fx.at
	sl.fx.mu.Unlock()
	if f != nil && now.Sub(at) <= fxStale {
		return f
	}
	s := sl.state()
	if s.AmbilightFx && sl.fxOn() && sl.musicFresh(now) {
		if fx := sl.musicEffect(); fx != nil {
			f := fx.Frame(now, sl.dev.Pixels())
			if r := sl.colorRenderer(); r != nil {
				return calibrateFx(r, f, s.AmbilightFxBright, sl.cfg().AmbilightFxWhite)
			}
			if !sl.cfg().AmbilightFxWhite {
				foldWhite(f)
			}
			return scaleFrame(f, s.AmbilightFxBright)
		}
	}
	return sl.base()
}

// foldWhite draws the white channel as R=G=B (ambilight_fx_white off).
func foldWhite(f []hw.RGBW) {
	add := func(c, w uint8) uint8 { return uint8(min(255, int(c)+int(w))) }
	for i, c := range f {
		f[i] = hw.RGBW{R: add(c.R, c.W), G: add(c.G, c.W), B: add(c.B, c.W)}
	}
}

func scaleFrame(f []hw.RGBW, k int) []hw.RGBW {
	out := make([]hw.RGBW, len(f))
	for i, c := range f {
		out[i] = c.Scale(k)
	}
	return out
}

// show writes the strip's frame (render loop only: the single writer).
func (sl *stripLight) show(now time.Time) {
	af := sl.shown(now)
	if err := sl.dev.Show(af); err != nil {
		sl.log.Debug("ambilight show", "err", err)
	}
	sl.tap(af)
}

func (a *App) cmdAmbilightFxEffect(payload []byte) {
	name := strings.TrimSpace(string(payload))
	if ambifx.New(name) == nil && name != "none" {
		return
	}
	a.store.update(func(s *persistState) { s.AmbilightFxEffect = name })
	a.publishState("ambilight_fx_effect", name)
}
