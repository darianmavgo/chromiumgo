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

// Paint rasterizes the whole document. The image is at least minWidth CSS
// pixels wide and tall enough for the border box, including overflow.
func Paint(root *layout.Box, minWidth float64) *image.NRGBA {
	w, h := Extent(root, minWidth)
	return PaintRect(root, image.Rect(0, 0, w, h))
}

// Extent is the document size in whole pixels: at least minWidth wide and
// large enough for every box, line, and run.
func Extent(root *layout.Box, minWidth float64) (int, int) {
	w, h := 1.0, 1.0
	if minWidth > w {
		w = minWidth
	}
	extent(root, &w, &h)
	return int(math.Ceil(w)), int(math.Ceil(h))
}

// PaintRect paints only the document area r, such as the viewport at the
// current scroll offset. The result's Bounds() is r, so its pixel (x, y) is
// document point (x, y); everything outside r is clipped.
func PaintRect(root *layout.Box, r image.Rectangle) *image.NRGBA {
	if r.Empty() {
		r = image.Rect(r.Min.X, r.Min.Y, r.Min.X+1, r.Min.Y+1)
	}
	dst := image.NewNRGBA(r)
	skia.Fill(dst, dst.Bounds(), pageBackground(root))
	paintBox(dst, root)
	return dst
}

func extent(b *layout.Box, w, h *float64) {
	if b == nil {
		return
	}
	if b.X+b.W > *w {
		*w = b.X + b.W
	}
	if b.Y+b.H > *h {
		*h = b.Y + b.H
	}
	for _, ln := range b.Lines {
		if ln.Y+ln.H > *h {
			*h = ln.Y + ln.H
		}
		for _, r := range ln.Runs {
			if r.X+r.W > *w {
				*w = r.X + r.W
			}
		}
	}
	for _, c := range b.Children {
		extent(c, w, h)
	}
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

func paintBox(dst *image.NRGBA, b *layout.Box) {
	if b == nil {
		return
	}
	if b.Style != nil && b.Style.HasBG {
		skia.FillRect(dst, b.X, b.Y, b.W, b.H, b.Style.Background)
	}
	paintBorder(dst, b)
	if b.Image != nil && b.ContentW > 0 && b.ContentH > 0 {
		x0 := int(math.Floor(b.X + b.BorderW[3] + b.Pad[3]))
		y0 := int(math.Floor(b.Y + b.BorderW[0] + b.Pad[0]))
		x1 := x0 + int(math.Round(b.ContentW))
		y1 := y0 + int(math.Round(b.ContentH))
		skia.DrawImage(dst, image.Rect(x0, y0, x1, y1), b.Image)
	}
	clip := dst.Bounds()
	for _, ln := range b.Lines {
		if ln.Y > float64(clip.Max.Y) || ln.Y+ln.H < float64(clip.Min.Y) {
			continue
		}
		for _, r := range ln.Runs {
			if r.Img != nil {
				skia.DrawImage(dst, image.Rect(int(math.Floor(r.X)), int(math.Floor(ln.Y)), int(math.Ceil(r.X+r.ImgW)), int(math.Ceil(ln.Y+r.ImgH))), r.Img)
				continue
			}
			if r.Text != "" {
				skia.DrawText(dst, r.Face, r.Text, r.X, ln.Baseline, r.Color)
			}
		}
	}
	for _, c := range b.Children {
		paintBox(dst, c)
	}
}

func paintBorder(dst *image.NRGBA, b *layout.Box) {
	if b.Style == nil {
		return
	}
	col := b.Style.BorderColor
	if col.A == 0 {
		return
	}
	bt, br, bb, bl := b.BorderW[0], b.BorderW[1], b.BorderW[2], b.BorderW[3]
	if bt > 0 {
		skia.FillRect(dst, b.X, b.Y, b.W, bt, col)
	}
	if bb > 0 {
		skia.FillRect(dst, b.X, b.Y+b.H-bb, b.W, bb, col)
	}
	if bl > 0 {
		skia.FillRect(dst, b.X, b.Y+bt, bl, b.H-bt-bb, col)
	}
	if br > 0 {
		skia.FillRect(dst, b.X+b.W-br, b.Y+bt, br, b.H-bt-bb, col)
	}
}
