package preview

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"math"
	"sort"
)

const (
	// compareCell is the grid step in pixels that changed areas snap to.
	compareCell = 16
	// compareCellShare is the part of a cell that must differ, so compression
	// noise along an edge never marks an area.
	compareCellShare = 0.05
	maxCompareAreas  = 12
	maxComparePixels = 4 << 20
)

// ErrTooLarge means a picture has more pixels than a comparison may decode.
var ErrTooLarge = errors.New("preview: picture is too large to compare")

// Area is a changed rectangle as fractions of the compared picture, 0 to 1.
type Area struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// Comparison is how much two pictures differ.
type Comparison struct {
	// Ratio is the share of pixels that differ, 0 to 1.
	Ratio float64
	// Areas are the changed regions, largest first.
	Areas []Area
}

// ComparePictures decodes two JPEG thumbnails and reports what differs.
// tolerance is the per-channel difference (0 to 255) that counts as equal.
func ComparePictures(before, after []byte, tolerance int) (Comparison, error) {
	a, err := decodeForCompare(before)
	if err != nil {
		return Comparison{}, fmt.Errorf("before: %w", err)
	}
	b, err := decodeForCompare(after)
	if err != nil {
		return Comparison{}, fmt.Errorf("after: %w", err)
	}
	w := min(a.Bounds().Dx(), b.Bounds().Dx())
	return diffPictures(downscale(a, w), downscale(b, w), tolerance), nil
}

func decodeForCompare(data []byte) (image.Image, error) {
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("preview: decode picture header: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxSourceDim || cfg.Height > maxSourceDim || cfg.Width*cfg.Height > maxComparePixels {
		return nil, ErrTooLarge
	}
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("preview: decode picture: %w", err)
	}
	return img, nil
}

// diffPictures compares two pictures of equal width. Rows only one of them has
// count as changed.
func diffPictures(a, b *image.RGBA, tolerance int) Comparison {
	w, h := a.Bounds().Dx(), max(a.Bounds().Dy(), b.Bounds().Dy())
	shared := min(a.Bounds().Dy(), b.Bounds().Dy())
	cols, rows := (w+compareCell-1)/compareCell, (h+compareCell-1)/compareCell
	counts := make([]int, cols*rows)
	total := 0
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if y < shared && samePixel(a, b, x, y, tolerance) {
				continue
			}
			counts[(y/compareCell)*cols+x/compareCell]++
			total++
		}
	}
	changed := make([]bool, len(counts))
	for i, n := range counts {
		cw := min(compareCell, w-(i%cols)*compareCell)
		ch := min(compareCell, h-(i/cols)*compareCell)
		changed[i] = float64(n) > compareCellShare*float64(cw*ch)
	}
	out := Comparison{Ratio: float64(total) / float64(w*h)}
	for _, r := range changedRects(changed, cols, rows) {
		px := image.Rect(r.Min.X*compareCell, r.Min.Y*compareCell, min(w, r.Max.X*compareCell), min(h, r.Max.Y*compareCell))
		out.Areas = append(out.Areas, Area{
			X: fraction(px.Min.X, w), Y: fraction(px.Min.Y, h),
			Width: fraction(px.Dx(), w), Height: fraction(px.Dy(), h),
		})
	}
	return out
}

func fraction(n, of int) float64 { return math.Round(float64(n)/float64(of)*1e4) / 1e4 }

func samePixel(a, b *image.RGBA, x, y, tolerance int) bool {
	i, j := a.PixOffset(x, y), b.PixOffset(x, y)
	for c := range 3 {
		d := int(a.Pix[i+c]) - int(b.Pix[j+c])
		if d > tolerance || -d > tolerance {
			return false
		}
	}
	return true
}

// changedRects groups touching changed cells into boxes, joins boxes that
// overlap and returns the largest ones first.
func changedRects(changed []bool, cols, rows int) []image.Rectangle {
	seen := make([]bool, len(changed))
	var rects []image.Rectangle
	for start := range changed {
		if !changed[start] || seen[start] {
			continue
		}
		seen[start] = true
		box := image.Rectangle{}
		for stack := []int{start}; len(stack) > 0; {
			cell := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			cx, cy := cell%cols, cell/cols
			box = box.Union(image.Rect(cx, cy, cx+1, cy+1))
			for ny := max(0, cy-1); ny <= min(rows-1, cy+1); ny++ {
				for nx := max(0, cx-1); nx <= min(cols-1, cx+1); nx++ {
					if n := ny*cols + nx; changed[n] && !seen[n] {
						seen[n] = true
						stack = append(stack, n)
					}
				}
			}
		}
		rects = append(rects, box)
	}
	rects = joinOverlapping(rects)
	sort.SliceStable(rects, func(i, j int) bool {
		return rects[i].Dx()*rects[i].Dy() > rects[j].Dx()*rects[j].Dy()
	})
	return rects[:min(len(rects), maxCompareAreas)]
}

func joinOverlapping(in []image.Rectangle) []image.Rectangle {
	var out []image.Rectangle
	for _, r := range in {
		// A joined box can reach one it missed before, so start over after each join.
		for i := 0; i < len(out); i++ {
			if out[i].Overlaps(r) {
				r = r.Union(out[i])
				out = append(out[:i], out[i+1:]...)
				i = -1
			}
		}
		out = append(out, r)
	}
	return out
}
