package paint

import (
	"image"
	"image/color"
	"testing"

	"github.com/darianmavgo/chromiumgo/blink/css"
	"github.com/darianmavgo/chromiumgo/blink/dom"
	"github.com/darianmavgo/chromiumgo/blink/layout"
	"github.com/darianmavgo/chromiumgo/skia"
)

func TestPaintsBackgroundAndText(t *testing.T) {
	doc, err := dom.ParseString(`<body style="margin:0;background:#112233">
		<div id="box" style="width:80px;height:40px;background:#cc3344;color:#ffffff">Hi</div>
	</body>`)
	if err != nil {
		t.Fatal(err)
	}
	order := 0
	rules := css.Parse(css.UserAgent, css.OriginUA, &order)
	styles := css.Apply(doc, rules)
	root := layout.Layout(doc, styles, nil, skia.NewFonts(), 120)
	img := Paint(root, 120)
	if img.Bounds().Dx() < 120 || img.Bounds().Dy() < 40 {
		t.Fatalf("bounds %v", img.Bounds())
	}
	if !hasExact(img, color.NRGBA{R: 0x11, G: 0x22, B: 0x33, A: 255}) {
		t.Fatal("page background missing")
	}
	if !hasExact(img, color.NRGBA{R: 0xcc, G: 0x33, B: 0x44, A: 255}) {
		t.Fatal("box background missing")
	}
	if !hasDarkText(img) {
		t.Fatal("expected painted glyphs")
	}
}

func hasExact(img *image.NRGBA, c color.NRGBA) bool {
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		row := img.Pix[y*img.Stride:]
		for x := b.Min.X; x < b.Max.X; x++ {
			i := x * 4
			if row[i] == c.R && row[i+1] == c.G && row[i+2] == c.B && row[i+3] == c.A {
				return true
			}
		}
	}
	return false
}

func hasDarkText(img *image.NRGBA) bool {
	// White glyphs on the red box: some pixel is near-white and not the page bg.
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		row := img.Pix[y*img.Stride:]
		for x := b.Min.X; x < b.Max.X; x++ {
			i := x * 4
			if row[i] > 230 && row[i+1] > 230 && row[i+2] > 230 {
				return true
			}
		}
	}
	return false
}
