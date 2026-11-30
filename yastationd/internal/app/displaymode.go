package app

import (
	"slices"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/display"
)

// The display modes (the Display select, the persisted persistState.Mode): "clock", the clock
// faces the screen has (display.Front.Faces: clock_date, clock_analog, clock_weather), "off",
// "message", and "video" (video.go), which is a one-off playback and never persisted.

// faceOffered: the clock face name is a display mode of this speaker: its screen draws it, and
// what the face needs besides the screen is there (the weather: an entity to show).
func (a *App) faceOffered(name string) bool {
	if a.front == nil || !slices.Contains(a.front.Faces(), name) {
		return false
	}
	if name == display.FaceWeather {
		return a.cfg().WeatherEntity != ""
	}
	return true
}

// faceFrame is the front's frame of the face mode at now (the plain clock for a mode that is not
// a face offered here).
func (a *App) faceFrame(mode string, now time.Time) display.FrontFrame {
	if !a.faceOffered(mode) {
		return a.front.Clock(now, a.loc, a.bright.drive())
	}
	var d display.FaceData
	if mode == display.FaceWeather {
		d.Weather = a.weather.current(now)
	}
	return a.front.Face(mode, now, a.loc, d, a.bright.drive())
}

// displayMode is the mode HA sees: "video" while one plays, else the persisted mode.
func (a *App) displayMode() string {
	if a.video.active() {
		return videoMode
	}
	m := a.store.get().Mode
	if slices.Contains(display.FaceNames(), m) && !a.faceOffered(m) {
		return "clock" // a state from a display that had the face; this one shows the clock
	}
	return m
}

func (a *App) publishDisplayMode() {
	a.publishState("display_mode", a.displayMode())
}

// displayModes are the Display select's options on this speaker.
func (a *App) displayModes() []string {
	m := []string{"clock"}
	if a.front != nil {
		for _, f := range a.front.Faces() {
			if a.faceOffered(f) {
				m = append(m, f)
			}
		}
	}
	m = append(m, "off", "message")
	if a.videoPossible() {
		m = append(m, videoMode)
	}
	return m
}
