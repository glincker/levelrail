package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// Sections whose body carries a clock or uptime are checked for presence only.
var shellVolatileSections = map[string]bool{"system_status": true, "session": true}

type shellCaller struct {
	cookie *http.Cookie
	token  string
}

func (c shellCaller) get(h http.Handler, path string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	if c.cookie != nil {
		r.AddCookie(c.cookie)
	}
	if c.token != "" {
		r.Header.Set("Authorization", "Bearer "+c.token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func compactJSON(t *testing.T, b []byte) string {
	t.Helper()
	var buf bytes.Buffer
	if err := json.Compact(&buf, bytes.TrimSpace(b)); err != nil {
		t.Fatalf("compact: %v (%s)", err, b)
	}
	return buf.String()
}

// assertShellMatchesEndpoints proves each section is present exactly when the
// caller's own GET of that endpoint succeeds, and carries the same body.
func assertShellMatchesEndpoints(t *testing.T, h http.Handler, c shellCaller) map[string]json.RawMessage {
	t.Helper()
	rec := c.get(h, "/api/v1/shell")
	if rec.Code != http.StatusOK {
		t.Fatalf("shell = %d %s", rec.Code, rec.Body.String())
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", cc)
	}
	if et := rec.Header().Get("ETag"); et != "" {
		t.Fatalf("ETag = %q, want none on a no-store body", et)
	}
	if v := rec.Header().Values("Vary"); !strings.Contains(strings.Join(v, ","), "Cookie") || !strings.Contains(strings.Join(v, ","), "Authorization") {
		t.Fatalf("Vary = %v, want Cookie and Authorization", v)
	}
	var got shellOverviewResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	for _, sec := range shellSections {
		one := c.get(h, sec.path)
		body, present := got.Sections[sec.name]
		if (one.Code == http.StatusOK) != present {
			t.Errorf("section %s present=%v but GET %s = %d", sec.name, present, sec.path, one.Code)
			continue
		}
		if present && !shellVolatileSections[sec.name] && compactJSON(t, body) != compactJSON(t, one.Body.Bytes()) {
			t.Errorf("section %s differs from GET %s:\n shell %s\n route %s", sec.name, sec.path, body, one.Body.String())
		}
	}
	return got.Sections
}

func TestShellOverview_AdminMatchesEndpoints(t *testing.T) {
	rt, db := newTestRouter(t)
	admin := loginTestSession(t, rt, db)
	secs := assertShellMatchesEndpoints(t, rt.Handler(), shellCaller{cookie: admin})
	for _, k := range []string{"brand", "session", "projects", "teams"} {
		if _, ok := secs[k]; !ok {
			t.Errorf("admin shell missing %q", k)
		}
	}
}

func TestShellOverview_TeamMemberGetsOnlyOwnScope(t *testing.T) {
	f := newTeamFixture(t)
	h := f.rt.Handler()
	for _, role := range allTeamRoles {
		t.Run(role, func(t *testing.T) {
			secs := assertShellMatchesEndpoints(t, h, shellCaller{cookie: f.cookies[role]})
			for name, body := range secs {
				if strings.Contains(string(body), teamB) || strings.Contains(string(body), projB) {
					t.Errorf("section %s leaks team B: %s", name, body)
				}
			}
			if p, ok := secs["projects"]; ok && !strings.Contains(string(p), projA) {
				t.Errorf("projects section misses own project: %s", p)
			}
		})
	}
}

func TestShellOverview_ReadOnlyTokenSeesOnlyItsSections(t *testing.T) {
	rt, db := newTestRouter(t)
	_ = loginTestSession(t, rt, db)
	plain := "shell-overview-read-token-1"
	if err := db.SaveAPIToken(context.Background(), store.APIToken{ID: "tok_shell_read", Name: "shell", TokenHash: hashToken(plain), Abilities: []string{AbilityRead}}); err != nil {
		t.Fatal(err)
	}
	h := rt.Handler()
	assertShellMatchesEndpoints(t, h, shellCaller{token: plain})
	if rec := (shellCaller{}).get(h, "/api/v1/shell"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous shell = %d, want 401", rec.Code)
	}
}

func TestShellOverview_SlowSectionIsOmitted(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/demo" {
			<-release
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	s := &shellOverview{inner: inner, timeout: func(*http.Request) time.Duration { return 50 * time.Millisecond }}
	rec := httptest.NewRecorder()
	start := time.Now()
	s.handleShellOverview(rec, httptest.NewRequest(http.MethodGet, "/api/v1/shell", nil))
	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("slow section held the response for %s", took)
	}
	var got shellOverviewResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if _, ok := got.Sections["demo"]; ok {
		t.Fatal("section past its deadline must be omitted")
	}
	if _, ok := got.Sections["brand"]; !ok {
		t.Fatalf("fast sections must stay: %s", rec.Body.String())
	}
}

// slowDiskUsager stands in for a docker df that hangs on a loaded host.
type slowDiskUsager struct{ release chan struct{} }

func (s slowDiskUsager) DiskUsage(ctx context.Context) (docker.DiskUsage, error) {
	select {
	case <-s.release:
	case <-ctx.Done():
	}
	return docker.DiskUsage{}, context.DeadlineExceeded
}

func TestShellOverview_SlowDiskUsageNeverHoldsTheShell(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	db := openTestDB(t)
	rt := NewRouter(nil, testBrand(), db, WithDockerDiskUsager(slowDiskUsager{release: release}))
	admin := loginTestSession(t, rt, db)
	h := rt.Handler()
	for round := range 2 {
		start := time.Now()
		rec := shellCaller{cookie: admin}.get(h, "/api/v1/shell")
		if took := time.Since(start); took >= time.Second {
			t.Fatalf("round %d: shell took %s with a hung docker df", round, took)
		}
		var got shellOverviewResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		for _, k := range []string{"brand", "session", "projects", "teams", "system_status"} {
			if _, ok := got.Sections[k]; !ok {
				t.Errorf("round %d: shell missing %q: %s", round, k, rec.Body.String())
			}
		}
	}
}

// Entries whose body carries a clock, uptime or live probe are checked for status only.
var shellLiveVolatile = map[string]bool{
	"/api/v1/system/doctor":                      true,
	"/api/v1/docker/health":                      true,
	"/api/v1/attention/feed":                     true,
	"/api/v1/updates":                            true,
	"/api/v1/updates/self-upgrade/status":        true,
	"/api/v1/updates/self-upgrade/attempts":      true,
	"/api/v1/changelog":                          true,
	"/api/v1/auth/device/activity":               true,
	"/api/v1/announcements/banner":               true,
	"/api/v1/scheduled-maintenance?current=true": true,
}

// assertShellLiveMatchesEndpoints proves an entry is present exactly when the
// caller's own GET answers 200 or a JSON 404, with that status and body.
func assertShellLiveMatchesEndpoints(t *testing.T, rt *Router, h http.Handler, c shellCaller) map[string]shellLiveEntry {
	t.Helper()
	// A shared CI runner can need longer than the default entry timeout for the doctor probe.
	if rt.runtimeSettings != nil {
		if err := rt.runtimeSettings.SetDefault(runtimesettings.KeyShellLiveSectionTimeout, "9s"); err != nil {
			t.Fatal(err)
		}
	}
	// Cold read caches (doctor probes) can exceed the entry timeout on a slow runner, so warm them first.
	for _, path := range shellLivePaths {
		c.get(h, path)
	}
	rec := c.get(h, "/api/v1/shell/live")
	if rec.Code != http.StatusOK {
		t.Fatalf("shell/live = %d %s", rec.Code, rec.Body.String())
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", cc)
	}
	var got shellLiveResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	for _, path := range shellLivePaths {
		one := c.get(h, path)
		e, present := got.Entries[path]
		jsonBody := strings.HasPrefix(one.Header().Get("Content-Type"), "application/json")
		want := jsonBody && (one.Code == http.StatusOK || one.Code == http.StatusNotFound)
		if want != present {
			t.Errorf("entry %s present=%v but GET = %d %s", path, present, one.Code, one.Header().Get("Content-Type"))
			continue
		}
		if !present {
			continue
		}
		if e.Status != one.Code {
			t.Errorf("entry %s status %d, GET = %d", path, e.Status, one.Code)
		}
		if !shellLiveVolatile[path] && compactJSON(t, e.Body) != compactJSON(t, one.Body.Bytes()) {
			t.Errorf("entry %s differs from GET:\n live  %s\n route %s", path, e.Body, one.Body.String())
		}
	}
	for path := range got.Entries {
		if !slices.Contains(shellLivePaths, path) {
			t.Errorf("entry %s is not on the fixed list", path)
		}
	}
	return got.Entries
}

func TestShellLive_AdminMatchesEndpoints(t *testing.T) {
	rt, db := newTestRouter(t)
	admin := loginTestSession(t, rt, db)
	entries := assertShellLiveMatchesEndpoints(t, rt, rt.Handler(), shellCaller{cookie: admin})
	for _, k := range []string{"/api/v1/users", "/api/v1/domains", "/api/v1/auth/2fa"} {
		if _, ok := entries[k]; !ok {
			t.Errorf("admin bundle missing %q", k)
		}
	}
}

func TestShellLive_TeamMemberGetsOnlyOwnScope(t *testing.T) {
	f := newTeamFixture(t)
	h := f.rt.Handler()
	for _, role := range allTeamRoles {
		t.Run(role, func(t *testing.T) {
			entries := assertShellLiveMatchesEndpoints(t, f.rt, h, shellCaller{cookie: f.cookies[role]})
			for path, e := range entries {
				if strings.Contains(string(e.Body), teamB) || strings.Contains(string(e.Body), projB) {
					t.Errorf("entry %s leaks team B: %s", path, e.Body)
				}
			}
		})
	}
}

func TestShellLive_ReadOnlyTokenSeesOnlyItsEntries(t *testing.T) {
	rt, db := newTestRouter(t)
	_ = loginTestSession(t, rt, db)
	plain := "shell-live-read-token-1"
	if err := db.SaveAPIToken(context.Background(), store.APIToken{ID: "tok_shell_live_read", Name: "shell-live", TokenHash: hashToken(plain), Abilities: []string{AbilityRead}}); err != nil {
		t.Fatal(err)
	}
	h := rt.Handler()
	assertShellLiveMatchesEndpoints(t, rt, h, shellCaller{token: plain})
	if rec := (shellCaller{}).get(h, "/api/v1/shell/live"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous shell/live = %d, want 401", rec.Code)
	}
}

func TestShellLive_OmitsDeniedSlowAndFailedEntries(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.RequestURI() {
		case "/api/v1/changelog":
			<-release
		case "/api/v1/users":
			w.WriteHeader(http.StatusForbidden)
		case "/api/v1/auth/2fa":
			w.WriteHeader(http.StatusUnauthorized)
		case "/api/v1/silences":
			w.WriteHeader(http.StatusInternalServerError)
		case "/api/v1/auth/passkeys":
			w.WriteHeader(http.StatusNotFound)
		case "/api/v1/nodes":
			w.Header().Set("X-Total-Count", "3")
		case "/api/v1/certificates":
			_, _ = w.Write([]byte(`{"big":"` + strings.Repeat("x", 2048) + `"}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	s := &shellLive{
		inner:    inner,
		timeout:  func(*http.Request) time.Duration { return 50 * time.Millisecond },
		maxBytes: func(*http.Request) int { return 1024 },
	}
	rec := httptest.NewRecorder()
	start := time.Now()
	s.handle(rec, httptest.NewRequest(http.MethodGet, "/api/v1/shell/live", nil))
	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("slow entry held the response for %s", took)
	}
	var got shellLiveResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{"/api/v1/changelog", "/api/v1/users", "/api/v1/auth/2fa", "/api/v1/silences", "/api/v1/certificates"} {
		if _, ok := got.Entries[gone]; ok {
			t.Errorf("entry %s must be omitted", gone)
		}
	}
	if e := got.Entries["/api/v1/auth/passkeys"]; e.Status != http.StatusNotFound {
		t.Errorf("a real 404 keeps its status, got %+v", e)
	}
	if e := got.Entries["/api/v1/nodes"]; e.Status != http.StatusOK || e.TotalCount != "3" {
		t.Errorf("nodes entry = %+v, want 200 with total 3", e)
	}
}
