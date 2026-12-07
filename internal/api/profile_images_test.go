package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/netguard"
)

func imgDo(t *testing.T, f *teamFixture, method, path string, body []byte, ctype, role string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(context.Background(), method, path, bytes.NewReader(body))
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	req.AddCookie(f.cookies[role])
	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, req)
	return rec
}

func jpegBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h)), nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestProfileImages_OrgBannerRoundTripAndAuth(t *testing.T) {
	f := newTeamFixture(t)
	path := "/api/v1/organizations/" + teamA + "/banner-image"
	if rec := imgDo(t, f, http.MethodPut, path, orgPNG(t, 300, 80), "image/png", store.TeamRoleViewer); rec.Code != http.StatusForbidden {
		t.Fatalf("viewer PUT = %d, want 403", rec.Code)
	}
	if rec := imgDo(t, f, http.MethodPut, path, orgPNG(t, 300, 80), "image/png", store.TeamRoleAdmin); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "banner_image_url") {
		t.Fatalf("admin PUT = %d %s", rec.Code, rec.Body.String())
	}
	rec := imgDo(t, f, http.MethodGet, path, nil, "", store.TeamRoleViewer)
	if rec.Code != http.StatusOK || rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("Content-Security-Policy") != "default-src 'none'; sandbox" {
		t.Fatalf("GET = %d %v", rec.Code, rec.Header())
	}
	if _, _, err := image.DecodeConfig(rec.Body); err != nil {
		t.Fatalf("stored banner is not an image: %v", err)
	}
	if rec := imgDo(t, f, http.MethodDelete, path, nil, "", store.TeamRoleDeveloper); rec.Code != http.StatusForbidden {
		t.Errorf("developer DELETE = %d, want 403", rec.Code)
	}
	if rec := imgDo(t, f, http.MethodDelete, path, nil, "", store.TeamRoleAdmin); rec.Code != http.StatusNoContent {
		t.Errorf("admin DELETE = %d, want 204", rec.Code)
	}
	if rec := imgDo(t, f, http.MethodGet, path, nil, "", store.TeamRoleViewer); rec.Code != http.StatusNotFound {
		t.Errorf("GET after delete = %d, want 404", rec.Code)
	}
}

func TestProfileImages_Rejects(t *testing.T) {
	f := newTeamFixture(t)
	path := "/api/v1/organizations/" + teamA + "/banner-image"
	cases := []struct {
		name  string
		body  []byte
		ctype string
		want  int
		code  string
	}{
		{"svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`), "image/svg+xml", http.StatusUnsupportedMediaType, errCodeImageUnsupported},
		{"jpeg declared as png", jpegBytes(t, 20, 20), "image/png", http.StatusUnsupportedMediaType, errCodeImageUnsupported},
		{"png declared as jpeg", orgPNG(t, 20, 20), "image/jpeg", http.StatusUnsupportedMediaType, errCodeImageUnsupported},
		{"empty", nil, "image/png", http.StatusBadRequest, errCodeImageInvalid},
		{"huge dimensions", orgPNG(t, 4097, 2), "image/png", http.StatusBadRequest, errCodeImageDimensions},
		{"oversize", append(orgPNG(t, 20, 20), make([]byte, 1<<20+1)...), "image/png", http.StatusRequestEntityTooLarge, errCodeImageTooLarge},
	}
	for _, c := range cases {
		rec := imgDo(t, f, http.MethodPut, path, c.body, c.ctype, store.TeamRoleAdmin)
		if rec.Code != c.want || !strings.Contains(rec.Body.String(), c.code) {
			t.Errorf("%s = %d %s, want %d %s", c.name, rec.Code, rec.Body.String(), c.want, c.code)
		}
	}
	if rec := imgDo(t, f, http.MethodPut, path, jpegBytes(t, 30, 30), "image/jpeg", store.TeamRoleAdmin); rec.Code != http.StatusOK {
		t.Errorf("jpeg banner = %d %s", rec.Code, rec.Body.String())
	}
}

func TestProfileImages_UserAvatarRoundTripAndAuth(t *testing.T) {
	f := newTeamFixture(t)
	own := f.members[store.TeamRoleDeveloper].ID
	if rec := imgDo(t, f, http.MethodGet, "/api/v1/users/"+own+"/avatar", nil, "", store.TeamRoleViewer); rec.Code != http.StatusNotFound {
		t.Fatalf("no photo, gravatar off = %d, want 404", rec.Code)
	}
	if rec := imgDo(t, f, http.MethodPut, "/api/v1/account/avatar", orgPNG(t, 2000, 10), "image/png", store.TeamRoleDeveloper); rec.Code != http.StatusBadRequest {
		t.Fatalf("1024 px cap: PUT = %d %s", rec.Code, rec.Body.String())
	}
	if rec := imgDo(t, f, http.MethodPut, "/api/v1/account/avatar", orgPNG(t, 64, 64), "image/png", store.TeamRoleDeveloper); rec.Code != http.StatusOK {
		t.Fatalf("PUT = %d %s", rec.Code, rec.Body.String())
	}
	for _, p := range []string{"/api/v1/account/avatar", "/api/v1/users/" + own + "/avatar"} {
		reader := store.TeamRoleViewer
		if strings.HasPrefix(p, "/api/v1/account") {
			reader = store.TeamRoleDeveloper
		}
		rec := imgDo(t, f, http.MethodGet, p, nil, "", reader)
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Security-Policy") == "" {
			t.Errorf("GET %s = %d", p, rec.Code)
		}
	}
	// Deleting acts on the caller's own photo only: the viewer has none, so nothing of the developer's goes.
	if rec := imgDo(t, f, http.MethodDelete, "/api/v1/account/avatar", nil, "", store.TeamRoleViewer); rec.Code != http.StatusNotFound {
		t.Errorf("other user DELETE = %d, want 404", rec.Code)
	}
	if rec := imgDo(t, f, http.MethodGet, "/api/v1/users/"+own+"/avatar", nil, "", store.TeamRoleViewer); rec.Code != http.StatusOK {
		t.Errorf("photo survived other user DELETE = %d", rec.Code)
	}
	if rec := imgDo(t, f, http.MethodDelete, "/api/v1/account/avatar", nil, "", store.TeamRoleDeveloper); rec.Code != http.StatusNoContent {
		t.Errorf("own DELETE = %d, want 204", rec.Code)
	}
}

