package api

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/monitor"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/netguard"
)

func TestMonitors_OffReturns404(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	for _, c := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/monitors"},
		{http.MethodPost, "/api/v1/monitors"},
		{http.MethodPost, "/api/v1/monitors/test"},
		{http.MethodDelete, "/api/v1/monitors/mon_x"},
		{http.MethodGet, "/api/v1/monitors/mon_x/results"},
	} {
		if rec := apiDo(t, rt, cookie, c.method, c.path, `{}`); rec.Code != http.StatusNotFound {
			t.Errorf("%s %s = %d, want 404", c.method, c.path, rec.Code)
		}
	}
}

func TestMonitors_CreateListResultsDelete(t *testing.T) {
	t.Setenv(netguard.AllowPrivateEnv, "false")
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	cfg, err := monitor.ConfigFromEnv(func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	rt.SetMonitors(monitor.New(monitor.Options{Config: cfg, Store: db, Logger: slog.New(slog.NewTextHandler(discardWriter{}, nil))}))

	body := `{"name":"site","kind":"http","url":"https://example.com/health","interval_seconds":60,"timeout_ms":3000}`
	rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/monitors", body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	id := createdID(rec.Body.String())
	for name, bad := range map[string]string{
		"below floor":             `{"name":"x","kind":"http","url":"https://example.com","interval_seconds":1,"timeout_ms":500}`,
		"private host":            `{"name":"x","kind":"tcp","host":"127.0.0.1","port":80,"interval_seconds":60,"timeout_ms":1000}`,
		"unknown node":            `{"name":"x","kind":"http","url":"https://example.com","interval_seconds":60,"timeout_ms":1000,"node_id":"no-such-node"}`,
		"headers without a vault": `{"name":"x","kind":"http","url":"https://example.com","interval_seconds":60,"timeout_ms":1000,"headers":{"X-Probe":"value"}}`,
	} {
		if r := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/monitors", bad); r.Code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400 (%s)", name, r.Code, r.Body.String())
		}
	}
	if r := apiDo(t, rt, cookie, http.MethodGet, "/api/v1/monitors", ""); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), id) {
		t.Errorf("list = %d %s", r.Code, r.Body.String())
	}
	if r := apiDo(t, rt, cookie, http.MethodGet, "/api/v1/monitors/"+id+"/results?window=2h&limit=5", ""); r.Code != http.StatusOK {
		t.Errorf("results = %d %s", r.Code, r.Body.String())
	}
	if r := apiDo(t, rt, cookie, http.MethodDelete, "/api/v1/monitors/"+id, ""); r.Code != http.StatusNoContent {
		t.Errorf("delete = %d", r.Code)
	}
	if r := apiDo(t, rt, cookie, http.MethodGet, "/api/v1/monitors/"+id+"/results", ""); r.Code != http.StatusNotFound {
		t.Errorf("results after delete = %d, want 404", r.Code)
	}
}

// createdID reads the id out of a create response body.
func createdID(body string) string {
	_, rest, ok := strings.Cut(body, `"id":"`)
	if !ok {
		return ""
	}
	id, _, _ := strings.Cut(rest, `"`)
	return id
}

func TestMonitors_PatchEnabledPausesAndResumes(t *testing.T) {
	t.Setenv(netguard.AllowPrivateEnv, "false")
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	cfg, err := monitor.ConfigFromEnv(func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	rt.SetMonitors(monitor.New(monitor.Options{Config: cfg, Store: db, Logger: slog.New(slog.NewTextHandler(discardWriter{}, nil))}))
	rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/monitors", `{"name":"site","kind":"http","url":"https://example.com/health","interval_seconds":60,"timeout_ms":3000}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	path := "/api/v1/monitors/" + createdID(rec.Body.String())
	if r := apiDo(t, rt, cookie, http.MethodPatch, path, `{"enabled":false}`); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), `"enabled":false`) {
		t.Fatalf("pause = %d %s", r.Code, r.Body.String())
	}
	if r := apiDo(t, rt, cookie, http.MethodPatch, path, `{"enabled":true}`); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), `"enabled":true`) {
		t.Fatalf("resume = %d %s", r.Code, r.Body.String())
	}
	if r := apiDo(t, rt, cookie, http.MethodPatch, path, `{}`); r.Code != http.StatusBadRequest {
		t.Errorf("empty patch = %d, want 400", r.Code)
	}
	if r := apiDo(t, rt, cookie, http.MethodPatch, "/api/v1/monitors/mon_missing", `{"enabled":false}`); r.Code != http.StatusNotFound {
		t.Errorf("missing = %d, want 404", r.Code)
	}
}

