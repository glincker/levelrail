package api

import (
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

func TestDSNIsOurs(t *testing.T) {
	base := "https://deploy.example.com/api/v1/sentry/1"
	tests := []struct {
		dsn  string
		want bool
	}{
		{"https://web.current@old.example.com/api/v1/sentry/1", true},
		{"https://web.other@old.example.com/api/v1/sentry/1", false},
		{"https://key@deploy.example.com/api/v1/sentry/1", true},
		{"https://key@o1.ingest.sentry.io/2", false},
		{"", false},
	}
	for _, tc := range tests {
		if got := dsnIsOurs(tc.dsn, base, "web.current"); got != tc.want {
			t.Errorf("dsnIsOurs(%q) = %v, want %v", tc.dsn, got, tc.want)
		}
	}
}

func TestErrorTrackingApplyUsesTheConfiguredAddressAndKeepsTheKey(t *testing.T) {
	f, _ := newTraceSwitchFixture(t)
	tel, err := telemetry.Open(t.Context(), t.TempDir()+"/e.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Close() })
	WithErrorStore(tel)(f.rt)
	const path = "/api/v1/apps/web/error-tracking/apply"
	key := func() string {
		t.Helper()
		k, err := f.rt.errorIngestKey(t.Context(), "web")
		if err != nil {
			t.Fatal(err)
		}
		return k
	}

	f.do(t, f.cookie, http.MethodPost, path, `{}`, http.StatusOK)
	first := key()
	dsn, err := f.rt.secrets.Resolve(t.Context(), "web", sentryDSNKey)
	if err != nil || first == "" || dsn != "https://"+first+"@panel.example.com/api/v1/sentry/"+sentryProjectID {
		t.Fatalf("dsn = %q, err = %v", strings.ReplaceAll(dsn, first, "KEY"), err)
	}

	if err := f.db.UpdateIngressSettings(t.Context(), store.IngressSettings{PrimaryDomain: "new.example.com"}); err != nil {
		t.Fatal(err)
	}
	preview := f.do(t, f.cookie, http.MethodPost, path, `{"preview":true}`, http.StatusOK).Body.String()
	if !strings.Contains(preview, errorTrackingUpdates) {
		t.Fatalf("own DSN after a domain change = %s", preview)
	}
	f.do(t, f.cookie, http.MethodPost, path, `{}`, http.StatusOK)
	if key() != first {
		t.Fatal("applying again replaced the key the running app sends with")
	}

	if err := f.db.UpdateIngressSettings(t.Context(), store.IngressSettings{}); err != nil {
		t.Fatal(err)
	}
	f.do(t, f.cookie, http.MethodPost, path, `{}`, http.StatusConflict)
	f.do(t, f.cookie, http.MethodPost, path, `{"remove":true}`, http.StatusOK)
	if key() != "" {
		t.Fatal("remove left the key behind")
	}
}
