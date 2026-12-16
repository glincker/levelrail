package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func tlsLibraryDo(t *testing.T, rt *Router, c *http.Cookie, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, c, method, path, body))
	return rec
}

func assertTLSLibraryAudit(t *testing.T, db *store.DB, action string, status int) {
	t.Helper()
	entries, err := db.ListAuditEntries(context.Background(), 100, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Action == action && e.StatusCode == status {
			if strings.Contains(e.Detail, "PRIVATE KEY") || strings.Contains(e.Detail, "BEGIN CERTIFICATE") {
				t.Fatalf("audit detail carries PEM: %s", e.Detail)
			}
			return
		}
	}
	t.Fatalf("no %s audit entry with status %d", action, status)
}

func TestTLSLibraryFailurePathsAreAuditedAndChangeNothing(t *testing.T) {
	secrets := newFakeDomainTLSCertSecrets()
	rt, db := newTestRouterWithDomainTLSCertSecrets(t, secrets)
	seedAppWithDomain(t, db)
	cookie := loginTestSession(t, rt, db)
	now := time.Now()
	certPEM, keyPEM := genLibraryPair(t, []string{"*.example.com"}, now.Add(-time.Hour), now.AddDate(0, 6, 0))
	_, otherKey := genLibraryPair(t, []string{"*.example.com"}, now.Add(-time.Hour), now.AddDate(0, 6, 0))
	good := libraryBody(t, map[string]any{"cert": certPEM, "key": keyPEM})

	rec := tlsLibraryDo(t, rt, cookie, http.MethodPost, "/api/v1/tls/library", good)
	if rec.Code != http.StatusCreated {
		t.Fatalf("add = %d %s", rec.Code, rec.Body.String())
	}
	var c tlsLibraryCertResource
	_ = json.Unmarshal(rec.Body.Bytes(), &c)
	item := "/api/v1/tls/library/" + c.ID
	stored := len(secrets.values)

	oversized := libraryBody(t, map[string]any{"cert": certPEM, "key": keyPEM, "chain": strings.Repeat("x", maxTLSLibraryBody)})
	for _, tc := range []struct {
		method, path, body, action string
		status                     int
	}{
		{http.MethodPost, "/api/v1/tls/library", oversized, auditActionTLSLibraryAdd, http.StatusBadRequest},
		{http.MethodPost, "/api/v1/tls/library", `{"cert":"x"}`, auditActionTLSLibraryAdd, http.StatusBadRequest},
		{http.MethodPut, item, libraryBody(t, map[string]any{"cert": certPEM, "key": otherKey}), auditActionTLSLibraryReplace, http.StatusBadRequest},
		{http.MethodPut, "/api/v1/tls/library/missing", good, auditActionTLSLibraryReplace, http.StatusNotFound},
		{http.MethodPost, item + "/rollback", `{"version":9}`, auditActionTLSLibraryRollback, http.StatusNotFound},
		{http.MethodDelete, "/api/v1/tls/library/missing", "", auditActionTLSLibraryRemove, http.StatusNotFound},
	} {
		if rec := tlsLibraryDo(t, rt, cookie, tc.method, tc.path, tc.body); rec.Code != tc.status {
			t.Fatalf("%s %s = %d, want %d: %s", tc.method, tc.path, rec.Code, tc.status, rec.Body.String())
		}
		assertTLSLibraryAudit(t, db, tc.action, tc.status)
	}
	got, found, err := db.GetTLSLibraryCert(context.Background(), c.ID)
	if err != nil || !found || got.ActiveVersion != 1 || len(secrets.values) != stored {
		t.Fatalf("a failed change altered the library: %+v found=%v secrets=%d err=%v", got, found, len(secrets.values), err)
	}
}

func TestTLSLibraryWithoutMasterKeyStoresNothing(t *testing.T) {
	db := openTestDB(t)
	rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db)
	cookie := loginTestSession(t, rt, db)
	certPEM, keyPEM := genLibraryPair(t, []string{"a.example.com"}, time.Now().Add(-time.Hour), time.Now().AddDate(0, 6, 0))
	rec := tlsLibraryDo(t, rt, cookie, http.MethodPost, "/api/v1/tls/library", libraryBody(t, map[string]any{"cert": certPEM, "key": keyPEM}))
	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("add without a master key = %d, want 501", rec.Code)
	}
	assertTLSLibraryAudit(t, db, auditActionTLSLibraryAdd, http.StatusNotImplemented)
	if list, _ := db.ListTLSLibraryCerts(context.Background()); len(list) != 0 {
		t.Fatalf("stored %d rows", len(list))
	}
}

func TestTLSLibraryCoverageAppUploadBeatsLibraryAndVersionsArePruned(t *testing.T) {
	secrets := newFakeDomainTLSCertSecrets()
	rt, db := newTestRouterWithDomainTLSCertSecrets(t, secrets)
	seedAppWithDomains(t, db, "app.example.com", "own.example.com", "example.com")
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	now := time.Now()
	certPEM, keyPEM := genLibraryPair(t, []string{"*.example.com"}, now.Add(-time.Hour), now.AddDate(0, 6, 0))
	if err := db.SetDomainTLSCert(ctx, "own.example.com", now, now.AddDate(1, 0, 0)); err != nil {
		t.Fatal(err)
	}
	body := libraryBody(t, map[string]any{"cert": certPEM, "key": keyPEM})
	rec := tlsLibraryDo(t, rt, cookie, http.MethodPost, "/api/v1/tls/library", body)
	var c tlsLibraryCertResource
	_ = json.Unmarshal(rec.Body.Bytes(), &c)
	if rec.Code != http.StatusCreated || strings.Join(c.ServedHosts, ",") != "app.example.com" {
		t.Fatalf("add = %d %+v", rec.Code, c)
	}
	rec = tlsLibraryDo(t, rt, cookie, http.MethodGet, "/api/v1/tls/library/coverage", "")
	var cov tlsLibraryCoverageResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &cov)
	sources := map[string]string{}
	for _, h := range cov.Hosts {
		sources[h.Host] = h.Source
	}
	if sources["own.example.com"] != tlsSourceAppUpload || sources["app.example.com"] != tlsSourceLibrary || sources["example.com"] != tlsSourceAutomatic {
		t.Fatalf("sources = %v", sources)
	}

	for range 3 {
		if rec := tlsLibraryDo(t, rt, cookie, http.MethodPut, "/api/v1/tls/library/"+c.ID, body); rec.Code != http.StatusOK {
			t.Fatalf("replace = %d %s", rec.Code, rec.Body.String())
		}
	}
	vs, err := db.ListTLSLibraryVersions(ctx, c.ID)
	if err != nil || len(vs) != 3 || vs[0].Version != 4 {
		t.Fatalf("kept versions = %+v, %v", vs, err)
	}
	for k := range secrets.values {
		if strings.Contains(k, c.ID+"/v"+strconv.Itoa(1)+"-") {
			t.Fatalf("key of a pruned version left behind: %s", k)
		}
	}
}
