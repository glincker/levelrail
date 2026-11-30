package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestEditDomainsWildcardNeedsRoot(t *testing.T) {
	tests := []struct {
		name     string
		root     bool
		body     string
		wantCode int
	}{
		{"non-root wildcard is refused", false, `{"add":["*.example.com"]}`, http.StatusForbidden},
		{"non-root wildcard in a set is refused", false, `{"set":["*.example.com"]}`, http.StatusForbidden},
		{"non-root exact domain is unchanged", false, `{"add":["app.example.com"],"dns":"off"}`, http.StatusOK},
		// Root passes the root gate and then needs a DNS-01 provider, which the test router has none of.
		{"root wildcard reaches the provider check", true, `{"add":["*.example.com"]}`, http.StatusBadRequest},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rt, db := newTestRouter(t)
			seedAppWithDomains(t, db)
			cookie := loginTestSession(t, rt, db)
			if !tc.root {
				u := storeUserWithAbilitiesForTest(t, db, "writer@example.com", []string{AbilityRead, AbilityWrite})
				cookie = sessionCookieForTest(t, rt, u.ID)
			}
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPatch, "/api/v1/apps/web/domains", tc.body))
			if rec.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tc.wantCode, rec.Body.String())
			}
			svc, err := db.GetDesiredService(context.Background(), "web")
			if err != nil {
				t.Fatal(err)
			}
			if slices.Contains(svc.Domains, "*.example.com") {
				t.Fatalf("a refused wildcard was stored: %v", svc.Domains)
			}
		})
	}
}

func TestRemoveDomainRemovesManagedRecords(t *testing.T) {
	tests := []struct {
		name        string
		remove      func(t *testing.T, f *goLiveFixture)
		wantRecords int
	}{
		{"remove keeps the record by default", func(t *testing.T, f *goLiveFixture) {
			f.patchDomains(t, `{"remove":["app.example.com"]}`)
		}, 1},
		{"remove_dns true deletes the platform record", func(t *testing.T, f *goLiveFixture) {
			f.patchDomains(t, `{"remove":["app.example.com"],"remove_dns":true}`)
		}, 0},
		{"remove_dns false keeps the record", func(t *testing.T, f *goLiveFixture) {
			f.patchDomains(t, `{"remove":["app.example.com"],"remove_dns":false}`)
		}, 1},
		{"app delete keeps the record by default", func(t *testing.T, f *goLiveFixture) {
			if _, err := f.rt.deleteApp(context.Background(), "web"); err != nil {
				t.Fatalf("delete: %v", err)
			}
		}, 1},
		{"app delete with remove_dns deletes the platform record", func(t *testing.T, f *goLiveFixture) {
			ctx := context.WithValue(context.Background(), removeDNSKey{}, true)
			if _, err := f.rt.deleteApp(ctx, "web"); err != nil {
				t.Fatalf("delete: %v", err)
			}
		}, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			// The foreign www record is never tracked, so it must survive every case.
			f := newGoLiveFixture(t, "203.0.113.5", rrOf("www", "198.51.100.7"))
			f.setPolicy(t, `{"auto_dns":true}`)
			seedAppWithDomains(t, f.db)
			f.patchDomains(t, `{"add":["app.example.com"]}`)
			tc.remove(t, f)
			own := 0
			for _, r := range f.mgr.recs {
				switch r.RR().Data {
				case "203.0.113.5":
					own++
				case "198.51.100.7":
				default:
					t.Fatalf("unexpected record %+v", r.RR())
				}
			}
			if own != tc.wantRecords || len(f.mgr.recs) != tc.wantRecords+1 {
				t.Fatalf("records = %+v, want %d platform record(s) plus the foreign one", f.mgr.recs, tc.wantRecords)
			}
		})
	}
}
