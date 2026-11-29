package display

import (
	"encoding/json"
	"os"
	"testing"
	"time"
)

// TestWeatherSheet dumps the clock_weather face for every condition (YASTATIOND_WEATHER_SHEET=<file>):
// a few seconds of frames each, the screen's drive values, for a preview painter.
func TestWeatherSheet(t *testing.T) {
	out := os.Getenv("YASTATIOND_WEATHER_SHEET")
	if out == "" {
		t.Skip("YASTATIOND_WEATHER_SHEET not set")
	}
	type shot struct {
		Name   string   `json:"name"`
		Frames [][]byte `json:"frames"`
	}
	var shots []shot
	conds := []string{"sunny", "clear-night", "partlycloudy", "cloudy", "fog", "windy", "exceptional",
		"rainy", "pouring", "snowy", "snowy-rainy", "hail", "lightning", "lightning-rainy"}
	temps := []float64{21, -3, 12, 7, 0, 9, 40, 5, 14, -12, 1, 3, 22, 19}
	base := time.Date(2026, 11, 29, 12, 47, 5, 0, time.UTC)
	for i, cond := range conds {
		s := shot{Name: cond}
		for f := 0; f < 50; f++ {
			now := base.Add(time.Duration(f) * 60 * time.Millisecond)
			c := newCanvas(21, 12)
			clockWeatherFace(Weather{Condition: cond, Temp: temps[i], Known: true}, now)(c, now)
			px := c.pixels(2.2, 255)
			b := make([]byte, 0, len(px)*3)
			for _, p := range px {
				b = append(b, p.R, p.G, p.B)
			}
			s.Frames = append(s.Frames, b)
		}
		shots = append(shots, s)
	}
	data, _ := json.Marshal(shots)
	if err := os.WriteFile(out, data, 0o644); err != nil {
		t.Fatal(err)
	}
}
