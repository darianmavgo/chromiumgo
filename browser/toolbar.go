package browser

import (
	"image"
	"image/color"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/darianmavgo/chromiumgo/skia"
)

var (
	white     = color.NRGBA{255, 255, 255, 255}
	barBG     = color.NRGBA{241, 243, 244, 255}
	barLine   = color.NRGBA{218, 220, 224, 255}
	fieldBG   = color.NRGBA{255, 255, 255, 255}
	focusRing = color.NRGBA{26, 115, 232, 255}
	textCol   = color.NRGBA{32, 33, 36, 255}
	dimCol    = color.NRGBA{154, 160, 166, 255}
	selCol    = color.NRGBA{187, 214, 251, 255}
	progress  = color.NRGBA{26, 115, 232, 255}
)

// Toolbar geometry, in pixels.
const (
	btnW     = 32
	btnPad   = 4
	fieldX   = btnPad + 3*(btnW+btnPad) + 4
	fieldPad = 10
	fontPx   = 14
)

// Key is one key press. Rune is set for printable input; Name for the
// others ("Enter", "Backspace", "Delete", "Left", "Right", "Up", "Down",
// "Home", "End", "PageUp", "PageDown", "Escape", "Tab", "F5").
type Key struct {
	Rune  rune
	Name  string
	Ctrl  bool
	Alt   bool
	Shift bool
	Meta  bool
}

// urlField is the editable URL. When not focused it shows the page URL.
type urlField struct {
	text    []rune
	cursor  int
	focused bool
	selAll  bool // everything selected: typing replaces it
}

func (f *urlField) focus() {
	f.focused, f.selAll = true, true
	f.cursor = len(f.text)
}

func (f *urlField) blur(url string) {
	f.focused, f.selAll = false, false
	f.text = []rune(url)
	f.cursor = len(f.text)
}

func (f *urlField) insert(s string) {
	if f.selAll {
		f.text, f.cursor, f.selAll = nil, 0, false
	}
	r := []rune(s)
	f.text = append(f.text[:f.cursor], append(r, f.text[f.cursor:]...)...)
	f.cursor += len(r)
}

// edit applies an editing key. It reports whether the key was one.
func (f *urlField) edit(k Key) bool {
	switch {
	case k.Ctrl && (k.Rune == 'a' || k.Rune == 'A'):
		f.selAll = true
		return true
	case k.Rune != 0 && !k.Ctrl && !k.Alt:
		f.insert(string(k.Rune))
		return true
	}
	switch k.Name {
	case "Backspace":
		if f.selAll {
			f.text, f.cursor, f.selAll = nil, 0, false
		} else if f.cursor > 0 {
			f.text = append(f.text[:f.cursor-1], f.text[f.cursor:]...)
			f.cursor--
		}
	case "Delete":
		if f.selAll {
			f.text, f.cursor, f.selAll = nil, 0, false
		} else if f.cursor < len(f.text) {
			f.text = append(f.text[:f.cursor], f.text[f.cursor+1:]...)
		}
	case "Left":
		if f.selAll {
			f.cursor, f.selAll = 0, false
		} else if f.cursor > 0 {
			f.cursor--
		}
	case "Right":
		if f.selAll {
			f.selAll = false
		} else if f.cursor < len(f.text) {
			f.cursor++
		}
		f.cursor = min(f.cursor, len(f.text))
	case "Home":
		f.cursor, f.selAll = 0, false
	case "End":
		f.cursor, f.selAll = len(f.text), false
	default:
		return false
	}
	return true
}

// FieldText is what the URL field shows, and whether it has the focus.
func (b *Browser) FieldText() (string, bool) { return string(b.field.text), b.field.focused }

// FocusURL focuses the URL field with its text selected (Ctrl+L).
func (b *Browser) FocusURL() {
	b.field.focus()
	b.dirty = true
}

// Paste inserts text into the focused URL field.
func (b *Browser) Paste(s string) {
	if b.field.focused {
		b.field.insert(strings.Join(strings.Fields(s), " "))
		b.dirty = true
	}
}

// KeyPress handles one key press.
func (b *Browser) KeyPress(k Key) {
	b.dirty = true
	switch {
	case k.Ctrl && (k.Rune == 'l' || k.Rune == 'L'):
		b.FocusURL()
		return
	case k.Ctrl && (k.Rune == 'r' || k.Rune == 'R'), k.Name == "F5":
		b.Reload()
		return
	case k.Alt && k.Name == "Left":
		b.Back()
		return
	case k.Alt && k.Name == "Right":
		b.Forward()
		return
	}
	if b.field.focused {
		switch k.Name {
		case "Enter":
			if s := strings.TrimSpace(string(b.field.text)); s != "" {
				b.Navigate(s)
			}
			return
		case "Escape":
			b.field.blur(b.URL())
			return
		}
		b.field.edit(k)
		return
	}
	page := b.viewH() - lineStep
	switch {
	case k.Name == "Escape":
		b.Stop()
	case k.Name == "Down":
		b.Scroll(lineStep)
	case k.Name == "Up":
		b.Scroll(-lineStep)
	case k.Name == "PageDown", k.Rune == ' ' && !k.Shift:
		b.Scroll(page)
	case k.Name == "PageUp", k.Rune == ' ' && k.Shift:
		b.Scroll(-page)
	case k.Name == "Home":
		b.scrollTo(0)
	case k.Name == "End":
		b.scrollTo(b.maxScroll())
	case k.Name == "Backspace":
		b.Back()
	}
}

