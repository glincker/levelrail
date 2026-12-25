package api

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

var testAvatarLimits = avatarLimits{maxDim: 4096, maxPixels: 1 << 20, size: 256, small: 96, timeout: 5 * time.Second}

func solid(w, h int, c color.Color) *image.RGBA {
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			m.Set(x, y, c)
		}
	}
	return m
}

func encodeJPEG(t *testing.T, m image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, m, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestMakeAvatar_StoresTwoSmallSquares(t *testing.T) {
	got, prob := makeAvatar(context.Background(), encodeJPEG(t, solid(900, 600, color.RGBA{200, 30, 30, 255})), testAvatarLimits)
	if prob != nil {
		t.Fatal(prob.msg)
	}
	for name, c := range map[string]struct {
		raw  []byte
		side int
	}{"large": {got.Bytes, 256}, "small": {got.Small, 96}} {
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(c.raw))
		if err != nil || cfg.Width != c.side || cfg.Height != c.side {
			t.Errorf("%s = %dx%d %v, want a %d square", name, cfg.Width, cfg.Height, err, c.side)
		}
	}
	if got.Mime != imageMimeJPEG {
		t.Errorf("mime = %s", got.Mime)
	}

	// Transparency keeps PNG, and a small picture is never enlarged.
	var b bytes.Buffer
	_ = png.Encode(&b, solid(40, 20, color.NRGBA{0, 0, 255, 90}))
	got, prob = makeAvatar(context.Background(), b.Bytes(), testAvatarLimits)
	if prob != nil || got.Mime != imageMimePNG {
		t.Fatalf("transparent = %v %s", prob, got.Mime)
	}
	if cfg, _ := png.DecodeConfig(bytes.NewReader(got.Bytes)); cfg.Width != 20 {
		t.Errorf("width = %d, want 20", cfg.Width)
	}
}

func TestMakeAvatar_GIFUsesFirstFrame(t *testing.T) {
	pal := color.Palette{color.RGBA{0, 200, 0, 255}, color.RGBA{200, 0, 0, 255}}
	first, second := image.NewPaletted(image.Rect(0, 0, 8, 8), pal), image.NewPaletted(image.Rect(0, 0, 8, 8), pal)
	for i := range second.Pix {
		second.Pix[i] = 1
	}
	var b bytes.Buffer
	if err := gif.EncodeAll(&b, &gif.GIF{Image: []*image.Paletted{first, second}, Delay: []int{1, 1}}); err != nil {
		t.Fatal(err)
	}
	got, prob := makeAvatar(context.Background(), b.Bytes(), testAvatarLimits)
	if prob != nil {
		t.Fatal(prob.msg)
	}
	m, err := jpeg.Decode(bytes.NewReader(got.Bytes))
	if err != nil {
		t.Fatal(err)
	}
	if r, g, _, _ := m.At(4, 4).RGBA(); g <= r {
		t.Errorf("not the first frame: r %d g %d", r, g)
	}
}

// pngHeader is a tiny file that only claims to be w by h.
func pngHeader(w, h uint32) []byte {
	ihdr := append([]byte("IHDR"), make([]byte, 13)...)
	binary.BigEndian.PutUint32(ihdr[4:], w)
	binary.BigEndian.PutUint32(ihdr[8:], h)
	ihdr[12], ihdr[13] = 8, 6
	out := append([]byte("\x89PNG\r\n\x1a\n"), 0, 0, 0, 13)
	out = append(out, ihdr...)
	return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(ihdr))
}

