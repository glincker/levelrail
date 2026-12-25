package preview

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"testing"
)

func comparePage(t *testing.T, w, h, quality int, blocks ...image.Rectangle) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(0, 0, w, 32), image.NewUniform(color.RGBA{R: 30, G: 60, B: 160, A: 255}), image.Point{}, draw.Src)
	for _, b := range blocks {
		draw.Draw(img, b, image.NewUniform(color.Black), image.Point{}, draw.Src)
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestComparePictures(t *testing.T) {
	base := comparePage(t, 320, 200, 80)

	t.Run("a new block is found where it is", func(t *testing.T) {
		got, err := ComparePictures(base, comparePage(t, 320, 200, 80, image.Rect(160, 96, 240, 144)), 24)
		if err != nil {
			t.Fatal(err)
		}
		if want := 80.0 * 48 / (320 * 200); got.Ratio < want*0.9 || got.Ratio > want*1.2 {
			t.Fatalf("ratio = %v, want about %v", got.Ratio, want)
		}
		if len(got.Areas) != 1 || got.Areas[0] != (Area{X: 0.5, Y: 0.48, Width: 0.25, Height: 0.24}) {
			t.Fatalf("areas = %+v", got.Areas)
		}
	})

	t.Run("compression noise is not a change", func(t *testing.T) {
		got, err := ComparePictures(base, comparePage(t, 320, 200, 45), 24)
		if err != nil {
			t.Fatal(err)
		}
		if got.Ratio > 0.01 || len(got.Areas) != 0 {
			t.Fatalf("got %+v, want no change", got)
		}
	})

	t.Run("a taller page counts its extra rows", func(t *testing.T) {
		got, err := ComparePictures(base, comparePage(t, 320, 400, 80), 24)
		if err != nil {
			t.Fatal(err)
		}
		if got.Ratio < 0.49 || got.Ratio > 0.52 || len(got.Areas) != 1 {
			t.Fatalf("got %+v, want the lower half", got)
		}
	})

	t.Run("oversized picture is refused before decoding", func(t *testing.T) {
		if _, err := ComparePictures(base, comparePage(t, 4096, 1040, 30), 24); !errors.Is(err, ErrTooLarge) {
			t.Fatalf("err = %v, want ErrTooLarge", err)
		}
	})
}
