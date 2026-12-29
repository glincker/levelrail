package api

import (
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestBuildBootEnvCarriesNoLiveCredential(t *testing.T) {
	svc := &store.DesiredService{
		Env: map[string]string{
			"APP_NAME": "shop", "SENTRY": "https://key@sentry.example.com/1", "SLACK_WEBHOOK_URL": "https://hooks.example.com/x",
			"REPORT": "tcp(db-main:5432)", "API_TOKEN": "abc", "STRIPE_KEY": "sk", "DOCS_URL": "https://docs.example.com/t/abc",
		},
		SecretEnv:   []store.SecretEnvRef{{Name: "SECRET_KEY_BASE"}},
		DatabaseEnv: map[string]store.DatabaseEnvRef{"DATABASE_URL": {Database: "main", Field: "url"}, "OTHER_URL": {Database: "other", Field: "url"}},
	}
	got, refusal, err := buildBootEnv(svc, "main", bootCopy{host: "copy", database: "main", password: "pw", liveHosts: []string{"db-main"}}, nil)
	if err != nil || refusal != "" {
		t.Fatalf("refusal %q, err %v", refusal, err)
	}
	if got.env["DATABASE_URL"] != "postgres://main:pw@copy:5432/main?sslmode=disable" || got.env["APP_NAME"] != "shop" { //nolint:gosec // fake test password
		t.Errorf("env = %v", got.env)
	}
	if want := []string{"API_TOKEN", "DOCS_URL", "OTHER_URL", "REPORT", "SENTRY", "SLACK_WEBHOOK_URL", "STRIPE_KEY"}; !slices.Equal(got.left, want) {
		t.Errorf("left out = %v, want %v", got.left, want)
	}
	if len(got.env["SECRET_KEY_BASE"]) != 64 {
		t.Errorf("secret placeholder = %q", got.env["SECRET_KEY_BASE"])
	}
}

func TestBootMaskerHidesAllButAllowedValues(t *testing.T) {
	svc := &store.DesiredService{DatabaseEnv: map[string]store.DatabaseEnvRef{"PGHOST": {Database: "main", Field: "host"}}}
	mask := bootMasker(map[string]string{"NODE_ENV": "production", "PGHOST": "lr-debug-rdb-copy", "PLAIN": "internal-tenant-77"}, svc, "main")
	got := mask.Mask("production lr-debug-rdb-copy internal-tenant-77")
	if strings.Contains(got, "internal-tenant-77") || !strings.Contains(got, "production") || !strings.Contains(got, "lr-debug-rdb-copy") {
		t.Errorf("masked = %q", got)
	}
}

func TestBuildBootEnvNeedsTheCopyAddress(t *testing.T) {
	svc := &store.DesiredService{DatabaseEnv: map[string]store.DatabaseEnvRef{"DB_PASSWORD": {Database: "main", Field: "password"}}}
	_, refusal, err := buildBootEnv(svc, "main", bootCopy{host: "copy", database: "main", password: "pw"}, nil)
	if err != nil || !strings.Contains(refusal, "address of the copy") {
		t.Fatalf("refusal %q, err %v", refusal, err)
	}
}
