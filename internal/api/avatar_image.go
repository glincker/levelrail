package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	imageMimeGIF      = "image/gif"
	avatarJPEGQuality = 88
	exifOrientation   = 0x0112
	exifMaxEntries    = 64
)

// avatarDecodeSlot lets one photo be decoded at a time, so many callers cannot add up their pixel buffers.
var avatarDecodeSlot = make(chan struct{}, 1)

type avatarLimits struct {
	maxDim    int
	maxPixels int
	size      int
	small     int
	timeout   time.Duration
}

func (rt *Router) avatarLimits(ctx context.Context, dimKey string) avatarLimits {
	// ref: ac68ba1b4db0
	s := rt.runtimeSettings
	return avatarLimits{
		maxDim:    s.Int(ctx, dimKey),
		maxPixels: s.Int(ctx, runtimesettings.KeyAccountAvatarMaxPixels),
		size:      s.Int(ctx, runtimesettings.KeyAccountAvatarSize),
		small:     s.Int(ctx, runtimesettings.KeyAccountAvatarSmallSize),
		timeout:   s.Duration(ctx, runtimesettings.KeyProfileImageTimeout),
	}
}

// deadlineReader fails once ctx ends, which stops a decoder fed a crafted slow file.
type deadlineReader struct {
	ctx context.Context
	r   io.Reader
}

func (d deadlineReader) Read(p []byte) (int, error) {
	if err := d.ctx.Err(); err != nil {
		return 0, err
	}
	return d.r.Read(p)
}

// makeAvatar turns untrusted bytes into the stored pair of square images. Type and size come from the
// bytes and the header, before any pixel is decoded; re-encoding drops every kind of metadata.
func makeAvatar(ctx context.Context, raw []byte, lim avatarLimits) (store.OrgAvatar, *imageProblem) {
	invalid := &imageProblem{http.StatusBadRequest, errCodeImageInvalid, "the image could not be read"}
	if len(raw) == 0 {
		return store.OrgAvatar{}, &imageProblem{http.StatusBadRequest, errCodeImageInvalid, "the image is empty"}
	}
	var config func(io.Reader) (image.Config, error)
	var decode func(io.Reader) (image.Image, error)
	orientation := 1
	switch http.DetectContentType(raw[:min(imageSniffBytes, len(raw))]) {
	case imageMimePNG:
		config, decode = png.DecodeConfig, png.Decode
	case imageMimeJPEG:
		config, decode = jpeg.DecodeConfig, jpeg.Decode
		orientation = jpegOrientation(raw)
	case imageMimeGIF:
		config, decode = gif.DecodeConfig, gif.Decode // gif.Decode stops after the first frame
	default:
		return store.OrgAvatar{}, &imageProblem{http.StatusUnsupportedMediaType, errCodeImageUnsupported, "only PNG, JPEG and GIF images are accepted"}
	}
	cfg, err := config(bytes.NewReader(raw))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return store.OrgAvatar{}, invalid
	}
	if cfg.Width > lim.maxDim || cfg.Height > lim.maxDim {
		return store.OrgAvatar{}, &imageProblem{http.StatusBadRequest, errCodeImageDimensions, fmt.Sprintf("the image is larger than %d by %d pixels", lim.maxDim, lim.maxDim)}
	}
	if int64(cfg.Width)*int64(cfg.Height) > int64(lim.maxPixels) {
		return store.OrgAvatar{}, &imageProblem{http.StatusBadRequest, errCodeImageDimensions, fmt.Sprintf("the image has more than %d pixels", lim.maxPixels)}
	}

	ctx, cancel := context.WithTimeout(ctx, lim.timeout)
	defer cancel()
	select {
	case avatarDecodeSlot <- struct{}{}:
		defer func() { <-avatarDecodeSlot }()
	case <-ctx.Done():
		return store.OrgAvatar{}, &imageProblem{http.StatusServiceUnavailable, errCodeImageImportBusy, "the server is busy with other images; try again in a moment"}
	}
	src, err := decode(deadlineReader{ctx, bytes.NewReader(raw)})
	if err != nil {
		return store.OrgAvatar{}, invalid
	}
	pix, ok := src.(image.RGBA64Image)
	if !ok || src.Bounds().Empty() {
		return store.OrgAvatar{}, invalid
	}
	large := orientSquare(squareThumb(pix, lim.size), orientation)
	small := squareThumb(large, min(lim.small, lim.size))

	out := store.OrgAvatar{Mime: imageMimeJPEG}
	encode := func(w io.Writer, m image.Image) error {
		return jpeg.Encode(w, m, &jpeg.Options{Quality: avatarJPEGQuality})
	}
	if !large.Opaque() {
		out.Mime, encode = imageMimePNG, png.Encode
	}
	var lb, sb bytes.Buffer
	if encode(&lb, large) != nil || encode(&sb, small) != nil {
		return store.OrgAvatar{}, &imageProblem{http.StatusBadRequest, errCodeImageInvalid, "the image could not be re-encoded"}
	}
	out.Bytes, out.Small = lb.Bytes(), sb.Bytes()
	h := sha256.New()
	_, _ = h.Write(out.Bytes)
	_, _ = h.Write(out.Small)
	out.SHA = hex.EncodeToString(h.Sum(nil))
	return out, nil
}

