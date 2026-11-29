package display

import (
	"math"
	"strconv"
	"time"
)

// The clock with the weather (the clock_weather display mode, pixel screens): "H:MM" in the 3x5
// digits on top, a dark row, then the weather: an icon of HA's condition on the left and the
// temperature on the right. docs/display-expressions.md, "The clock with the weather".

// Weather is what the face shows: HA's condition (sunny, clear-night, partlycloudy, cloudy, fog,
// rainy, pouring, snowy, snowy-rainy, hail, lightning, lightning-rainy, windy, windy-variant,
// exceptional) and the temperature. Known false: nothing to show (none yet, or too old).
type Weather struct {
	Condition string
	Temp      float64
	Known     bool
}

// The weather line: the icon box is iconW x iconH, from row weatherTop (rows 0..4 are the time,
// row 5 stays dark: without it the time and the icon run into one shape).
const (
	iconW      = 8
	iconH      = 6
	weatherTop = 6
	// weatherDim is the level of the dashes shown while there is no weather.
	weatherDim = 0.45
)

// Icon pictures, drawn in perceived intensity: '#' on, anything else off. Chosen by eye under
// the glass (docs/display-expressions.md); a picture is at most iconW x iconH.
var (
	iconSun = bitmap{
		".#..#.",
		"#.##.#",
		".####.",
		".####.",
		"#.##.#",
		".#..#.",
	}
	iconMoon = bitmap{
		"..###",
		".##..",
		"##...",
		"##...",
		".##..",
		"..###",
	}
	iconCloud = bitmap{
		"....###.",
		".##.####",
		"########",
		".######.",
	}
	// iconCloudSmall: in front of the sun (partlycloudy).
	iconCloudSmall = bitmap{
		".##..",
		"#####",
		"#####",
	}
	// iconCloudLid: the cloud over what falls (3 rows; the 3 below are the rain, the snow).
	iconCloudLid = bitmap{
		".##.###.",
		"########",
		".######.",
	}
	iconFlake = bitmap{
		".#.",
		"###",
		".#.",
	}
	iconBolt = bitmap{
		"..#",
		".#.",
		"#..",
	}
	iconWind = bitmap{
		"......#.",
		"######.#",
		"........",
		"#######.",
		"........",
		"####....",
	}
	iconBang = bitmap{
		"##",
		"##",
		"##",
		"##",
		"..",
		"##",
	}
)

// icon draws b with its top left at (x, y), at level k.
func (c canvas) icon(b bitmap, x, y int, k float64) {
	for r, row := range b {
		for col := 0; col < len(row); col++ {
			if row[col] == '#' {
				c.set(x+col, y+r, k)
			}
		}
	}
}

// cutIcon draws b over what is there with a dark pixel all round it, so the shape in front
// stays apart from the one behind (the cloud before the sun).
func (c canvas) cutIcon(b bitmap, x, y int, k float64) {
	for r, row := range b {
		for col := 0; col < len(row); col++ {
			if row[col] != '#' {
				continue
			}
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					if px, py := x+col+dx, y+r+dy; px >= 0 && py >= 0 && px < c.w && py < c.h {
						c.v[py*c.w+px] = 0
					}
				}
			}
		}
	}
	c.icon(b, x, y, k)
}

// knownConditions are the conditions with a picture; another one shows the temperature alone.
var knownConditions = map[string]bool{"sunny": true, "clear-night": true, "partlycloudy": true,
	"cloudy": true, "fog": true, "rainy": true, "pouring": true, "snowy": true, "snowy-rainy": true,
	"hail": true, "lightning": true, "lightning-rainy": true, "windy": true, "windy-variant": true,
	"exceptional": true}

