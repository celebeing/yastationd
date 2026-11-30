// Package app wires the hardware, display stacks, MQTT and health monitor into the daemon.
package app

import (
	"fmt"
	"strconv"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/display"
	"github.com/celebeing/yastationd/yastationd/internal/hw"
)

// What the surfaces show at the bottom of their stacks (the HA lights, the display mode) and the
// loop that draws the stacks onto the hardware.

// marqueeStep is the running line's time per character, scaled by marquee_speed.
func (a *App) marqueeStep() time.Duration {
	if a.cfg().MarqueeSpeed <= 0 {
		return marqueeBaseStep
	}
	return time.Duration(float64(marqueeBaseStep) / a.cfg().MarqueeSpeed)
}

// marqueeOf is text on the front display, scrolling at marquee_speed when it does not fit, at the
// display's brightness (the caller has checked there is a front display).
func (a *App) marqueeOf(text string) display.RenderFunc[display.FrontFrame] {
	return a.front.Marquee(text, a.marqueeStep(), a.brightness)
}

// matrixBase is the front display's bottom layer: the persisted display mode (clock, message,
// off), or the video while it plays.
func (a *App) matrixBase(now time.Time) display.FrontFrame {
	s := a.store.get()
	if a.front == nil {
		return display.FrontFrame{}
	}
	if f, ok := a.videoFrame(now); ok { // the video mode overrides the persisted one while it plays
		return f
	}
	if s.Mode == "off" {
		return display.FrontFrame{}
	}
	switch s.Mode {
	case "message":
		// Long messages scroll; keep the marquee's phase across frames until the text changes.
		// (marquee_speed is a runtime key: a new speed starts the line over too.)
		if step := a.marqueeStep(); s.Message != a.marqueeText || step != a.marqueeAt || a.marquee == nil {
			a.marqueeText, a.marqueeAt, a.marquee = s.Message, step, a.front.Marquee(s.Message, step, a.brightness)
		}
		f, _ := a.marquee(now, display.FrontFrame{})
		return f
	default:
		// Until the first sync the time is nonsense (a stale or zero clock): no digits, only a
		// blinking colon. The digits appear once the time is confirmed — or at once on a board
		// whose RTC kept the time, unless it plainly did not.
		if a.clock != nil && !a.clock.Synced() && !a.rtcTimeTrusted(now) {
			return a.front.Unsynced(now, a.brightness())
		}
		if a.musicLevelsWanted() {
			if bands := a.musicBands(now); bands != nil { // music plays: the spectrum under the clock
				return a.front.ClockLevels(now, a.loc, bands, a.brightness())
			}
		}
		return a.faceFrame(s.Mode, now)
	}
}

// ringBase is the ring's bottom layer: the HA light, solid or with its effect.
func (a *App) ringBase(now time.Time) display.RingFrame {
	n := a.ring.Pixels() // the base fixes the frame size every layer above works with
	s := a.store.get()
	if !s.RingOn {
		a.unfollowRing(followBaseSlot)
		a.baseFxKey = ""
		return display.Blank(n)
	}
	c := s.RingRGB.Scale(s.RingBright)
	// Animated effects keep their phase across frames: rebuild only when the selection changes.
	key := s.RingEffect + "/" + c.Hex() + "/" + strconv.Itoa(s.RingBright)
	if key != a.baseFxKey {
		a.baseFxKey, a.baseFx = key, baseEffect(s.RingEffect, c, s.RingBright)
		if stripFollows(s.RingEffect) {
			a.followRing(followBaseSlot, a.baseFx)
		} else {
			a.unfollowRing(followBaseSlot)
		}
	}
	if a.baseFx != nil {
		f, _ := a.baseFx(now, display.Blank(n))
		return f
	}
	return display.Solid(n, c)
}