type gravatarRT struct {
	calls atomic.Int32
	host  atomic.Value
	path  atomic.Value
	body  []byte
	code  int
}

func (g *gravatarRT) RoundTrip(r *http.Request) (*http.Response, error) {
	g.calls.Add(1)
	g.host.Store(r.URL.Host)
	g.path.Store(r.URL.Path)
	h := http.Header{"Content-Type": []string{"image/png"}}
	return &http.Response{StatusCode: g.code, Header: h, Body: io.NopCloser(bytes.NewReader(g.body)), Request: r}, nil
}

func TestProfileImages_GravatarGates(t *testing.T) {
	f := newTeamFixture(t)
	u := f.members[store.TeamRoleDeveloper]
	fake := &gravatarRT{body: orgPNG(t, 8, 8), code: http.StatusOK}
	f.rt.gravatar.client = &http.Client{Transport: fake}
	path := "/api/v1/users/" + u.ID + "/avatar"
	ctx := context.Background()
	if err := f.db.SetUserPreferences(ctx, store.UserPreferences{UserID: u.ID, Gravatar: true}); err != nil {
		t.Fatal(err)
	}

	// The instance setting defaults to off: no outbound call even with the user opted in.
	if rec := imgDo(t, f, http.MethodGet, path, nil, "", store.TeamRoleViewer); rec.Code != http.StatusNotFound || fake.calls.Load() != 0 {
		t.Fatalf("setting off: %d, calls %d", rec.Code, fake.calls.Load())
	}

	env := map[string]string{"APP_PROFILE_GRAVATAR_ENABLED": "true"}
	f.rt.runtimeSettings = runtimesettings.New(f.db, func(k string) (string, bool) { v, ok := env[k]; return v, ok })

	if err := f.db.SetUserPreferences(ctx, store.UserPreferences{UserID: u.ID, Gravatar: false}); err != nil {
		t.Fatal(err)
	}
	if rec := imgDo(t, f, http.MethodGet, path, nil, "", store.TeamRoleViewer); rec.Code != http.StatusNotFound || fake.calls.Load() != 0 {
		t.Fatalf("user opted out: %d, calls %d", rec.Code, fake.calls.Load())
	}

	if err := f.db.SetUserPreferences(ctx, store.UserPreferences{UserID: u.ID, Gravatar: true}); err != nil {
		t.Fatal(err)
	}
	rec := imgDo(t, f, http.MethodGet, path, nil, "", store.TeamRoleViewer)
	if rec.Code != http.StatusOK || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("enabled: %d %v", rec.Code, rec.Header())
	}
	if host, _ := fake.host.Load().(string); host != "gravatar.com" {
		t.Errorf("host = %q", host)
	}
	if p, _ := fake.path.Load().(string); strings.Contains(p, "@") || strings.Contains(p, u.ID) || len(p) != len("/avatar/")+64 {
		t.Errorf("path leaks or is not a SHA-256 hash: %q", p)
	}
	imgDo(t, f, http.MethodGet, path, nil, "", store.TeamRoleViewer)
	if fake.calls.Load() != 1 {
		t.Errorf("second read called out again: %d", fake.calls.Load())
	}

	// An uploaded photo wins over Gravatar.
	if rec := imgDo(t, f, http.MethodPut, "/api/v1/account/avatar", orgPNG(t, 16, 16), "image/png", store.TeamRoleDeveloper); rec.Code != http.StatusOK {
		t.Fatalf("PUT = %d", rec.Code)
	}
	body := imgDo(t, f, http.MethodGet, path, nil, "", store.TeamRoleViewer).Body.Bytes()
	if cfg, _, err := image.DecodeConfig(bytes.NewReader(body)); err != nil || cfg.Width != 16 {
		t.Errorf("uploaded photo not preferred: %v %v", cfg, err)
	}
}

