package skia

import (
	"image"
	"image/color"
	"image/draw"
	"math"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
)

// Fill paints r with c. Opaque colors replace pixels; others are blended.
func Fill(dst *image.NRGBA, r image.Rectangle, c color.NRGBA) {
	if dst == nil || c.A == 0 {
		return
	}
	r = r.Intersect(dst.Bounds())
	fillPixels(dst, r.Min.X, r.Min.Y, r.Max.X, r.Max.Y, c)
}

// FillRect paints an axis-aligned rectangle in CSS pixel coordinates.
func FillRect(dst *image.NRGBA, x, y, w, h float64, c color.NRGBA) {
	if dst == nil || w <= 0 || h <= 0 || c.A == 0 {
		return
	}
	fillPixels(dst, int(math.Floor(x)), int(math.Floor(y)), int(math.Ceil(x+w)), int(math.Ceil(y+h)), c)
}

func fillPixels(dst *image.NRGBA, x0, y0, x1, y1 int, c color.NRGBA) {
	b := dst.Bounds()
	if x0 < b.Min.X {
		x0 = b.Min.X
	}
	if y0 < b.Min.Y {
		y0 = b.Min.Y
	}
	if x1 > b.Max.X {
		x1 = b.Max.X
	}
	if y1 > b.Max.Y {
		y1 = b.Max.Y
	}
	if x0 >= x1 || y0 >= y1 {
		return
	}
	for y := y0; y < y1; y++ {
		row := dst.Pix[y*dst.Stride:]
		for x := x0; x < x1; x++ {
			i := x * 4
			if c.A == 255 {
				row[i] = c.R
				row[i+1] = c.G
				row[i+2] = c.B
				row[i+3] = 255
				continue
			}
			a := int(c.A)
			inv := 255 - a
			row[i] = uint8((int(c.R)*a + int(row[i])*inv) / 255)
			row[i+1] = uint8((int(c.G)*a + int(row[i+1])*inv) / 255)
			row[i+2] = uint8((int(c.B)*a + int(row[i+2])*inv) / 255)
			row[i+3] = 255
		}
	}
}

// DrawImage scales src into r. Equal sizes are copied so canvas pixels stay exact.
// Other sizes use bilinear filtering from golang.org/x/image/draw.
func DrawImage(dst *image.NRGBA, r image.Rectangle, src image.Image) {
	if dst == nil || src == nil {
		return
	}
	r = r.Intersect(dst.Bounds())
	if r.Empty() {
		return
	}
	sb := src.Bounds()
	if sb.Empty() {
		return
	}
	if sb.Dx() == r.Dx() && sb.Dy() == r.Dy() {
		if sn, ok := src.(*image.NRGBA); ok {
			for y := 0; y < r.Dy(); y++ {
				copy(dst.Pix[(r.Min.Y+y)*dst.Stride+r.Min.X*4:(r.Min.Y+y)*dst.Stride+(r.Min.X+r.Dx())*4],
					sn.Pix[(sb.Min.Y+y)*sn.Stride+sb.Min.X*4:(sb.Min.Y+y)*sn.Stride+(sb.Min.X+sb.Dx())*4])
			}
			return
		}
		draw.Draw(dst, r, src, sb.Min, draw.Src)
		return
	}
	tmp := image.NewNRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	xdraw.BiLinear.Scale(tmp, tmp.Bounds(), src, sb, draw.Src, nil)
	draw.Draw(dst, r, tmp, image.Point{}, draw.Src)
}

// DrawText draws s with its baseline at (x, baseline), matching GoFar's
// glyph loop in engine/fonts.go (x/image/font masks, no hinting).
func DrawText(dst *image.NRGBA, face *Face, s string, x, baseline float64, col color.NRGBA) {
	if dst == nil || face == nil || face.Face == nil || s == "" || col.A == 0 {
		return
	}
	d := &font.Drawer{
		Dst:  dst,
		Src:  image.NewUniform(col),
		Face: face.Face,
		Dot: fixed.Point26_6{
			X: fixed.Int26_6(math.Round(x * 64)),
			Y: fixed.Int26_6(math.Round(baseline * 64)),
		},
	}
	d.DrawString(s)
}
