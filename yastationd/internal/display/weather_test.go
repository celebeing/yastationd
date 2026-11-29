package display

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// The layout: the time on rows 0..4, row 5 dark, the icon on the left from row 6, the
// temperature right-aligned with its degree (dropped for a two-digit frost).
func TestClockWeatherFace(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 47, 30, 0, time.UTC)
	draw := func(w Weather) []string {
		c := newCanvas(21, 12)
		clockWeatherFace(w, now)(c, now)
		return levels(c)
	}
	got := draw(Weather{Condition: "cloudy", Temp: 7, Known: true})
	want := []string{
		"...#..###...#.#.###..",
		"..##....#.#.#.#...#..",
		"...#..###...###...#..",
		"...#..#...#...#..#...",
		"..###.###.....#..#...",
		".....................",
		".....................",
		"....###........###.##",
		".##.####.........#.##",
		"########.........#...",
		".######.........#....",
		"................#....",
	}
	if !slices.Equal(got, want) {
		t.Errorf("cloudy, 7°:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if row := draw(Weather{Condition: "snowy", Temp: -15, Known: true})[9]; !strings.HasSuffix(row, "##..#..###") {
		t.Errorf("-15 should end at the right edge without the degree: %q", row)
	}
	if got := tempText(-0.4, 21); got != "0o" {
		t.Errorf("-0.4 drawn as %q", got)
	}
	// no weather: dim dashes, nothing at full level below the time
	for _, row := range draw(Weather{})[5:] {
		if strings.Contains(row, "#") {
			t.Fatalf("no weather drew at full level: %q", row)
		}
	}
	// a condition without a picture: the temperature alone, centred
	if row := draw(Weather{Condition: "smoke", Temp: 3, Known: true})[7]; row != ".......###.##........" {
		t.Errorf("an unknown condition is not centred: %q", row)
	}
}

// Every condition draws something inside the icon box, and nothing over the time.
func TestWeatherIconsStayInTheBox(t *testing.T) {
	for cond := range knownConditions {
		for ms := 0; ms < 3000; ms += 40 {
			c := newCanvas(21, 12)
			weatherIcon(c, cond, 0, weatherTop, time.UnixMilli(int64(ms)))
			lit := false
			for y := 0; y < c.h; y++ {
				for x := 0; x < c.w; x++ {
					if c.v[y*c.w+x] == 0 {
						continue
					}
					lit = true
					if y < weatherTop || x >= iconW {
						t.Fatalf("%s at %d ms: a pixel outside the box at (%d, %d)", cond, ms, x, y)
					}
				}
			}
			if !lit {
				t.Fatalf("%s at %d ms: nothing drawn", cond, ms)
			}
		}
	}
}