func TestMonitors_PatchDefinition(t *testing.T) {
	t.Setenv(netguard.AllowPrivateEnv, "false")
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	cfg, err := monitor.ConfigFromEnv(func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	vault := secrets.NewManager(db, mk)
	rt.SetMonitors(monitor.New(monitor.Options{Config: cfg, Store: db, Secrets: vault, Logger: slog.New(slog.NewTextHandler(discardWriter{}, nil))}))
	rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/monitors", `{"name":"site","kind":"http","url":"https://1.1.1.1/a","interval_seconds":60,"timeout_ms":3000,"headers":{"X-Probe":"probe-value"}}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	id := createdID(rec.Body.String())
	ctx := context.Background()
	if err := db.InsertResults(ctx, []monitor.Result{{MonitorID: id, At: time.Now().Unix(), OK: true}}); err != nil {
		t.Fatal(err)
	}
	header := func() string {
		v, _ := vault.Resolve(ctx, "_cp/monitor-"+id, "hdr:X-Probe")
		return v
	}
	for _, c := range []struct {
		name, body string
		code       int
		url        string
		header     string
	}{
		{"path and interval", `{"url":"https://1.1.1.1/b","interval_seconds":120}`, http.StatusOK, "https://1.1.1.1/b", "probe-value"},
		{"blocked address", `{"url":"http://127.0.0.1/","headers":{}}`, http.StatusBadRequest, "https://1.1.1.1/b", "probe-value"},
		{"other origin keeps headers", `{"url":"https://1.0.0.1/b"}`, http.StatusBadRequest, "https://1.1.1.1/b", "probe-value"},
		{"kind", `{"kind":"tcp"}`, http.StatusBadRequest, "https://1.1.1.1/b", "probe-value"},
		{"below floor", `{"interval_seconds":1}`, http.StatusBadRequest, "https://1.1.1.1/b", "probe-value"},
		{"unknown node", `{"locations":["no-such-node"],"headers":{}}`, http.StatusBadRequest, "https://1.1.1.1/b", "probe-value"},
		{"other origin clears headers", `{"url":"https://1.0.0.1/b","headers":{}}`, http.StatusOK, "https://1.0.0.1/b", ""},
	} {
		r := apiDo(t, rt, cookie, http.MethodPatch, "/api/v1/monitors/"+id, c.body)
		if r.Code != c.code || strings.Contains(r.Body.String(), "probe-value") {
			t.Errorf("%s = %d %s, want %d", c.name, r.Code, r.Body.String(), c.code)
		}
		m, err := db.GetMonitor(ctx, id)
		if err != nil || m.Spec.URL != c.url || m.Interval != 2*time.Minute || m.Name != "site" {
			t.Errorf("%s: stored = %+v, %v", c.name, m, err)
		}
		if got := header(); got != c.header {
			t.Errorf("%s: stored header = %q, want %q", c.name, got, c.header)
		}
	}
	if res, err := db.ListResults(ctx, id, 0, 10); err != nil || len(res) != 1 {
		t.Errorf("history after edits = %d rows, %v; want it kept", len(res), err)
	}
}

func TestMonitors_PatchWritesAuditRow(t *testing.T) {
	t.Setenv(netguard.AllowPrivateEnv, "false")
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	cfg, err := monitor.ConfigFromEnv(func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	rt.SetMonitors(monitor.New(monitor.Options{Config: cfg, Store: db, Logger: slog.New(slog.NewTextHandler(discardWriter{}, nil))}))
	rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/monitors", `{"name":"site","kind":"http","url":"https://example.com/health","interval_seconds":60,"timeout_ms":3000}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	path := "/api/v1/monitors/" + createdID(rec.Body.String())
	if r := apiDo(t, rt, cookie, http.MethodPatch, path, `{"enabled":false}`); r.Code != http.StatusOK {
		t.Fatalf("pause = %d %s", r.Code, r.Body.String())
	}
	// The ability middleware records every write, so the PATCH needs no handler-level audit call.
	entries, err := db.ListAuditEntries(context.Background(), 50, nil, store.AuditEntryFilter{Path: path, Method: http.MethodPatch})
	if err != nil || len(entries) != 1 {
		t.Fatalf("PATCH audit entries = %d, err = %v", len(entries), err)
	}
}

func TestMonitors_CreateRefusesNodeTheCallerCannotReach(t *testing.T) {
	t.Setenv(netguard.AllowPrivateEnv, "false")
	rt, db := newTestRouter(t)
	cookie := bodyRefFixture(t, rt, db)
	cfg, err := monitor.ConfigFromEnv(func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	rt.SetMonitors(monitor.New(monitor.Options{Config: cfg, Store: db, Logger: slog.New(slog.NewTextHandler(discardWriter{}, nil))}))
	runBodyRefCases(t, rt, cookie, []bodyRefCase{
		{"denied node", http.MethodPost, "/api/v1/monitors", `{"name":"m1","kind":"http","url":"https://example.com","interval_seconds":60,"timeout_ms":1000,"node_id":"n-deny"}`, http.StatusBadRequest, "node not found"},
		{"unknown node answers the same", http.MethodPost, "/api/v1/monitors", `{"name":"m2","kind":"http","url":"https://example.com","interval_seconds":60,"timeout_ms":1000,"node_id":"n-nope"}`, http.StatusBadRequest, "node not found"},
		{"allowed node", http.MethodPost, "/api/v1/monitors", `{"name":"m3","kind":"http","url":"https://example.com","interval_seconds":60,"timeout_ms":1000,"node_id":"n-ok"}`, http.StatusCreated, `"m3"`},
	})
}

func TestMonitors_TestRefusesInternalTargetsAndStoresNothing(t *testing.T) {
	t.Setenv(netguard.AllowPrivateEnv, "true")
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	cfg, err := monitor.ConfigFromEnv(func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	rt.SetMonitors(monitor.New(monitor.Options{Config: cfg, Store: db, Logger: slog.New(slog.NewTextHandler(discardWriter{}, nil))}))
	test := func(body string) (int, string) {
		rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/monitors/test", body)
		return rec.Code, rec.Body.String()
	}

	for name, body := range map[string]string{
		"loopback": `{"kind":"tcp","host":"127.0.0.1","port":80,"interval_seconds":60,"timeout_ms":1000}`,
		"metadata": `{"kind":"http","url":"http://169.254.169.254/latest","interval_seconds":60,"timeout_ms":1000}`,
	} {
		if code, out := test(body); code == http.StatusOK && !strings.Contains(out, `"ok":false`) {
			t.Errorf("%s was reached: %s", name, out)
		}
	}
	for name, body := range map[string]string{
		"heartbeat":    `{"kind":"heartbeat","interval_seconds":3600}`,
		"below floor":  `{"kind":"http","url":"https://example.com","interval_seconds":1,"timeout_ms":500}`,
		"unknown node": `{"kind":"http","url":"https://example.com","interval_seconds":60,"timeout_ms":1000,"node_id":"no-such-node"}`,
	} {
		if code, out := test(body); code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400 (%s)", name, code, out)
		}
	}
	list, err := db.ListMonitors(context.Background())
	if err != nil || len(list) != 0 {
		t.Fatalf("stored monitors = %v, %v", list, err)
	}
	for range monitorTestsPerMinute {
		test(`{"kind":"heartbeat"}`)
	}
	if code, _ := test(`{"kind":"heartbeat"}`); code != http.StatusTooManyRequests {
		t.Fatalf("over the limit = %d, want 429", code)
	}
}

func TestMonitors_TestLimitsFollowThePerson(t *testing.T) {
	rt, db := newTestRouter(t)
	cfg, err := monitor.ConfigFromEnv(func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	rt.SetMonitors(monitor.New(monitor.Options{Config: cfg, Store: db, Logger: slog.New(slog.NewTextHandler(discardWriter{}, nil))}))
	const path, body = "/api/v1/monitors/test", `{"kind":"heartbeat"}`
	owner := storeUserWithAbilitiesForTest(t, db, "owner@example.com", []string{AbilityRoot})
	other := storeUserWithAbilitiesForTest(t, db, "other@example.com", []string{AbilityRoot})
	cookie, otherCookie := sessionCookieForTest(t, rt, owner.ID), sessionCookieForTest(t, rt, other.ID)
	token := rootOwnedToken(t, db, owner.ID)

	caller := store.PrincipalTypeUser + ":" + owner.ID
	var release []func()
	for range monitorTestsInFlight {
		done, ok := rt.beginMonitorTest(caller)
		if !ok {
			t.Fatal("a slot under the cap was refused")
		}
		release = append(release, done)
	}
	if rec := serve(rt, bearerRequest(http.MethodPost, path, body, token)); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("test over the in-flight cap = %d, want 429", rec.Code)
	}
	if rec := apiDo(t, rt, otherCookie, http.MethodPost, path, body); rec.Code == http.StatusTooManyRequests {
		t.Fatal("one person's open tests blocked another")
	}
	for _, done := range release {
		done()
	}
	if len(rt.monitorTestsOpen) != 0 {
		t.Fatalf("slots left open = %v", rt.monitorTestsOpen)
	}

	for range monitorTestsPerMinute {
		apiDo(t, rt, cookie, http.MethodPost, path, body)
	}
	if rec := serve(rt, bearerRequest(http.MethodPost, path, body, token)); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("the same person's token after the limit = %d, want 429", rec.Code)
	}
}
