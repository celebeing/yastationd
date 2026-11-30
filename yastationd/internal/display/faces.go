package display

import "time"

// The clock faces of a pixel screen: each is a display mode of the speaker (the Display select)
// and a way to draw the time. A new face is a row in pixelFaces and its drawing; the app offers
// whatever Faces lists.

// The faces' names (the display modes').
const (
	FaceDate    = "clock_date"    // the time over the date
	FaceAnalog  = "clock_analog"  // a dial with hands
	FaceWeather = "clock_weather" // the time over the weather
)

// FaceData is what a face shows besides the time; a face takes what it needs.
type FaceData struct {
	Weather Weather
}

// pixelFace is one face: whether it fits a screen, and its frame.
type pixelFace struct {
	name string
	fits func(f PixelFront) bool
	draw func(f PixelFront, now time.Time, loc *time.Location, d FaceData, brightness int) FrontFrame
}

var pixelFaces = []pixelFace{
	{FaceDate, PixelFront.HasClockDate, func(f PixelFront, now time.Time, loc *time.Location, _ FaceData, b int) FrontFrame {
		return f.ClockDate(now, loc, b)
	}},
	{FaceAnalog, PixelFront.HasClockAnalog, func(f PixelFront, now time.Time, loc *time.Location, _ FaceData, b int) FrontFrame {
		return f.ClockAnalog(now, loc, b)
	}},
	{FaceWeather, PixelFront.HasClockWeather, func(f PixelFront, now time.Time, loc *time.Location, d FaceData, b int) FrontFrame {
		return f.ClockWeather(now, loc, d.Weather, b)
	}},
}

// Faces are the faces that fit this screen.
func (f PixelFront) Faces() []string {
	var out []string
	for _, face := range pixelFaces {
		if face.fits(f) {
			out = append(out, face.name)
		}
	}
	return out
}

// Face draws the face name; the clock when the screen has no such face.
func (f PixelFront) Face(name string, now time.Time, loc *time.Location, d FaceData, brightness int) FrontFrame {
	for _, face := range pixelFaces {
		if face.name == name && face.fits(f) {
			return face.draw(f, now, loc, d, brightness)
		}
	}
	return f.Clock(now, loc, brightness)
}

// faceFrame is a face drawn by draw, cross-faded over a minute change, as drive values.
func (f PixelFront) faceFrame(now time.Time, loc *time.Location, draw faceFunc, brightness int) FrontFrame {
	return FrontFrame{Px: fadeClock(f.W, f.H, now, loc, draw).pixels(f.Gamma, brightness)}
}

// fitsBig: the clock's big digits ("00:00") fit the screen; else the 7-segment picture is drawn.
func (f PixelFront) fitsBig() bool {
	return f.W >= bigDigits.width("00:00") && f.H >= bigDigits.h
}

// FaceNames are the names of every face there is, whatever the screen.
func FaceNames() []string {
	out := make([]string, len(pixelFaces))
	for i, face := range pixelFaces {
		out[i] = face.name
	}
	return out
}
