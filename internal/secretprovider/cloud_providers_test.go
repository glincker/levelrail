package secretprovider

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func readRef(t *testing.T, r *Resolver, cfg Config, token, v string) (string, error) {
	t.Helper()
	ref, ok, err := ParseRef(v)
	if !ok || err != nil {
		t.Fatalf("parse %s: %v", v, err)
	}
	if ref.String() != v {
		t.Fatalf("round trip %q gave %q", v, ref.String())
	}
	return r.Fetch(context.Background(), cfg, token, ref, tunables())
}

func TestScalewayReadsDecodedWithinPath(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch {
		case r.Header.Get("X-Auth-Token") != "scw-fake" || r.Header.Get("Authorization") != "":
			w.WriteHeader(http.StatusUnauthorized)
		case q.Get("secret_name") == "missing":
			w.WriteHeader(http.StatusNotFound)
		case r.URL.Path == "/secret-manager/v1beta1/regions/fr-par/secrets-by-path/versions/latest_enabled/access" &&
			q.Get("project_id") == "proj-1" && q.Get("secret_path") == "/app/db":
			_, _ = w.Write([]byte(`{"data":"` + base64.StdEncoding.EncodeToString([]byte("scw-value")) + `"}`))
		default:
			w.WriteHeader(http.StatusTeapot)
		}
	}))
	defer srv.Close()
	r := NewResolver()
	r.defaultBase, r.trustDefaultBase = map[string]string{TypeScaleway: srv.URL}, true
	cfg := Config{Name: "sw", Type: TypeScaleway, Project: "proj-1", Region: "fr-par", Path: "/app"}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	if got, err := readRef(t, r, cfg, "scw-fake", "scwsm://sw/app/db/PASS"); err != nil || got != "scw-value" {
		t.Fatalf("got %q, %v", got, err)
	}
	if _, err := readRef(t, r, cfg, "scw-fake", "scwsm://sw/app/missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want not found, got %v", err)
	}
	if _, err := readRef(t, r, cfg, "scw-fake", "scwsm://sw/other/PASS"); err == nil || !strings.Contains(err.Error(), "outside") {
		t.Fatalf("a path outside the provider's path must fail, got %v", err)
	}
}

func TestPhaseReadsOnlyTheRequestedKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer ServiceAccount ph-fake" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if r.URL.Path != "/v1/secrets/" || r.URL.Query().Get("app_id") != "app-1" || r.URL.Query().Get("env") != "production" {
			w.WriteHeader(http.StatusTeapot)
			return
		}
		_, _ = w.Write([]byte(`[{"key":"OTHER","value":"other","path":"/"},{"key":"API_KEY","value":"phase-value","path":"/"}]`))
	}))
	defer srv.Close()
	cfg := Config{Name: "ph", Type: TypePhase, Project: "app-1", Environment: "production", BaseURL: srv.URL}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	r := NewResolver()
	if got, err := readRef(t, r, cfg, "ph-fake", "phase://ph/API_KEY"); err != nil || got != "phase-value" {
		t.Fatalf("got %q, %v", got, err)
	}
	if _, err := readRef(t, r, cfg, "ph-fake", "phase://ph/ABSENT"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want not found, got %v", err)
	}
	if _, err := readRef(t, r, cfg, "wrong", "phase://ph/API_KEY"); !errors.Is(err, ErrUnauthorized) || !strings.Contains(err.Error(), "SSE") {
		t.Fatalf("want unauthorized with the SSE hint, got %v", err)
	}
}

func TestGCPSecretManagerSignsInOnce(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	endpoint := "http://169.254.169.254/token"
	account, err := json.Marshal(map[string]string{
		"client_email": "svc@example.iam.gserviceaccount.com",
		"private_key":  string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})),
		"token_uri":    endpoint,
	})
	if err != nil {
		t.Fatal(err)
	}
	logins := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/token":
			logins++
			if r.PostFormValue("grant_type") != gcpGrantType || strings.Count(r.PostFormValue("assertion"), ".") != 2 {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(`{"access_token":"gcp-access","expires_in":3600}`))
		case r.Header.Get("Authorization") != "Bearer gcp-access":
			w.WriteHeader(http.StatusUnauthorized)
		case r.URL.Path == "/v1/projects/my-project/secrets/denied/versions/latest:access":
			w.WriteHeader(http.StatusForbidden)
		default:
			_, _ = w.Write([]byte(`{"payload":{"data":"` + base64.StdEncoding.EncodeToString([]byte("gcp-value")) + `"}}`))
		}
	}))
	defer srv.Close()
	r := NewResolver()
	r.defaultBase, r.trustDefaultBase = map[string]string{TypeGCPSM: srv.URL, gcpLoginType: srv.URL}, true
	cfg := Config{Name: "gc", Type: TypeGCPSM, Project: "my-project"}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"gcpsm://gc/db", "gcpsm://gc/db/3"} {
		if got, err := readRef(t, r, cfg, string(account), v); err != nil || got != "gcp-value" {
			t.Fatalf("got %q, %v", got, err)
		}
	}
	if _, err := readRef(t, r, cfg, string(account), "gcpsm://gc/denied"); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("want unauthorized, got %v", err)
	}
	if logins != 1 {
		t.Fatalf("expected one sign in, got %d", logins)
	}
	if err := ValidateCredential(TypeGCPSM, `{"private_key":"sentinel-material"}`); err == nil || strings.Contains(err.Error(), "sentinel") {
		t.Fatalf("bad credential must fail without echoing it, got %v", err)
	}
}

func TestNewProviderConfigRules(t *testing.T) {
	for _, c := range []Config{
		{Name: "a", Type: TypeScaleway, Project: "p", Region: "us-east-1"},
		{Name: "a", Type: TypeScaleway, Project: "p", Region: "fr-par", BaseURL: "https://x.example"},
		{Name: "a", Type: TypePhase, Project: "p"},
		{Name: "a", Type: TypeGCPSM, Project: "Bad Project"},
		{Name: "a", Type: TypeGCPSM, Project: "my-project", Region: "fr-par"},
	} {
		if err := c.Validate(); err == nil {
			t.Fatalf("%+v must be refused", c)
		}
	}
}
