package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func tlsRotateDo(t *testing.T, rt *Router, cookie *http.Cookie, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	rt.registerTLSRotateRoutes(mux)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if cookie != nil {
		req = authedRequest(t, cookie, method, path, body)
	}
	mux.ServeHTTP(rec, req)
	return rec
}

func TestTLSRotatePlanApplyRollsBackOnlyTheFailingItem(t *testing.T) {
	var servedA string
	oldDial, oldUnit, oldPause := tlsSwapDial, tlsSwapTimeUnit, tlsSwapPause
	tlsSwapDial = func(_ context.Context, _, sni string) (string, error) {
		if sni == "b.example.com" {
			return "", errors.New("connection refused")
		}
		return servedA, nil
	}
	tlsSwapTimeUnit, tlsSwapPause = 10*time.Millisecond, 5*time.Millisecond
	t.Cleanup(func() { tlsSwapDial, tlsSwapTimeUnit, tlsSwapPause = oldDial, oldUnit, oldPause })

	rt, db := newTestRouterWithDomainTLSCertSecrets(t, newFakeDomainTLSCertSecrets())
	rt.doctorHTTPSPort = 8443
	seedAppWithDomains(t, db, "a.example.com", "b.example.com", "plain.example.org")
	cookie := loginTestSession(t, rt, db)
	now := time.Now()
	pair := func(name string) (string, string) {
		return genLibraryPair(t, []string{name}, now.Add(-time.Hour), now.AddDate(0, 6, 0))
	}
	ids := map[string]string{}
	for _, name := range []string{"a.example.com", "b.example.com"} {
		cert, key := pair(name)
		rec := tlsLibraryDo(t, rt, cookie, http.MethodPost, "/api/v1/tls/library", libraryBody(t, map[string]any{"cert": cert, "key": key}))
		var c tlsLibraryCertResource
		_ = json.Unmarshal(rec.Body.Bytes(), &c)
		if rec.Code != http.StatusCreated {
			t.Fatalf("add %s = %d %s", name, rec.Code, rec.Body.String())
		}
		ids[name] = c.ID
	}

	// Plan: A is replaced from a file, B asks the company CA, the plain host reissues.
	rec := tlsRotateDo(t, rt, cookie, http.MethodPost, "/api/v1/tls/rotate/plan",
		`{"all":true,"uploads":["`+ids["a.example.com"]+`"]}`)
	var plan tlsRotatePlanResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &plan)
	if rec.Code != http.StatusOK || plan.Summary.Total != 3 || plan.Summary.ByAction[tlsRotateActionUpload] != 1 ||
		plan.Summary.ByAction[tlsRotateActionRequest] != 1 || plan.Summary.ByAction[tlsRotateActionACME] != 1 {
		t.Fatalf("plan = %d %s", rec.Code, rec.Body.String())
	}
	if strings.Join(plan.Summary.HostsAtRisk, ",") != "a.example.com,plain.example.org" || strings.Contains(rec.Body.String(), "PRIVATE KEY") {
		t.Fatalf("hosts at risk = %v", plan.Summary.HostsAtRisk)
	}

	newA, newAKey := pair("a.example.com")
	servedA = pemFingerprint(t, newA)
	newB, newBKey := pair("b.example.com")
	body := libraryBody(t, map[string]any{
		"library": []string{ids["a.example.com"], ids["b.example.com"]}, "continue_on_error": true,
		"replacements": map[string]any{
			ids["a.example.com"]: map[string]string{"cert": newA, "key": newAKey},
			ids["b.example.com"]: map[string]string{"cert": newB, "key": newBKey},
		}})
	rec = tlsRotateDo(t, rt, cookie, http.MethodPost, "/api/v1/tls/rotate/apply", body)
	var job tlsRotateJobResource
	_ = json.Unmarshal(rec.Body.Bytes(), &job)
	if rec.Code != http.StatusAccepted || job.ID == "" {
		t.Fatalf("apply = %d %s", rec.Code, rec.Body.String())
	}
	for i := 0; i < 400 && job.Status == tlsRotateJobRunning; i++ {
		time.Sleep(25 * time.Millisecond)
		rec = tlsRotateDo(t, rt, cookie, http.MethodGet, "/api/v1/tls/rotate/"+job.ID, "")
		job = tlsRotateJobResource{}
		_ = json.Unmarshal(rec.Body.Bytes(), &job)
	}
	if job.Status != tlsRotateJobFailed {
		t.Fatalf("job = %s", rec.Body.String())
	}
	got := map[string]tlsRotateItem{}
	for _, it := range job.Items {
		got[it.ID] = it
	}
	if got[ids["a.example.com"]].Status != tlsRotateStatusDone || got[ids["b.example.com"]].Status != tlsRotateStatusRolledBack ||
		!got[ids["b.example.com"]].RolledBack {
		t.Fatalf("items = %s", rec.Body.String())
	}
	active := func(id string) int {
		c, _, err := db.GetTLSLibraryCert(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		return c.ActiveVersion
	}
	if active(ids["a.example.com"]) != 2 || active(ids["b.example.com"]) != 1 {
		t.Fatalf("active versions a=%d b=%d", active(ids["a.example.com"]), active(ids["b.example.com"]))
	}
	assertTLSLibraryAudit(t, db, auditActionTLSRotateItem, http.StatusBadGateway)
	if strings.Contains(rec.Body.String(), "PRIVATE KEY") {
		t.Fatal("job output carries key material")
	}
}

func TestTLSRotateNeedsRootAndASelection(t *testing.T) {
	rt, db := newTestRouterWithDomainTLSCertSecrets(t, newFakeDomainTLSCertSecrets())
	cookie := loginTestSession(t, rt, db)
	for _, p := range []string{"/api/v1/tls/rotate/plan", "/api/v1/tls/rotate/apply"} {
		if rec := tlsRotateDo(t, rt, nil, http.MethodPost, p, `{"all":true}`); rec.Code != http.StatusUnauthorized && rec.Code != http.StatusForbidden {
			t.Fatalf("%s without a session = %d", p, rec.Code)
		}
		if rec := tlsRotateDo(t, rt, cookie, http.MethodPost, p, `{}`); rec.Code != http.StatusBadRequest ||
			!strings.Contains(rec.Body.String(), errCodeTLSRotateEmpty) {
			t.Fatalf("%s empty selection = %d %s", p, rec.Code, rec.Body.String())
		}
	}
	if rec := tlsRotateDo(t, rt, nil, http.MethodGet, "/api/v1/tls/rotate/x", ""); rec.Code != http.StatusUnauthorized && rec.Code != http.StatusForbidden {
		t.Fatalf("status without a session = %d", rec.Code)
	}
}