// squareThumb center-crops to a square and averages source pixels down to at most size per side; it never enlarges.
func squareThumb(src image.RGBA64Image, size int) *image.RGBA {
	b := src.Bounds()
	side := min(b.Dx(), b.Dy())
	x0, y0 := b.Min.X+(b.Dx()-side)/2, b.Min.Y+(b.Dy()-side)/2
	size = min(size, side)
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	for dy := range size {
		top, bottom := y0+dy*side/size, y0+(dy+1)*side/size
		for dx := range size {
			left, right := x0+dx*side/size, x0+(dx+1)*side/size
			var r, g, bl, a, n uint64
			for y := top; y < bottom; y++ {
				for x := left; x < right; x++ {
					c := src.RGBA64At(x, y)
					r, g, bl, a = r+uint64(c.R), g+uint64(c.G), bl+uint64(c.B), a+uint64(c.A)
					n++
				}
			}
			avg := func(v uint64) uint8 { return uint8(v / n >> 8) } //nolint:gosec // a 16-bit mean shifted to 8 bits
			dst.SetRGBA(dx, dy, color.RGBA{R: avg(r), G: avg(g), B: avg(bl), A: avg(a)})
		}
	}
	return dst
}

// orientSquare applies an EXIF orientation, which would otherwise be lost with the metadata.
func orientSquare(src *image.RGBA, orientation int) *image.RGBA {
	if orientation < 2 || orientation > 8 {
		return src
	}
	last := src.Bounds().Dx() - 1
	dst := image.NewRGBA(src.Bounds())
	for y := 0; y <= last; y++ {
		for x := 0; x <= last; x++ {
			sx, sy := x, y
			switch orientation {
			case 2:
				sx = last - x
			case 3:
				sx, sy = last-x, last-y
			case 4:
				sy = last - y
			case 5:
				sx, sy = y, x
			case 6:
				sx, sy = y, last-x
			case 7:
				sx, sy = last-y, last-x
			case 8:
				sx, sy = last-y, x
			}
			dst.SetRGBA(x, y, src.RGBAAt(sx, sy))
		}
	}
	return dst
}

// jpegOrientation reads the EXIF orientation (1 to 8) and answers 1 for anything missing or malformed.
func jpegOrientation(raw []byte) int {
	for i := 2; i+4 <= len(raw) && raw[i] == 0xFF && raw[i+1] != 0xDA; {
		size := int(binary.BigEndian.Uint16(raw[i+2:]))
		end := i + 2 + size
		if size < 2 || end > len(raw) {
			return 1
		}
		if body, ok := bytes.CutPrefix(raw[i+4:end], []byte("Exif\x00\x00")); ok && raw[i+1] == 0xE1 {
			return tiffOrientation(body)
		}
		i = end
	}
	return 1
}

func tiffOrientation(t []byte) int {
	if len(t) < 8 {
		return 1
	}
	var order binary.ByteOrder = binary.BigEndian
	if t[0] == 'I' {
		order = binary.LittleEndian
	}
	ifd := uint64(order.Uint32(t[4:]))
	if ifd+2 > uint64(len(t)) {
		return 1
	}
	entries := t[ifd+2:]
	for n := min(int(order.Uint16(t[ifd:])), exifMaxEntries); n > 0 && len(entries) >= 12; n-- {
		if order.Uint16(entries) == exifOrientation {
			if v := int(order.Uint16(entries[8:])); v >= 1 && v <= 8 {
				return v
			}
			return 1
		}
		entries = entries[12:]
	}
	return 1
}