// ambilightBase is the ambilight's HA light as a frame (render goroutine only).
func (a *App) ambilightBase() []hw.RGBW {
	s := a.store.get()
	r := a.ambilightRenderer()
	key := ambilightVisual{On: s.AmbilightOn, Mode: s.AmbilightMode, Hue: s.AmbilightHue,
		Sat: s.AmbilightSat, Kelvin: s.AmbilightKelvin, Brightness: s.AmbilightBright, Renderer: r}
	if a.ambilightFrameKnown && key == a.ambilightFrameKey {
		return a.ambilightFrame
	}
	a.ambilightFrameKnown = true
	a.ambilightFrameKey = key
	a.ambilightFrame = make([]hw.RGBW, a.ambilight.Pixels())
	if key.On {
		color := ambilightDrive(r, s)
		for i := range a.ambilightFrame {
			a.ambilightFrame[i] = color
		}
	}
	return a.ambilightFrame
}

// renderLoop drives every light and display from the layer stacks, each on its own tick, until
// stop.
func (a *App) renderLoop(stop <-chan struct{}) {
	t := time.NewTicker(frameInterval)
	defer t.Stop()
	var screenTick <-chan time.Time // nil (never fires) without a pixel screen
	if a.screen != nil && a.front != nil {
		st := time.NewTicker(screenInterval)
		defer st.Stop()
		screenTick = st.C
	}
	var ambiTick <-chan time.Time // the ambilight on its own, faster tick (its effects move)
	if a.ambilight != nil {
		at := time.NewTicker(ambilightTick)
		defer at.Stop()
		ambiTick = at.C
	}
	fade := display.Fader{Up: frontFadeUp, Down: frontFadeDown}                             // pixel screens
	smooth := display.Seg7Smoother{Up: frontFadeUp, Down: frontFadeDown, Morph: frontMorph} // seg7
	for {
		select {
		case <-stop:
			return
		case <-a.fx.kick: // a streamed frame: at the sender's rate, not the loop's 15 Hz
			a.showAmbilight(time.Now())
		case now := <-ambiTick:
			a.showAmbilight(now)
		case now := <-screenTick:
			a.stepBrightness(now)
			if err := a.showScreen(a.matrixStack.Frame(now), fade.Level(now, a.matrixStack.Top())); err != nil {
				a.log.Debug("matrix show", "err", err)
			}
		case now := <-t.C:
			if screenTick == nil {
				a.stepBrightness(now)
			}
			rf := a.ringStack.Frame(now)
			if err := a.ring.Show(rf); err != nil {
				a.log.Debug("ring show", "err", err)
			}
			a.tap.Ring(rf)
			if a.outer != nil {
				of := a.outerStack.Frame(now)
				if err := a.outer.Show(of); err != nil {
					a.log.Debug("outer ring show", "err", err)
				}
				a.tap.Outer(of)
			}

			if a.front == nil || a.screen != nil {
				continue
			}
			frame := smooth.Frame(now, a.matrixStack.Frame(now).Seg, a.matrixStack.Top())
			if err := a.matrix.Show(frame); err != nil {
				a.log.Debug("matrix show", "err", err)
			}
			a.tap.Seg7(frame)
		}
	}
}

// showScreen draws a front frame on the pixel screen, k (0..1) being the fade-in level.
func (a *App) showScreen(frame display.FrontFrame, k float64) error {
	w, h := a.screen.Size()
	px := display.ScreenPixels(frame, w, h, k)
	if px == nil {
		return fmt.Errorf("dot-matrix %dx%d is too small for display font", w, h)
	}
	bl := 0
	if a.backlight != nil {
		bl = a.backlightFor()
	}
	a.tap.Screen(display.ScalePixels(px, bl))
	err := a.screen.Show(px)
	if a.backlight != nil {
		// The screen shows a frame one write late: this write put the previous frame up, so its
		// backlight goes with it now.
		if a.blPrev > 0 {
			a.backlight.Set(a.blPrev)
		}
		a.blPrev = bl
	}
	return err
}