// weatherIcon draws cond's icon into the box at (x, y). Some move, by the wall clock (no state):
// what falls from the cloud tells rain (streaks) from hail (dots), which a still picture of this
// size cannot; snow is flakes drifting down with no cloud.
func weatherIcon(c canvas, cond string, x, y int, now time.Time) {
	ms := float64(now.UnixMilli() % 60000) // every period below divides a minute
	// fall: a drop of length px in column col, falling through the 3 rows under the cloud once
	// a period (ms), offset by phase (0..1).
	fall := func(col int, period, phase float64, length int, k float64) {
		p := math.Mod(ms/period+phase, 1)
		top := y + 3 + int(p*4) - length + 1
		for i := 0; i < length; i++ {
			if yy := top + i; yy >= y+3 && yy < y+iconH {
				c.set(x+col, yy, k)
			}
		}
	}
	switch cond {
	case "sunny":
		c.icon(iconSun, x, y, 1)
	case "clear-night":
		c.icon(iconMoon, x+1, y, 1)
		// a star that twinkles, slowly
		c.set(x+6, y+1, 0.3+0.7*(0.5+0.5*math.Sin(ms/3000*2*math.Pi)))
	case "partlycloudy":
		// the sun dimmer behind, the cloud bright in front
		c.icon(iconSun, x, y, 0.6)
		c.cutIcon(iconCloudSmall, x+3, y+3, 1)
	case "cloudy":
		c.icon(iconCloud, x, y+1, 1)
	case "fog":
		// three bands, shifting by a pixel now and then
		shift := int(ms/1500) % 2
		for i := 0; i < 3; i++ {
			off := (i + shift) % 2
			for col := off; col < off+7; col++ {
				c.set(x+col, y+1+2*i, 0.6)
			}
		}
	case "windy", "windy-variant":
		// a gust runs along the lines
		head := math.Mod(ms/80, 16)
		for r, row := range iconWind {
			for col := 0; col < len(row); col++ {
				if row[col] == '#' {
					k := 0.45
					if d := head - float64(col); d >= 0 && d < 4 {
						k = 1
					}
					c.set(x+col, y+r, k)
				}
			}
		}
	case "exceptional":
		c.icon(iconBang, x+3, y, 1)
	case "lightning", "lightning-rainy":
		// a dim cloud and a bright bolt; now and then the sky flashes twice
		k := 0.45
		if p := math.Mod(ms, 3000); p < 80 || p >= 160 && p < 240 {
			k = 1
		}
		c.icon(iconCloudLid, x, y, k)
		c.icon(iconBolt, x+3, y+3, 1)
		if cond == "lightning-rainy" {
			fall(1, 750, 0, 2, 0.7)
			fall(7, 750, 0.5, 2, 0.7)
		}
	case "snowy", "snowy-rainy":
		// no cloud: flakes drifting down through the whole box, wrapping round (a cloud over
		// them left too little room, and the flakes ran into it)
		flake := func(fx int, phase float64) {
			fy := int(math.Mod(ms/3000+phase, 1)*float64(iconH+3)) - 3
			for r, row := range iconFlake {
				for col := 0; col < len(row); col++ {
					if yy := y + fy + r; row[col] == '#' && yy >= y && yy < y+iconH {
						c.set(x+fx+col, yy, 1)
					}
				}
			}
		}
		if cond == "snowy" {
			flake(0, 0)
			flake(4, 0.5)
			return
		}
		flake(0, 0) // sleet: a flake and rain
		for i, col := range []int{4, 6} {
			top := y + int(math.Mod(ms/600+float64(i)*0.5, 1)*float64(iconH+2)) - 2
			for k := 0; k < 2; k++ {
				if yy := top + k; yy >= y && yy < y+iconH {
					c.set(x+col, yy, 0.75)
				}
			}
		}
	case "rainy", "pouring", "hail":
		c.icon(iconCloudLid, x, y, 1)
		switch cond {
		case "rainy":
			for i, col := range []int{1, 4, 7} {
				fall(col, 750, float64(i)*0.37, 2, 0.75)
			}
		case "pouring":
			for i, col := range []int{0, 2, 4, 6} {
				fall(col, 500, float64(i)*0.31, 2, 1)
			}
		case "hail":
			for i, col := range []int{1, 4, 6} {
				fall(col, 500, float64(i)*0.41, 1, 1)
			}
		}
	}
}

// tempFont: the 3x5 digits with a 2-px minus and the degree (written 'o').
var tempFont = func() map[byte]bitmap {
	f := map[byte]bitmap{'-': {"..", "..", "##", "..", ".."}, 'o': {"##", "##", "..", "..", ".."}}
	for k, v := range smallDigits {
		f[k] = v
	}
	return f
}()

// tempText is the temperature as drawn: rounded (never "-0"), with the degree when it fits in
// room px (a two-digit frost next to the icon, "-15", goes without).
func tempText(v float64, room int) string {
	s := strconv.Itoa(int(math.Round(v)))
	if s == "-0" {
		s = "0"
	}
	if textWidth(tempFont, s+"o") <= room {
		s += "o"
	}
	return s
}

// clockWeatherFace draws the time over the weather; the icon moves by now (the cross-fade draws
// the previous minute's time with the same weather).
func clockWeatherFace(w Weather, now time.Time) faceFunc {
	return func(c canvas, t time.Time) {
		c.text(smallDigits, hourMinute(t), 0, 1)
		if !w.Known {
			c.text(tempFont, "--o", weatherTop+1, weatherDim)
			return
		}
		if !knownConditions[w.Condition] { // no picture: the temperature alone, centred
			c.text(tempFont, tempText(w.Temp, c.w), weatherTop+1, 1)
			return
		}
		weatherIcon(c, w.Condition, 0, weatherTop, now)
		s := tempText(w.Temp, c.w-iconW-1)
		c.textAt(tempFont, s, c.w-textWidth(tempFont, s), weatherTop+1, 1)
	}
}

// HasClockWeather: the time, a dark row and the weather line (the icon, a gap, "-15") fit.
func (f PixelFront) HasClockWeather() bool {
	return f.W >= iconW+1+textWidth(tempFont, "-15") && f.H >= weatherTop+iconH
}

// ClockWeather is the clock with the weather, cross-faded on minute changes like the others.
func (f PixelFront) ClockWeather(now time.Time, loc *time.Location, w Weather, brightness int) FrontFrame {
	if !f.HasClockWeather() {
		return f.Clock(now, loc, brightness)
	}
	return FrontFrame{Px: fadeClock(f.W, f.H, now, loc, clockWeatherFace(w, now)).pixels(f.Gamma, brightness)}
}