func (b *Browser) buttonRect(i int) image.Rectangle {
	x := btnPad + i*(btnW+btnPad)
	return image.Rect(x, 4, x+btnW, ToolbarHeight-4)
}

func (b *Browser) fieldRect() image.Rectangle {
	return image.Rect(fieldX, 5, b.w-8, ToolbarHeight-5)
}

func (b *Browser) clickToolbar(x, y int) {
	p := image.Pt(x, y)
	switch {
	case p.In(b.buttonRect(0)):
		b.Back()
	case p.In(b.buttonRect(1)):
		b.Forward()
	case p.In(b.buttonRect(2)):
		if b.loading {
			b.Stop()
		} else {
			b.Reload()
		}
	case p.In(b.fieldRect()):
		if !b.field.focused {
			b.field.focus()
		} else {
			b.field.selAll = false
			b.field.cursor = b.fieldIndexAt(x)
		}
		b.dirty = true
	default:
		if b.field.focused {
			b.field.blur(b.URL())
			b.dirty = true
		}
	}
}

func (b *Browser) face() *skia.Face { return b.fonts.Face("sans-serif", fontPx, 400, false) }

func (b *Browser) fieldIndexAt(x int) int {
	face := b.face()
	pos := float64(b.fieldRect().Min.X + fieldPad)
	for i, r := range b.field.text {
		w := face.Measure(string(r))
		if float64(x) < pos+w/2 {
			return i
		}
		pos += w
	}
	return len(b.field.text)
}

// dev maps a CSS rectangle to device pixels.
func (b *Browser) dev(r image.Rectangle) image.Rectangle {
	f := func(v int) int { return int(math.Round(float64(v) * b.scale)) }
	return image.Rect(f(r.Min.X), f(r.Min.Y), f(r.Max.X), f(r.Max.Y))
}

func (b *Browser) drawToolbar(dst *image.NRGBA) {
	s := b.scale
	skia.Fill(dst, b.dev(image.Rect(0, 0, b.w+1, ToolbarHeight)), barBG)
	skia.Fill(dst, image.Rect(0, int(math.Round((ToolbarHeight-1)*s)), b.dw, int(math.Round(ToolbarHeight*s))), barLine)
	face := b.face().Scaled(s)
	big := b.fonts.Face("sans-serif", 18, 400, false).Scaled(s)
	glyph := func(i int, str, fallback string, on bool) {
		if !hasGlyphs(big, str) {
			str = fallback
		}
		r := b.dev(b.buttonRect(i))
		col := textCol
		if !on {
			col = dimCol
		}
		w := big.Measure(str)
		x := float64(r.Min.X) + (float64(r.Dx())-w)/2
		base := math.Round(float64(r.Min.Y) + (float64(r.Dy())+big.Ascent-big.Descent)/2)
		skia.DrawText(dst, big, str, x, base, col)
	}
	glyph(0, "←", "<", b.CanGoBack())
	glyph(1, "→", ">", b.CanGoForward())
	if b.loading {
		glyph(2, "✕", "x", true)
	} else {
		glyph(2, "↻", "R", b.hpos >= 0)
	}

	fr := b.dev(b.fieldRect())
	ring, ringW := barLine, int(math.Max(1, math.Round(s)))
	if b.field.focused {
		ring, ringW = focusRing, int(math.Max(2, math.Round(2*s)))
	}
	skia.Fill(dst, fr, ring)
	inner := fr.Inset(ringW)
	skia.Fill(dst, inner, fieldBG)

	text := string(b.field.text)
	tx := float64(fr.Min.X) + fieldPad*s
	base := math.Round(float64(fr.Min.Y) + (float64(fr.Dy())+face.Ascent-face.Descent)/2)
	clip := dst.SubImage(inner.Inset(int(2 * s))).(*image.NRGBA)
	if b.field.focused && b.field.selAll && text != "" {
		skia.FillRect(clip, tx, base-face.Ascent, face.Measure(text), face.Ascent+face.Descent, selCol)
	}
	if text == "" && !b.field.focused {
		skia.DrawText(clip, face, "Enter a URL", tx, base, dimCol)
	} else {
		skia.DrawText(clip, face, text, tx, base, textCol)
	}
	if b.field.focused && !b.field.selAll {
		cx := math.Round(tx + face.Measure(string(b.field.text[:b.field.cursor])))
		skia.FillRect(clip, cx, base-face.Ascent, math.Max(1, math.Round(s)), face.Ascent+face.Descent, textCol)
	}
	if b.loading {
		skia.Fill(dst, image.Rect(fr.Min.X, int((ToolbarHeight-3)*s), fr.Min.X+fr.Dx()/3, int((ToolbarHeight-1)*s)), progress)
	}
}

func hasGlyphs(f *skia.Face, s string) bool {
	for len(s) > 0 {
		r, n := utf8.DecodeRuneInString(s)
		s = s[n:]
		if _, ok := f.Face.GlyphAdvance(r); !ok {
			return false
		}
	}
	return true
}
