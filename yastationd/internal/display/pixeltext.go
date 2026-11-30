package display

import (
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Text on a pixel screen in our own fonts (pixelfont.go), drawn like the clock: perceived
// intensity, the screen's gamma at the end. Layouts (PixelFront.TextLines):
//
//   - one line (1): font7 in the middle rows; a text that does not fit scrolls through
//     smoothly, a pixel at a time, entering at the right and leaving at the left;
//   - two lines (2): font5, wrapped at spaces, never inside a word, and punctuation standing
//     alone ("—", "»") stays with the word before it; more than two lines show as pages of two,
//     in turn; a word too long for a line makes it the scrolling line instead;
//   - auto (0): one line if it fits, else two lines if they fit, else the scrolling line.
//
// Digits alone (a number, a timer's "MM:SS") use the clock's 4x9 digits when they fit.

// textPage is how long a page of two lines shows.
const textPage = 2500 * time.Millisecond

// wrapText breaks s into lines no wider than w in f, at spaces only; ok is false when a word
// (with the punctuation attached to it) is wider than a line.
func wrapText(f font, s string, w int) (lines []string, ok bool) {
	var words []string
	for _, word := range strings.Fields(s) {
		if len(words) > 0 && !hasLetterOrDigit(word) && !opensQuote(word) {
			words[len(words)-1] += " " + word // "—", "»", "!" alone: keep with the word before
			continue
		}
		words = append(words, word)
	}
	cur := ""
	for _, word := range words {
		if f.width(word) > w {
			return nil, false
		}
		switch {
		case cur == "":
			cur = word
		case f.width(cur+" "+word) <= w:
			cur += " " + word
		default:
			lines, cur = append(lines, cur), word
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines, true
}

func hasLetterOrDigit(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

// opensQuote: an opening quote or bracket standing alone belongs to the word after it.
func opensQuote(s string) bool { return strings.ContainsAny(s, "«(\"[„“") }

// bigDigitsText is s for the clock's digits ("" when it has other characters or does not fit).
func (f PixelFront) bigDigitsText(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	for i := 0; i < len(s); i++ {
		if !bigDigits.has(rune(s[i])) {
			return ""
		}
	}
	if bigDigits.width(s) > f.W || f.H < bigDigits.h {
		return ""
	}
	return s
}

// textPlan is how a text is shown: decided once for a string (wrapping is not free, and a
// marquee draws 50 frames a second), drawn at any moment after.
type textPlan struct {
	digits string   // the clock's digits, standing still ("" = not that)
	two    bool     // the two-line layout (font5), else one line (font7)
	lines  []string // two lines: every wrapped line, shown two at a time
	line   string   // the one-line layout: the text, in font7
	width  int      // its width
	fits   bool     // it stands still (it fits; else it scrolls, or turns pages)
}

// planText picks the layout for s: the clock's digits, 1 or 2 lines, and whether it fits without
// moving.
func (f PixelFront) planText(s string) textPlan {
	if d := f.bigDigitsText(s); d != "" {
		return textPlan{digits: d, fits: true}
	}
	one := font7.width(s) <= f.W && f.H >= font7.h
	ls, wrapped := wrapText(font5, s, f.W)
	room := f.H >= 2*font5.h+1
	two := wrapped && len(ls) <= 2 && room
	oneLine := textPlan{line: s, width: font7.width(s), fits: one}
	twoLines := textPlan{two: true, lines: ls, fits: two}
	switch f.TextLines {
	case 1:
		return oneLine
	case 2:
		if wrapped && room {
			return twoLines // pages when more than two lines
		}
		return oneLine // a word too long for a line: the scrolling line
	}
	if !one && two {
		return twoLines
	}
	return oneLine
}

// pages is the number of two-line pages (1 for anything that does not turn pages).
func (p textPlan) pages() int { return max((len(p.lines)+1)/2, 1) }

// duration is how long the text takes to show once on a screen w wide: every page, or one pass
// of the scrolling line; 0 when it stands still.
func (p textPlan) duration(w int, pxStep time.Duration) time.Duration {
	switch {
	case p.digits != "":
		return 0
	case p.two:
		if p.pages() > 1 {
			return time.Duration(p.pages()) * textPage
		}
		return 0
	case p.fits:
		return 0
	}
	return time.Duration(p.scrollPeriod(w)) * pxStep
}

// scrollPeriod is the columns a scrolling line travels in one pass: in from the middle (so the
// start is not lost behind whatever was on screen before), out at the left.
func (p textPlan) scrollPeriod(w int) int { return p.width + w - w/2 }

// drawText draws the plan at time t since the text appeared (t moves a scrolling line and turns
// pages; pxStep 0 = stand still).
func (f PixelFront) drawText(p textPlan, t, pxStep time.Duration) canvas {
	c := newCanvas(f.W, f.H)
	switch {
	case p.digits != "":
		c.center(bigDigits, p.digits, (f.H-bigDigits.h)/2, 1)
	case p.two:
		ls := p.lines
		if len(ls) > 2 { // pages of two lines
			pg := int(t/textPage) % p.pages()
			ls = ls[2*pg : min(2*pg+2, len(ls))]
		}
		top := (f.H - (2*font5.h + 1)) / 2
		for i, l := range ls {
			c.center(font5, l, top+i*(font5.h+1), 1)
		}
	case p.fits || pxStep <= 0:
		c.center(font7, p.line, (f.H-font7.h)/2, 1)
	default: // a repeat comes in from the middle again
		c.print(font7, p.line, f.W/2-int(t/pxStep)%p.scrollPeriod(f.W), (f.H-font7.h)/2, 1)
	}
	return c
}

// usesPixelText: the screen is big enough for our text (else the seg7 picture).
func (f PixelFront) usesPixelText() bool { return f.W >= 12 && f.H >= font7.h }

// Text shows s without moving: the clock's digits for digits, else the layout's first view.
func (f PixelFront) Text(s string, brightness int) FrontFrame {
	if !f.usesPixelText() {
		return f.Seg7Front.Text(s, brightness)
	}
	return FrontFrame{Px: f.drawText(f.planText(s), 0, 0).pixels(f.Gamma, brightness)}
}

// Marquee shows s, scrolling (one line) or paging (two lines) when it does not fit. step is the
// seg7 marquee's time per character; a character here is about six pixels wide, and the line
// moves 1.5 times as fast as the seg7 one (found on glass).
func (f PixelFront) Marquee(s string, step time.Duration, brightness func() int) RenderFunc[FrontFrame] {
	if !f.usesPixelText() {
		return f.Seg7Front.Marquee(s, step, brightness)
	}
	plan, pxStep := f.planText(s), marqueePxStep(step)
	var start time.Time
	return func(now time.Time, _ FrontFrame) (FrontFrame, bool) {
		if start.IsZero() {
			start = now
		}
		return FrontFrame{Px: f.drawText(plan, now.Sub(start), pxStep).pixels(f.Gamma, brightness())}, false
	}
}

// MarqueeTime is how long Marquee takes to show s once (0: it stands still).
func (f PixelFront) MarqueeTime(s string, step time.Duration) time.Duration {
	if !f.usesPixelText() {
		return f.Seg7Front.MarqueeTime(s, step)
	}
	return f.planText(s).duration(f.W, marqueePxStep(step))
}

// marqueePxStep: ~1.5 characters per seg7 step.
func marqueePxStep(step time.Duration) time.Duration { return max(step/9, 20*time.Millisecond) }

// Number shows n in the clock's digits (or the text font when it is too wide).
func (f PixelFront) Number(n int, brightness int) FrontFrame {
	if !f.usesPixelText() {
		return f.Seg7Front.Number(n, brightness)
	}
	return f.Text(strconv.Itoa(n), brightness)
}

// Countdown: the time left as MM:SS (H:MM from an hour) in the clock's digits; done at zero.
func (f PixelFront) Countdown(deadline time.Time, brightness func() int) RenderFunc[FrontFrame] {
	if !f.usesPixelText() {
		return f.Seg7Front.Countdown(deadline, brightness)
	}
	return func(now time.Time, _ FrontFrame) (FrontFrame, bool) {
		s, done := countdownText(deadline.Sub(now), false)
		if done {
			return FrontFrame{}, true
		}
		return f.Text(s, brightness()), false
	}
}