func TestMakeAvatar_Rejects(t *testing.T) {
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	good := encodeJPEG(t, solid(20, 20, color.White))
	for name, c := range map[string]struct {
		ctx  context.Context
		raw  []byte
		code string
	}{
		"declared side too large": {context.Background(), pngHeader(60000, 60000), errCodeImageDimensions},
		"too many pixels":         {context.Background(), pngHeader(4000, 4000), errCodeImageDimensions},
		"truncated":               {context.Background(), pngHeader(20, 20), errCodeImageInvalid},
		"svg":                     {context.Background(), []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`), errCodeImageUnsupported},
		"empty":                   {context.Background(), nil, errCodeImageInvalid},
	} {
		if _, prob := makeAvatar(c.ctx, c.raw, testAvatarLimits); prob == nil || prob.code != c.code {
			t.Errorf("%s = %+v, want %s", name, prob, c.code)
		}
	}
	if _, prob := makeAvatar(ended, good, testAvatarLimits); prob == nil {
		t.Error("decoded after the deadline")
	}
}

func TestMakeAvatar_AppliesOrientationAndDropsMetadata(t *testing.T) {
	// Left half red, right half blue; orientation 6 turns the left side to the top.
	src := solid(64, 64, color.RGBA{0, 0, 220, 255})
	for y := range 64 {
		for x := range 32 {
			src.Set(x, y, color.RGBA{220, 0, 0, 255})
		}
	}
	plain := encodeJPEG(t, src)
	exif := []byte("Exif\x00\x00MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00\x06\x00\x00SECRETGPS")
	seg := binary.BigEndian.AppendUint16([]byte{0xFF, 0xE1}, uint16(len(exif)+2)) //nolint:gosec // short literal
	raw := append(append(append([]byte{}, plain[:2]...), append(seg, exif...)...), plain[2:]...)

	got, prob := makeAvatar(context.Background(), raw, testAvatarLimits)
	if prob != nil {
		t.Fatal(prob.msg)
	}
	if bytes.Contains(got.Bytes, []byte("SECRETGPS")) || bytes.Contains(got.Bytes, []byte("Exif")) {
		t.Error("metadata survived")
	}
	m, _ := jpeg.Decode(bytes.NewReader(got.Bytes))
	if r, _, b, _ := m.At(56, 6).RGBA(); r <= b {
		t.Errorf("top right is not red: r %d b %d", r, b)
	}
	if r, _, b, _ := m.At(6, 56).RGBA(); b <= r {
		t.Errorf("bottom left is not blue: r %d b %d", r, b)
	}
}

func TestJPEGOrientation_MalformedIsUpright(t *testing.T) {
	for _, raw := range []string{"", "\xff\xd8", "\xff\xd8\xff\xe1\x00", "\xff\xd8\xff\xe1\x00\x01", "\xff\xd8\xff\xe1\x00\x0aExif\x00\x00MM",
		"\xff\xd8\xff\xe1\x00\x10Exif\x00\x00II\x2a\x00\xff\xff\xff\xff"} {
		if got := jpegOrientation([]byte(raw)); got != 1 {
			t.Errorf("%q = %d", raw, got)
		}
	}
}

func avatarGet(t *testing.T, f *teamFixture, path, etag, role string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, path, nil)
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	req.AddCookie(f.cookies[role])
	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, req)
	return rec
}

func TestAvatar_VersionedURLIsImmutable(t *testing.T) {
	f := newTeamFixture(t)
	dev := store.TeamRoleDeveloper
	rec := imgDo(t, f, http.MethodPut, "/api/v1/account/avatar", encodeJPEG(t, solid(400, 400, color.White)), "image/jpeg", dev)
	var put struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &put); err != nil || put.URL == "" {
		t.Fatalf("PUT = %d %s", rec.Code, rec.Body.String())
	}
	base, _, _ := strings.Cut(put.URL, "?")

	large := avatarGet(t, f, put.URL, "", store.TeamRoleViewer)
	if cc := large.Header().Get("Cache-Control"); large.Code != http.StatusOK || cc != imageCacheForever {
		t.Errorf("versioned = %d %q", large.Code, cc)
	}
	for _, p := range []string{base, base + "?v=stale"} {
		if cc := avatarGet(t, f, p, "", dev).Header().Get("Cache-Control"); cc != imageCacheRevalidate {
			t.Errorf("%s cache = %q", p, cc)
		}
	}
	small := avatarGet(t, f, put.URL+"&size=small", "", dev)
	if small.Body.Len() >= large.Body.Len() || small.Header().Get("ETag") == large.Header().Get("ETag") {
		t.Errorf("small copy: %d bytes against %d, etag %s", small.Body.Len(), large.Body.Len(), small.Header().Get("ETag"))
	}
	if rec := avatarGet(t, f, base+"?size=small", small.Header().Get("ETag"), dev); rec.Code != http.StatusNotModified || rec.Body.Len() != 0 {
		t.Errorf("revalidation = %d", rec.Code)
	}
	var sess sessionInfoResponse
	if err := json.Unmarshal(avatarGet(t, f, "/api/v1/auth/session", "", dev).Body.Bytes(), &sess); err != nil || !strings.HasSuffix(put.URL, "?v="+sess.AvatarVersion) {
		t.Errorf("session version %q does not match %s", sess.AvatarVersion, put.URL)
	}
}

func TestAvatar_HourlyLimitIsPerUser(t *testing.T) {
	f := newTeamFixture(t)
	env := map[string]string{"APP_ACCOUNT_AVATAR_CHANGES_PER_HOUR": "2"}
	f.rt.runtimeSettings = runtimesettings.New(f.db, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	put := func(role string) *httptest.ResponseRecorder {
		return imgDo(t, f, http.MethodPut, "/api/v1/account/avatar", orgPNG(t, 8, 8), "image/png", role)
	}
	for range 2 {
		if rec := put(store.TeamRoleDeveloper); rec.Code != http.StatusOK {
			t.Fatalf("PUT = %d %s", rec.Code, rec.Body.String())
		}
	}
	if rec := put(store.TeamRoleDeveloper); rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Errorf("third = %d", rec.Code)
	}
	if rec := importPost(t, f, "/api/v1/account/avatar/import", "https://img.example/a.png", store.TeamRoleDeveloper); rec.Code != http.StatusTooManyRequests {
		t.Errorf("import shares the budget: %d", rec.Code)
	}
	if rec := put(store.TeamRoleViewer); rec.Code != http.StatusOK {
		t.Errorf("another user = %d", rec.Code)
	}
}
