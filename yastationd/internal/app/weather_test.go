package app

import (
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/config"
	"github.com/celebeing/yastationd/yastationd/internal/display"
	"github.com/celebeing/yastationd/yastationd/internal/esphome"
)

func weatherApp(t *testing.T, entity, tempEntity string) *App {
	t.Helper()
	a := &App{front: display.PixelFront{W: 21, H: 12}, log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		store: newStateStore("", defaultState(128, 128, 128, false))}
	cfg := config.Default()
	cfg.WeatherEntity, cfg.WeatherTempEntity = entity, tempEntity
	a.conf.Store(&cfg)
	return a
}

// A weather entity: its state is the condition, its temperature attribute the temperature; a
// temperature entity replaces the latter; a sensor alone gives the temperature.
func TestWeatherSubscriptions(t *testing.T) {
	for _, tc := range []struct {
		entity, temp string
		want         []esphome.HAState
	}{
		{"weather.home", "", []esphome.HAState{{Entity: "weather.home"}, {Entity: "weather.home", Attribute: "temperature"}}},
		{"weather.home", "sensor.outdoor", []esphome.HAState{{Entity: "weather.home"}, {Entity: "sensor.outdoor"}}},
		{"sensor.outdoor", "", []esphome.HAState{{Entity: "sensor.outdoor"}}},
	} {
		if _, _, got := weatherStates(tc.entity, tc.temp); !slices.Equal(got, tc.want) {
			t.Errorf("%s + %q: %v, want %v", tc.entity, tc.temp, got, tc.want)
		}
	}
}

func TestWeatherFromHA(t *testing.T) {
	a := weatherApp(t, "weather.home", "")
	h := a.weatherComponent()
	now := time.Now()
	if w := a.currentWeather(now); w.Known {
		t.Fatalf("weather before HA came: %+v", w)
	}
	h.OnLink(true)
	h.OnState(esphome.HAState{Entity: "weather.home"}, "Snowy")
	h.OnState(esphome.HAState{Entity: "weather.home", Attribute: "temperature"}, "-8.5")
	if w := a.currentWeather(now); !w.Known || w.Condition != "snowy" || w.Temp != -8.5 {
		t.Fatalf("weather: %+v", w)
	}
	h.OnState(esphome.HAState{Entity: "weather.home", Attribute: "temperature"}, "unavailable")
	if w := a.currentWeather(now); w.Known {
		t.Fatalf("an unavailable temperature still shown: %+v", w)
	}
	h.OnState(esphome.HAState{Entity: "weather.home", Attribute: "temperature"}, "-9")
	h.OnLink(false) // HA gone: the last weather stays a while, then goes
	if w := a.currentWeather(time.Now().Add(time.Hour)); !w.Known {
		t.Fatal("the weather went at once with HA")
	}
	if w := a.currentWeather(time.Now().Add(weatherMaxAge + time.Minute)); w.Known {
		t.Fatalf("stale weather still shown: %+v", w)
	}
}

// clock_weather is offered only on a screen that draws it, with a weather entity set.
func TestClockWeatherOffered(t *testing.T) {
	a := weatherApp(t, "", "")
	a.store.update(func(s *persistState) { s.Mode = "clock_weather" })
	if slices.Contains(a.displayModes(), "clock_weather") || a.displayMode() != "clock" || a.weatherComponent() != nil {
		t.Fatal("clock_weather offered without a weather entity")
	}
	a.cfg().WeatherEntity = "weather.home"
	if !slices.Contains(a.displayModes(), "clock_weather") || a.displayMode() != "clock_weather" {
		t.Fatal("clock_weather not offered with an entity on orion's screen")
	}
	a.front = display.Seg7Front{}
	if slices.Contains(a.displayModes(), "clock_weather") || a.displayMode() != "clock" || a.weatherComponent() != nil {
		t.Fatal("seg7 offers clock_weather")
	}
}
