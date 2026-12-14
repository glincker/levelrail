package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

const registrarBase = "/api/v1/cloudflare/registrar/domains"

func registrarSetup(t *testing.T, empty bool) (*atomic.Int32, *Router, *http.Cookie, *store.DB) {
	t.Helper()
	var puts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ok := func(result string) { _, _ = fmt.Fprintf(w, `{"success":true,"result":%s}`, result) }
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/accounts/acc1/registrar/domains":
			if empty {
				ok(`[]`)
				return
			}
			ok(`[{"name":"example.com","expires_at":"2027-05-01T00:00:00Z","auto_renew":true,"locked":true,"privacy":true}]`)
		case r.Method == http.MethodGet && r.URL.Path == "/accounts/acc1/registrar/domains/example.com":
			ok(`{"name":"example.com","expires_at":"2027-05-01T00:00:00Z","auto_renew":true,"locked":true,"privacy":true}`)
		case r.Method == http.MethodGet && r.URL.Path == "/zones":
			ok(`[{"id":"` + tokensZoneID + `","name":"example.com"}]`)
		case r.Method == http.MethodPut && r.URL.Path == "/accounts/acc1/registrar/domains/example.com":
			puts.Add(1)
			ok(`{"name":"example.com","expires_at":"2027-05-01T00:00:00Z","auto_renew":true,"locked":false,"privacy":true}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = fmt.Fprint(w, `{"success":false,"errors":[{"code":7003,"message":"not found"}]}`)
		}
	}))
	t.Cleanup(srv.Close)
	cloudflareConsoleBase = srv.URL
	t.Cleanup(func() { cloudflareConsoleBase = "" })
	rt, db := newTestRouter(t)
	rt.cloudflareHub = protectHubFake{}
	return &puts, rt, loginTestSession(t, rt, db), db
}

func TestCloudflareRegistrarListAndEmptyArray(t *testing.T) {
	_, rt, cookie, _ := registrarSetup(t, false)
	rec := doPolicy(t, rt, cookie, http.MethodGet, registrarBase, "")
	var out struct {
		Domains []struct {
			Name   string  `json:"name"`
			ZoneID *string `json:"zone_id"`
			Locked bool    `json:"locked"`
		} `json:"domains"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK || len(out.Domains) != 1 || out.Domains[0].ZoneID == nil || !out.Domains[0].Locked {
		t.Fatalf("list = %d %s", rec.Code, rec.Body)
	}
	_, rt, cookie, _ = registrarSetup(t, true)
	rec = doPolicy(t, rt, cookie, http.MethodGet, registrarBase, "")
	if !strings.Contains(rec.Body.String(), `"domains":[]`) {
		t.Fatalf("empty list must be an array: %s", rec.Body)
	}
}

func TestCloudflareRegistrarUnlockNeedsStepUp(t *testing.T) {
	puts, rt, cookie, db := registrarSetup(t, false)
	path := registrarBase + "/example.com"
	dry := doPolicy(t, rt, cookie, http.MethodPut, path, `{"locked":false,"dry_run":true}`)
	if dry.Code != http.StatusOK || !strings.Contains(dry.Body.String(), `"critical":true`) {
		t.Fatalf("dry run = %d %s", dry.Code, dry.Body)
	}
	if rec := doPolicy(t, rt, cookie, http.MethodPut, path, `{"locked":false}`); rec.Code != http.StatusForbidden || puts.Load() != 0 {
		t.Fatalf("unlock without step-up = %d %s", rec.Code, rec.Body)
	}
	if rec := doPolicy(t, rt, cookie, http.MethodPut, path, `{"auto_renew":false}`); rec.Code != http.StatusForbidden || puts.Load() != 0 {
		t.Fatalf("auto renew off without step-up = %d %s", rec.Code, rec.Body)
	}
	if rec := doPolicy(t, rt, cookie, http.MethodPut, path, `{"auto_renew":true}`); rec.Code != http.StatusOK || puts.Load() != 1 {
		t.Fatalf("turning auto renew on = %d %s", rec.Code, rec.Body)
	}
	grantStepUp(t, rt, cookie)
	if rec := doPolicy(t, rt, cookie, http.MethodPut, path, `{"locked":false}`); rec.Code != http.StatusOK || puts.Load() != 2 || !auditHasAction(t, db, "cloudflare.registrar.update") {
		t.Fatalf("unlock with step-up = %d %s", rec.Code, rec.Body)
	}
	if rec := doPolicy(t, rt, cookie, http.MethodPut, path, `{}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty patch = %d", rec.Code)
	}
}
