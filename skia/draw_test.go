package skia

import (
	"image"
	"image/color"
	"testing"
)

var (
	red  = color.NRGBA{255, 0, 0, 255}
	blue = color.NRGBA{0, 0, 255, 255}
)

func TestFillWithOffsetBounds(t *testing.T) {
	// A destination whose Min is not the origin, as when painting a
	// scrolled viewport.
	dst := image.NewNRGBA(image.Rect(10, 100, 20, 110))
	FillRect(dst, 0, 0, 12, 102, red) // covers (10..12, 100..102)
	if dst.NRGBAAt(10, 100) != red || dst.NRGBAAt(11, 101) != red {
		t.Fatal("pixels inside the rect")
	}
	if dst.NRGBAAt(12, 100) == red || dst.NRGBAAt(10, 102) == red {
		t.Fatal("pixels outside the rect")
	}
	Fill(dst, image.Rect(0, 0, 1000, 1000), blue)
	if dst.NRGBAAt(19, 109) != blue {
		t.Fatal("fill clips to bounds")
	}
}

func TestBlend(t *testing.T) {
	dst := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	Fill(dst, dst.Bounds(), color.NRGBA{0, 0, 0, 255})
	FillRect(dst, 0, 0, 1, 1, color.NRGBA{255, 255, 255, 128})
	if got := dst.NRGBAAt(0, 0); got.R < 126 || got.R > 130 || got.A != 255 {
		t.Fatalf("half white over black: %+v", got)
	}
	clear := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	FillRect(clear, 0, 0, 1, 1, color.NRGBA{10, 20, 30, 40})
	if got := clear.NRGBAAt(0, 0); got != (color.NRGBA{10, 20, 30, 40}) {
		t.Fatalf("over transparent keeps the source: %+v", got)
	}
}

func checker(w, h int) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := red
			if x >= w/2 {
				c = blue
			}
			img.SetNRGBA(x, y, c)
		}
	}
	return img
}

func TestDrawImageExactCopyWithOffsets(t *testing.T) {
	src := checker(4, 2)
	dst := image.NewNRGBA(image.Rect(100, 50, 110, 60))
	// Only the right 2 columns of the image are visible.
	DrawImage(dst, image.Rect(98, 50, 102, 52), src)
	if dst.NRGBAAt(100, 50) != blue || dst.NRGBAAt(101, 51) != blue {
		t.Fatalf("visible half should be the blue half: %+v", dst.NRGBAAt(100, 50))
	}
	if dst.NRGBAAt(102, 50).A != 0 {
		t.Fatal("drew outside r")
	}
}

func TestDrawImagePartlyVisibleKeepsScale(t *testing.T) {
	src := checker(2, 2)
	dst := image.NewNRGBA(image.Rect(0, 0, 10, 10))
	// Scaled to 20x10 with only the left half on screen: everything visible
	// is the red (left) half, not a squashed copy of the whole image.
	DrawImage(dst, image.Rect(0, 0, 20, 10), src)
	if got := dst.NRGBAAt(2, 5); got != red {
		t.Fatalf("left %+v", got)
	}
	// Squashed, x=8 would be in the blue half. Scaled correctly it is still
	// mostly red (bilinear blending only starts near the image center).
	if got := dst.NRGBAAt(8, 5); got.R <= got.B {
		t.Fatalf("right edge of the visible part should still be mostly red: %+v", got)
	}
}

func TestDrawImageTransparentSourceComposites(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	src.SetNRGBA(0, 0, red) // pixel (1,0) stays transparent
	dst := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	Fill(dst, dst.Bounds(), blue)
	DrawImage(dst, dst.Bounds(), src)
	if dst.NRGBAAt(0, 0) != red || dst.NRGBAAt(1, 0) != blue {
		t.Fatalf("got %+v %+v", dst.NRGBAAt(0, 0), dst.NRGBAAt(1, 0))
	}
}
