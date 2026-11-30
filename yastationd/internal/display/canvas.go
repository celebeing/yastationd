package display

import (
	"math"

	"github.com/celebeing/yastationd/yastationd/internal/hw"
)

// The drawing surface of our own pictures on a pixel screen (the clock faces, text, the weather,
// the volume): a canvas in perceived intensity, bitmaps stamped onto it, the fonts' layout.
// A picture is drawn here and turned into drive values (gamma, brightness) once, at the end.

// bitmap is a small picture, top row first: '#' on, anything else off.
type bitmap []string

// canvas is a w x h picture in perceived intensity (0..1).
type canvas struct {
	w, h int
	v    []float64
}

func newCanvas(w, h int) canvas { return canvas{w, h, make([]float64, w*h)} }

// set lights pixel (x, y) at level, keeping a brighter one.
func (c canvas) set(x, y int, level float64) {
	if x < 0 || y < 0 || x >= c.w || y >= c.h {
		return
	}
	if i := y*c.w + x; level > c.v[i] {
		c.v[i] = level
	}
}

// each calls f for every lit pixel of b put with its top left at (x, y) that falls on the
// canvas: its place there (px, py) and in the bitmap (col, row).
func (c canvas) each(b bitmap, x, y int, f func(px, py, col, row int)) {
	for row, line := range b {
		py := y + row
		if py < 0 || py >= c.h {
			continue
		}
		for col := 0; col < len(line); col++ {
			if px := x + col; line[col] == '#' && px >= 0 && px < c.w {
				f(px, py, col, row)
			}
		}
	}
}

// stamp writes b at (x, y) at level, over what is there (text: a glyph over the background).
func (c canvas) stamp(b bitmap, x, y int, level float64) {
	c.each(b, x, y, func(px, py, _, _ int) { c.v[py*c.w+px] = level })
}

// icon draws b with its top left at (x, y) at level k, keeping brighter pixels already there.
func (c canvas) icon(b bitmap, x, y int, k float64) {
	c.each(b, x, y, func(px, py, _, _ int) { c.set(px, py, k) })
}

// cutIcon draws b over what is there with a dark pixel all round it, so the shape in front
// stays apart from the one behind (the cloud before the sun).
func (c canvas) cutIcon(b bitmap, x, y int, k float64) {
	c.each(b, x, y, func(px, py, _, _ int) {
		for dy := -1; dy <= 1; dy++ {
			for dx := -1; dx <= 1; dx++ {
				if qx, qy := px+dx, py+dy; qx >= 0 && qy >= 0 && qx < c.w && qy < c.h {
					c.v[qy*c.w+qx] = 0
				}
			}
		}
	})
	c.icon(b, x, y, k)
}

// pixels turns perceived intensity into drive values: gamma, then brightness (0..255).
func (c canvas) pixels(gamma float64, brightness int) []hw.RGB {
	if gamma <= 0 {
		gamma = 1
	}
	k := float64(min(max(brightness, 0), 255))
	out := make([]hw.RGB, len(c.v))
	for i, v := range c.v {
		d := uint8(math.Round(k * math.Pow(min(max(v, 0), 1), gamma)))
		out[i] = hw.RGB{R: d, G: d, B: d}
	}
	return out
}

// blend mixes b into a by t (0..1), in perceived intensity.
func blend(a, b canvas, t float64) canvas {
	out := newCanvas(a.w, a.h)
	for i := range a.v {
		out.v[i] = a.v[i]*(1-t) + b.v[i]*t
	}
	return out
}

// font is a bitmap font: glyphs h rows high, a column between glyphs. A text font (pixelfont.go)
// draws any string: lower case as upper, a character it lacks as a hollow box, ' ' as space
// columns. A digits font (only) has just its glyphs: another character is left out altogether.
type font struct {
	h      int
	space  int // the width of ' '
	glyphs map[rune]bitmap
	only   bool
}

// has reports whether the font has a glyph of its own for r.
func (f font) has(r rune) bool { _, ok := f.glyphs[r]; return ok }

// layout walks s, calling draw (when not nil) with each glyph and the column of its left edge,
// and returns the width of the whole: glyph widths plus a column between glyphs.
func (f font) layout(s string, draw func(g bitmap, x int)) int {
	x, first := 0, true
	for _, r := range s {
		var g bitmap
		w := 0
		switch {
		case f.only:
			if g = f.glyphs[r]; g == nil {
				continue
			}
			w = len(g[0])
		case r == ' ':
			w = f.space
		default:
			g = f.glyph(r)
			w = len(g[0])
		}
		if !first {
			x++
		}
		first = false
		if g != nil && draw != nil {
			draw(g, x)
		}
		x += w
	}
	return x
}

// width is s's width in the font.
func (f font) width(s string) int { return f.layout(s, nil) }

// print draws s with its left edge at x and its top row at y, at level.
func (c canvas) print(f font, s string, x, y int, level float64) {
	f.layout(s, func(g bitmap, gx int) { c.stamp(g, x+gx, y, level) })
}

// center draws s centred horizontally with its top row at y, at level.
func (c canvas) center(f font, s string, y int, level float64) {
	c.print(f, s, (c.w-f.width(s))/2, y, level)
}
