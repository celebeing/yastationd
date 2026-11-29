package app

import (
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/celebeing/yastationd/yastationd/internal/display"
	"github.com/celebeing/yastationd/yastationd/internal/esphome"
)

// The weather for the clock_weather display mode: Home Assistant pushes the entities named in
// weather_entity (and weather_temperature_entity) to the speaker over the ESPHome API, at once
// when it connects and again on every change (esphome.HAStates). docs/display-expressions.md,
// "The clock with the weather"; setting it up: docs/guides/weather-on-display.md.

// weatherMaxAge: after Home Assistant's connection is lost, the last weather stays this long,
// then the face shows none (no stale sky after HA has been down for hours).
const weatherMaxAge = 3 * time.Hour

type weatherState struct {
	mu        sync.Mutex
	condition string // the weather entity's state; "" for a sensor
	temp      string // HA's text of the temperature
	linked    bool   // HA is connected and subscribed
	lost      time.Time
}

// weatherOn: the speaker shows weather (an entity is set and the screen draws the face).
func (a *App) weatherOn() bool {
	return a.cfg().WeatherEntity != "" && a.front != nil && a.front.HasClockWeather()
}

// weatherStates are the subscriptions: a weather entity's state (the condition) and its
// temperature attribute, or a sensor's state; a temperature entity's state replaces the latter.
func weatherStates(entity, tempEntity string) (cond, temp esphome.HAState, subs []esphome.HAState) {
	if strings.HasPrefix(entity, "weather.") {
		cond = esphome.HAState{Entity: entity}
		temp = esphome.HAState{Entity: entity, Attribute: "temperature"}
		subs = append(subs, cond)
	} else {
		temp = esphome.HAState{Entity: entity}
	}
	if tempEntity != "" {
		temp = esphome.HAState{Entity: tempEntity}
	}
	return cond, temp, append(subs, temp)
}

// weatherComponent is the ESPHome API's part for the weather (nil when off).
func (a *App) weatherComponent() *esphome.HAStates {
	if !a.weatherOn() {
		return nil
	}
	c := a.cfg()
	cond, temp, subs := weatherStates(c.WeatherEntity, c.WeatherTempEntity)
	return &esphome.HAStates{States: subs, Log: a.log,
		OnState: func(s esphome.HAState, v string) {
			a.weather.mu.Lock()
			switch s {
			case cond:
				a.weather.condition = strings.ToLower(strings.TrimSpace(v))
			case temp:
				a.weather.temp = strings.TrimSpace(v)
			}
			nowCond, nowTemp := a.weather.condition, a.weather.temp
			a.weather.mu.Unlock()
			// HA sends only changes: a line per change of the weather, a few an hour at most
			a.log.Info("weather", "condition", nowCond, "temperature", nowTemp)
		},
		OnLink: func(up bool) {
			a.weather.mu.Lock()
			a.weather.linked = up
			if !up {
				a.weather.lost = time.Now()
			}
			a.weather.mu.Unlock()
		},
	}
}

// currentWeather is the weather to show at now: none without a temperature (not yet, HA's
// "unavailable"), or when HA has been gone longer than weatherMaxAge.
func (a *App) currentWeather(now time.Time) display.Weather {
	a.weather.mu.Lock()
	defer a.weather.mu.Unlock()
	if !a.weather.linked && (a.weather.lost.IsZero() || now.Sub(a.weather.lost) > weatherMaxAge) {
		return display.Weather{}
	}
	t, err := strconv.ParseFloat(a.weather.temp, 64)
	if err != nil {
		return display.Weather{}
	}
	return display.Weather{Condition: a.weather.condition, Temp: t, Known: true}
}