func TestProfileImages_GravatarNegativeCacheAndBadBody(t *testing.T) {
	var g gravatarResolver
	notFound := &gravatarRT{code: http.StatusNotFound}
	g.client = &http.Client{Transport: notFound}
	ctx := context.Background()
	for range 3 {
		if _, ok := g.lookup(ctx, strings.Repeat("a", 64), 1<<40, 4); ok {
			t.Fatal("404 served")
		}
	}
	if notFound.calls.Load() != 1 {
		t.Errorf("negative cache calls = %d, want 1", notFound.calls.Load())
	}
	html := &gravatarRT{code: http.StatusOK, body: []byte("<html><script>alert(1)</script></html>")}
	g.client = &http.Client{Transport: html}
	if _, ok := g.lookup(ctx, strings.Repeat("b", 64), 1<<40, 4); ok {
		t.Error("non-image body served")
	}
	for i := range 10 {
		g.lookup(ctx, strings.Repeat(string(rune('c'+i)), 64), 1<<40, 4)
	}
	g.mu.Lock()
	n := len(g.entries)
	g.mu.Unlock()
	if n > 4 {
		t.Errorf("cache grew to %d past its limit 4", n)
	}
}

func TestProfileImages_GravatarRedirectPolicy(t *testing.T) {
	var g gravatarResolver
	check := g.httpClient().CheckRedirect
	mk := func(u string) *http.Request {
		r, err := http.NewRequestWithContext(context.Background(), http.MethodGet, u, nil)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	via := []*http.Request{mk("https://gravatar.com/avatar/x")}
	if err := check(mk("https://secure.gravatar.com/avatar/x"), via); err != nil {
		t.Errorf("gravatar https redirect refused: %v", err)
	}
	if err := check(mk("https://evil.example/avatar/x"), via); err == nil {
		t.Error("redirect to a foreign host allowed")
	}
	if err := check(mk("http://gravatar.com/avatar/x"), via); err == nil {
		t.Error("cleartext redirect allowed")
	}
}

type importRT struct {
	body     []byte
	ctype    string
	code     int
	location string
	calls    atomic.Int32
}

func (g *importRT) RoundTrip(r *http.Request) (*http.Response, error) {
	g.calls.Add(1)
	h := http.Header{"Content-Type": []string{g.ctype}}
	if g.location != "" {
		h.Set("Location", g.location)
	}
	return &http.Response{StatusCode: g.code, Header: h, Body: io.NopCloser(bytes.NewReader(g.body)), Request: r}, nil
}

func importPost(t *testing.T, f *teamFixture, path, url, role string) *httptest.ResponseRecorder {
	t.Helper()
	return imgDo(t, f, http.MethodPost, path, []byte(`{"url":"`+url+`"}`), "application/json", role)
}

func TestProfileImages_URLImport(t *testing.T) {
	f := newTeamFixture(t)
	acct := "/api/v1/account/avatar/import"
	banner := "/api/v1/organizations/" + teamA + "/banner-image/import"
	fake := &importRT{body: orgPNG(t, 40, 40), ctype: "text/html", code: http.StatusOK}
	f.rt.imageImport.client = &http.Client{Transport: fake}

	// Happy path: declared content type is ignored, bytes are sniffed and re-encoded.
	if rec := importPost(t, f, acct, "https://img.example/a.png?token=secret", store.TeamRoleDeveloper); rec.Code != http.StatusOK {
		t.Fatalf("import = %d %s", rec.Code, rec.Body.String())
	}
	if rec := imgDo(t, f, http.MethodGet, "/api/v1/account/avatar", nil, "", store.TeamRoleDeveloper); rec.Code != http.StatusOK {
		t.Errorf("stored avatar = %d", rec.Code)
	}
	// Another user's import never touches someone else's photo.
	if rec := imgDo(t, f, http.MethodGet, "/api/v1/account/avatar", nil, "", store.TeamRoleViewer); rec.Code != http.StatusNotFound {
		t.Errorf("viewer got a photo they never set: %d", rec.Code)
	}
	// Banner needs manage rights.
	if rec := importPost(t, f, banner, "https://img.example/b.png", store.TeamRoleViewer); rec.Code != http.StatusForbidden {
		t.Errorf("viewer banner import = %d, want 403", rec.Code)
	}
	if rec := importPost(t, f, banner, "https://img.example/b.png", store.TeamRoleAdmin); rec.Code != http.StatusOK {
		t.Errorf("admin banner import = %d %s", rec.Code, rec.Body.String())
	}

	for _, u := range []string{"http://img.example/a.png", "https://user:pw@img.example/a.png", "https://img.example:8443/a.png", "ftp://img.example/a.png", "not a url"} {
		before := fake.calls.Load()
		rec := importPost(t, f, acct, u, store.TeamRoleDeveloper)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), errCodeImageURLInvalid) || fake.calls.Load() != before {
			t.Errorf("%q = %d %s calls %d", u, rec.Code, rec.Body.String(), fake.calls.Load()-before)
		}
	}

	for name, c := range map[string]struct {
		body []byte
		want string
	}{
		"svg":  {[]byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`), errCodeImageUnsupported},
		"html": {[]byte("<html><script>alert(1)</script></html>"), errCodeImageUnsupported},
	} {
		fake.body = c.body
		if rec := importPost(t, f, acct, "https://img.example/x", store.TeamRoleDeveloper); rec.Code != http.StatusUnsupportedMediaType || !strings.Contains(rec.Body.String(), c.want) {
			t.Errorf("%s = %d %s", name, rec.Code, rec.Body.String())
		}
	}
	fake.body = append(orgPNG(t, 20, 20), make([]byte, 300<<10)...)
	if rec := importPost(t, f, acct, "https://img.example/big", store.TeamRoleDeveloper); rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("oversize = %d %s", rec.Code, rec.Body.String())
	}
	fake.code = http.StatusNotFound
	if rec := importPost(t, f, acct, "https://img.example/gone", store.TeamRoleDeveloper); rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), errCodeImageURLFetchFailed) {
		t.Errorf("404 = %d %s", rec.Code, rec.Body.String())
	}

	env := map[string]string{"APP_PROFILE_IMAGE_URL_IMPORT_ENABLED": "false"}
	f.rt.runtimeSettings = runtimesettings.New(f.db, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	if rec := importPost(t, f, acct, "https://img.example/a.png", store.TeamRoleDeveloper); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), errCodeImageURLDisabled) {
		t.Errorf("disabled = %d %s", rec.Code, rec.Body.String())
	}
}

// The real guarded client refuses private, loopback and metadata targets at dial time, and
// refuses a redirect to http or off the default port.
func TestProfileImages_URLImportRealGuard(t *testing.T) {
	t.Setenv("APP_NOTIFY_ALLOW_PRIVATE_NETWORKS", "false")
	f := newTeamFixture(t)
	for _, u := range []string{"https://127.0.0.1/a.png", "https://localhost/a.png", "https://169.254.169.254/latest", "https://10.0.0.5/a.png", "https://[::1]/a.png"} {
		rec := importPost(t, f, "/api/v1/account/avatar/import", u, store.TeamRoleDeveloper)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), errCodeImageURLBlocked) {
			t.Errorf("%s = %d %s, want blocked", u, rec.Code, rec.Body.String())
		}
	}
	check := f.rt.imageImport.httpClient().CheckRedirect
	mk := func(u string) *http.Request {
		r, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, u, nil)
		return r
	}
	if check(mk("http://img.example/a"), nil) == nil || check(mk("https://img.example:8443/a"), nil) == nil {
		t.Error("insecure redirect allowed")
	}
	if check(mk("https://img.example/a"), nil) != nil {
		t.Error("https redirect refused")
	}
	if check(mk("https://img.example/a"), make([]*http.Request, 4)) == nil {
		t.Error("fourth redirect allowed")
	}
}

// An operator who allows private networks for webhooks must not open this route to them.
func TestProfileImages_URLImportBlockedEvenWhenPrivateAllowed(t *testing.T) {
	t.Setenv("APP_NOTIFY_ALLOW_PRIVATE_NETWORKS", "true")
	f := newTeamFixture(t)
	for _, u := range []string{"https://10.0.0.5/a.png", "https://127.0.0.1/a.png", "https://[::ffff:127.0.0.1]/a.png", "https://localhost/a.png", "https://[fd00::1]/a.png"} {
		rec := importPost(t, f, "/api/v1/account/avatar/import", u, store.TeamRoleDeveloper)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), errCodeImageURLBlocked) {
			t.Errorf("%s = %d %s, want blocked", u, rec.Code, rec.Body.String())
		}
	}
	// Numeric host spellings either resolve to a blocked address or fail to resolve; never a success.
	for _, u := range []string{"https://2130706433/a.png", "https://0x7f.1/a.png", "https://017700000001/a.png"} {
		rec := importPost(t, f, "/api/v1/account/avatar/import", u, store.TeamRoleDeveloper)
		if rec.Code == http.StatusOK || (!strings.Contains(rec.Body.String(), errCodeImageURLBlocked) && !strings.Contains(rec.Body.String(), errCodeImageURLFetchFailed) && !strings.Contains(rec.Body.String(), errCodeImageURLInvalid)) {
			t.Errorf("%s = %d %s", u, rec.Code, rec.Body.String())
		}
	}
	// Every hop dials through the same guarded transport, so a redirect to an internal IP fails at dial time.
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(orgPNG(t, 4, 4)) }))
	defer srv.Close()
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL, nil)
	resp, err := f.rt.imageImport.httpClient().Do(req)
	if err == nil {
		_ = resp.Body.Close()
		t.Fatal("guarded client reached a loopback server")
	}
	if !errors.Is(err, netguard.ErrBlockedAddress) {
		t.Errorf("err = %v, want blocked address", err)
	}
}

type blockingRT struct {
	started chan struct{}
	release chan struct{}
	body    []byte
}

func (b *blockingRT) RoundTrip(r *http.Request) (*http.Response, error) {
	b.started <- struct{}{}
	<-b.release
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(b.body)), Request: r}, nil
}

func TestProfileImages_URLImportConcurrencyLimit(t *testing.T) {
	f := newTeamFixture(t)
	rtb := &blockingRT{started: make(chan struct{}, 4), release: make(chan struct{}), body: orgPNG(t, 8, 8)}
	f.rt.imageImport.client = &http.Client{Transport: rtb}
	done := make(chan int, 2)
	for range 2 {
		go func() {
			done <- importPost(t, f, "/api/v1/account/avatar/import", "https://img.example/a.png", store.TeamRoleDeveloper).Code
		}()
	}
	<-rtb.started
	<-rtb.started
	rec := importPost(t, f, "/api/v1/account/avatar/import", "https://img.example/a.png", store.TeamRoleDeveloper)
	if rec.Code != http.StatusTooManyRequests || !strings.Contains(rec.Body.String(), errCodeImageImportBusy) {
		t.Errorf("third import = %d %s, want 429", rec.Code, rec.Body.String())
	}
	close(rtb.release)
	for range 2 {
		if c := <-done; c != http.StatusOK {
			t.Errorf("held import = %d", c)
		}
	}
	if rec := importPost(t, f, "/api/v1/account/avatar/import", "https://img.example/a.png", store.TeamRoleDeveloper); rec.Code != http.StatusOK {
		t.Errorf("slot not released: %d", rec.Code)
	}
}

// The session says whether the caller has a photo, so the dashboard can skip a 404.
func TestProfileImages_SessionReportsOwnAvatar(t *testing.T) {
	f := newTeamFixture(t)
	hasAvatar := func(role string) *bool {
		t.Helper()
		rec := imgDo(t, f, http.MethodGet, "/api/v1/auth/session", nil, "", role)
		var got sessionInfoResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("session = %d %s", rec.Code, rec.Body.String())
		}
		return got.HasAvatar
	}
	if v := hasAvatar(store.TeamRoleDeveloper); v == nil || *v {
		t.Fatalf("before upload has_avatar = %v, want false", v)
	}
	if rec := imgDo(t, f, http.MethodPut, "/api/v1/account/avatar", orgPNG(t, 64, 64), "image/png", store.TeamRoleDeveloper); rec.Code != http.StatusOK {
		t.Fatalf("PUT = %d %s", rec.Code, rec.Body.String())
	}
	if v := hasAvatar(store.TeamRoleDeveloper); v == nil || !*v {
		t.Fatalf("after upload has_avatar = %v, want true", v)
	}
	if v := hasAvatar(store.TeamRoleViewer); v == nil || *v {
		t.Fatalf("another user's photo must not count: has_avatar = %v", v)
	}
}
