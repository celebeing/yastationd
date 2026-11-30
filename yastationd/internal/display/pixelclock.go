package display

import (
	"strconv"
	"time"
)

// The pixel clock of a dot-matrix screen (orion's 21x12): our own bitmap fonts, drawn in
// perceived intensity (0..1) and turned into LED drive values with the screen's gamma and the
// display brightness at the end. "H:MM" has no leading zero and is centred; a minute change
// cross-fades the old picture into the new one. docs/display-expressions.md, "The pixel clock".

// bigDigits: 4x9, 1-px strokes, square corners, no serifs — the plain rectangular look of the
// Mini's seg7 clock (the 1 is its right-hand stroke); "HH:MM" is exactly 21 columns
// (4+1+4 +1+1+1 +4+1+4).
var bigDigits = font{h: 9, only: true, glyphs: map[rune]bitmap{
	'0': {"####", "#..#", "#..#", "#..#", "#..#", "#..#", "#..#", "#..#", "####"},
	'1': {"...#", "...#", "...#", "...#", "...#", "...#", "...#", "...#", "...#"},
	'2': {"####", "...#", "...#", "...#", "####", "#...", "#...", "#...", "####"},
	'3': {"####", "...#", "...#", "...#", "####", "...#", "...#", "...#", "####"},
	'4': {"#..#", "#..#", "#..#", "#..#", "####", "...#", "...#", "...#", "...#"},
	'5': {"####", "#...", "#...", "#...", "####", "...#", "...#", "...#", "####"},
	'6': {"####", "#...", "#...", "#...", "####", "#..#", "#..#", "#..#", "####"},
	'7': {"####", "...#", "...#", "...#", "...#", "...#", "...#", "...#", "...#"},
	'8': {"####", "#..#", "#..#", "#..#", "####", "#..#", "#..#", "#..#", "####"},
	'9': {"####", "#..#", "#..#", "#..#", "####", "...#", "...#", "...#", "####"},
	':': {".", ".", "#", ".", ".", ".", "#", ".", "."},
}}

// smallDigits: 3x5, for the two-line clock (time over date): the digits, ':' and '.' of font5.
var smallDigits = font5.digits("0123456789:.")

// clockFade is how long a minute change cross-fades.
const clockFade = 600 * time.Millisecond

// dateLevel is the date line's intensity under the time in the two-line clock.
const dateLevel = 0.45

func hourMinute(t time.Time) string {
	return strconv.Itoa(t.Hour()) + ":" + twoDigits(t.Minute())
}

// faceFunc draws one picture of a clock face for the time t.
type faceFunc func(c canvas, t time.Time)

// fadeClock draws face for now; in the first clockFade of a minute it cross-fades from the
// previous minute's picture, so it needs no state.
func fadeClock(w, h int, now time.Time, loc *time.Location, face faceFunc) canvas {
	t := now.In(loc)
	cur := newCanvas(w, h)
	face(cur, t)
	into := time.Duration(t.Second())*time.Second + time.Duration(t.Nanosecond())
	if into >= clockFade {
		return cur
	}
	prev := newCanvas(w, h)
	face(prev, t.Add(-time.Minute))
	return blend(prev, cur, float64(into)/float64(clockFade))
}

// bigClockFace: "H:MM" in the 4x9 digits, vertically centred.
func bigClockFace(c canvas, t time.Time) {
	c.center(bigDigits, hourMinute(t), (c.h-bigDigits.h)/2, 1)
}

// twoSmallLines is the height of two lines of the small digits with a row between them.
var twoSmallLines = 2*smallDigits.h + 1

// clockDateFace: "H:MM" over "DD.MM" (dimmer) in the 3x5 digits.
func clockDateFace(c canvas, t time.Time) {
	top := (c.h - twoSmallLines) / 2
	c.center(smallDigits, hourMinute(t), top, 1)
	c.center(smallDigits, twoDigits(t.Day())+"."+twoDigits(int(t.Month())), top+smallDigits.h+1, dateLevel)
}

// Clock is the pixel clock: square 4x9 digits, no leading zero, a cross-fade on minute changes.
func (f PixelFront) Clock(now time.Time, loc *time.Location, brightness int) FrontFrame {
	if !f.fitsBig() {
		return f.Seg7Front.Clock(now, loc, brightness)
	}
	return f.faceFrame(now, loc, bigClockFace, brightness)
}

// HasClockDate: the two lines fit.
func (f PixelFront) HasClockDate() bool {
	return f.W >= smallDigits.width("00:00") && f.H >= twoSmallLines
}

// ClockDate is the two-line clock: the time over the date.
func (f PixelFront) ClockDate(now time.Time, loc *time.Location, brightness int) FrontFrame {
	if !f.HasClockDate() {
		return f.Clock(now, loc, brightness)
	}
	return f.faceFrame(now, loc, clockDateFace, brightness)
}

// Unsynced: only the colon of the clock, blinking, until the time is confirmed.
func (f PixelFront) Unsynced(now time.Time, brightness int) FrontFrame {
	if !f.fitsBig() {
		return f.Seg7Front.Unsynced(now, brightness)
	}
	c := newCanvas(f.W, f.H)
	if now.Second()%2 == 0 {
		c.center(bigDigits, ":", (f.H-bigDigits.h)/2, 1)
	}
	return FrontFrame{Px: c.pixels(f.Gamma, brightness)}
}
