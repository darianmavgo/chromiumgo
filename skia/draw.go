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
		row := dst.Pix[dst.PixOffset(x0, y):dst.PixOffset(x1, y)]
		for i := 0; i < len(row); i += 4 {
			if c.A == 255 {
				row[i] = c.R
				row[i+1] = c.G
				row[i+2] = c.B
				row[i+3] = 255
				continue
			}
			blend(row[i:i+4], c)
		}
	}
}

// blend composites c over the NRGBA pixel px (source-over).
func blend(px []uint8, c color.NRGBA) {
	sa := int(c.A)
	if sa == 0 {
		return
	}
	da := int(px[3])
	if sa == 255 || da == 0 {
		px[0], px[1], px[2], px[3] = c.R, c.G, c.B, c.A
		return
	}
	// Straight alpha: out_a = sa + da(1-sa); out_c = (c*sa + d*da*(1-sa)) / out_a.
	inv := 255 - sa
	oa := sa*255 + da*inv // scaled by 255
	px[0] = uint8((int(c.R)*sa*255 + int(px[0])*da*inv + oa/2) / oa)
	px[1] = uint8((int(c.G)*sa*255 + int(px[1])*da*inv + oa/2) / oa)
	px[2] = uint8((int(c.B)*sa*255 + int(px[2])*da*inv + oa/2) / oa)
	px[3] = uint8((oa + 127) / 255)
}

// DrawImage scales src into r, compositing over what is already there.
// r is the image's full destination rectangle in dst's coordinates; only
// the part inside dst.Bounds() is written, so a partly visible image keeps
// its scale. Same-size NRGBA sources are copied pixel for pixel so canvas
// colors stay exact. Other sizes use bilinear filtering from
// golang.org/x/image/draw.
func DrawImage(dst *image.NRGBA, r image.Rectangle, src image.Image) {
	if dst == nil || src == nil || r.Empty() {
		return
	}
	sb := src.Bounds()
	if sb.Empty() {
		return
	}
	vis := r.Intersect(dst.Bounds())
	if vis.Empty() {
		return
	}
	if sb.Dx() == r.Dx() && sb.Dy() == r.Dy() {
		if sn, ok := src.(*image.NRGBA); ok {
			for y := vis.Min.Y; y < vis.Max.Y; y++ {
				sy := sb.Min.Y + y - r.Min.Y
				sx := sb.Min.X + vis.Min.X - r.Min.X
				srow := sn.Pix[sn.PixOffset(sx, sy) : sn.PixOffset(sx, sy)+vis.Dx()*4]
				drow := dst.Pix[dst.PixOffset(vis.Min.X, y):dst.PixOffset(vis.Max.X, y)]
				for i := 0; i < len(srow); i += 4 {
					blend(drow[i:i+4], color.NRGBA{srow[i], srow[i+1], srow[i+2], srow[i+3]})
				}
			}
			return
		}
		draw.Draw(dst, vis, src, sb.Min.Add(vis.Min.Sub(r.Min)), draw.Over)
		return
	}
	// The scaler maps all of sb onto r and clips to dst's bounds itself.
	xdraw.BiLinear.Scale(dst, r, src, sb, draw.Over, nil)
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
