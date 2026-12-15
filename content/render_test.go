package content

import (
	"context"
	"image"
	"image/color"
	"path/filepath"
	"testing"
)

func TestRenderSamplePage(t *testing.T) {
	page := filepath.Join("..", "examples", "hello", "index.html")
	res, err := Render(context.Background(), page, Options{ViewportWidth: 800})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Warnings) > 0 {
		t.Fatalf("warnings: %v", res.Warnings)
	}
	img := res.Image
	if img.Bounds().Dx() < 800 || img.Bounds().Dy() < 200 {
		t.Fatalf("bounds %v", img.Bounds())
	}
	for _, c := range []color.NRGBA{
		{15, 23, 42, 255},    // page background
		{30, 41, 59, 255},    // card
		{22, 32, 51, 255},    // accent card
		{244, 63, 94, 255},   // mark.png
		{251, 191, 36, 255},  // mark accent
		{11, 18, 32, 255},    // wasm clear
		{125, 211, 252, 255}, // wasm bar
		{229, 57, 53, 255},   // wasm red
		{255, 196, 0, 255},   // wasm gold
	} {
		if !hasExact(img, c) {
			t.Fatalf("missing color %+v", c)
		}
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
