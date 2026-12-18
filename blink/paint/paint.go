// Package paint turns a layout tree into an NRGBA image. It is the
// Blink paint stage; pixel writes go through the skia package.
package paint

import (
	"image"
	"image/color"
	"math"

	"github.com/darianmavgo/chromiumgo/blink/layout"
	"github.com/darianmavgo/chromiumgo/skia"
)

// Paint rasterizes root. The image is at least minWidth CSS pixels wide
// and tall enough for the border box, including overflow.
func Paint(root *layout.Box, minWidth float64) *image.NRGBA {
	w, h := root.Extent()
	w, h = math.Max(w, math.Max(minWidth, 1)), math.Max(h, 1)
	dst := image.NewNRGBA(image.Rect(0, 0, int(math.Ceil(w)), int(math.Ceil(h))))
	PaintInto(dst, root)
	return dst
}

// PaintInto paints the part of the page that dst's bounds cover, in document
// coordinates: a viewport scrolled to y has bounds starting at (0, y).
// Pixels outside the page get the page background.
func PaintInto(dst *image.NRGBA, root *layout.Box) { PaintScaled(dst, root, 1) }

// PaintScaled paints at scale device pixels per CSS pixel. dst's bounds are
// in device pixels: a viewport scrolled to CSS y starts at (0, y*scale).
func PaintScaled(dst *image.NRGBA, root *layout.Box, scale float64) {
	if scale <= 0 {
		scale = 1
	}
	skia.Fill(dst, dst.Bounds(), pageBackground(root))
	p := painter{dst: dst, s: scale}
	p.box(root)
}

type painter struct {
	dst *image.NRGBA
	s   float64
}

func (p painter) rect(x, y, w, h float64, c color.NRGBA) {
	x0, y0 := math.Round(x*p.s), math.Round(y*p.s)
	skia.FillRect(p.dst, x0, y0, math.Round((x+w)*p.s)-x0, math.Round((y+h)*p.s)-y0, c)
}

func (p painter) image(x0, y0, x1, y1 float64, img image.Image) {
	skia.DrawImage(p.dst, image.Rect(int(math.Floor(x0*p.s)), int(math.Floor(y0*p.s)), int(math.Ceil(x1*p.s)), int(math.Ceil(y1*p.s))), img)
}

func pageBackground(root *layout.Box) color.NRGBA {
	white := color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	if root != nil && root.Style != nil && root.Style.HasBG {
		return root.Style.Background
	}
	var body *layout.Box
	var walk func(*layout.Box)
	walk = func(b *layout.Box) {
		if b == nil {
			return
		}
		if b.Node != nil && b.Node.Tag == "body" {
			body = b
		}
		for _, c := range b.Children {
			walk(c)
		}
	}
	walk(root)
	if body != nil && body.Style != nil && body.Style.HasBG {
		return body.Style.Background
	}
	return white
}

func (p painter) box(b *layout.Box) {
	if b == nil {
		return
	}
	if b.Style != nil && b.Style.Opacity <= 0 {
		return
	}
	if b.Style != nil && b.Style.HasBG {
		bg := b.Style.Background
		if b.Style.Opacity < 1 {
			bg.A = uint8(math.Round(float64(bg.A) * b.Style.Opacity))
		}
		p.rect(b.X, b.Y, b.W, b.H, bg)
	}
	p.border(b)
	if b.Image != nil && b.ContentW > 0 && b.ContentH > 0 {
		x0 := math.Floor(b.X + b.BorderW[3] + b.Pad[3])
		y0 := math.Floor(b.Y + b.BorderW[0] + b.Pad[0])
		p.image(x0, y0, x0+math.Round(b.ContentW), y0+math.Round(b.ContentH), b.Image)
	}
	for _, ln := range b.Lines {
		for _, r := range ln.Runs {
			if r.Img != nil {
				p.image(math.Floor(r.X), math.Floor(ln.Y), math.Ceil(r.X+r.ImgW), math.Ceil(ln.Y+r.ImgH), r.Img)
				continue
			}
			if r.Text != "" {
				skia.DrawText(p.dst, r.Face.Scaled(p.s), r.Text, r.X*p.s, math.Round(ln.Baseline*p.s), r.Color)
			}
		}
	}
	for _, c := range b.Children {
		p.box(c)
	}
}

func (p painter) border(b *layout.Box) {
	if b.Style == nil {
		return
	}
	col := b.Style.BorderColor
	if col.A == 0 {
		return
	}
	bt, br, bb, bl := b.BorderW[0], b.BorderW[1], b.BorderW[2], b.BorderW[3]
	if bt > 0 {
		p.rect(b.X, b.Y, b.W, bt, col)
	}
	if bb > 0 {
		p.rect(b.X, b.Y+b.H-bb, b.W, bb, col)
	}
	if bl > 0 {
		p.rect(b.X, b.Y+bt, bl, b.H-bt-bb, col)
	}
	if br > 0 {
		p.rect(b.X+b.W-br, b.Y+bt, br, b.H-bt-bb, col)
	}
}
