package secretprovider

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const (
	fakeAWSCreds   = "AKIAFAKEFAKEFAKE:fake-secret-access-key-for-tests" //nolint:gosec // test fixture, not a credential
	fakeAWSPayload = "super-secret-db-password"
)

func TestAWSSecretsManagerFetch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential=AKIAFAKEFAKEFAKE/") ||
			r.Header.Get("X-Amz-Target") != "secretsmanager.GetSecretValue" || r.Header.Get("Content-Type") != "application/x-amz-json-1.1" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		buf := make([]byte, 512)
		n, _ := r.Body.Read(buf)
		body := string(buf[:n])
		switch {
		case strings.Contains(body, "missing"):
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"__type":"ResourceNotFoundException","message":"` + fakeAWSPayload + `"}`))
		case strings.Contains(body, "bin"):
			_, _ = w.Write([]byte(`{"SecretBinary":"c2VjcmV0"}`))
		default:
			_, _ = w.Write([]byte(`{"SecretString":"{\"password\":\"` + fakeAWSPayload + `\",\"user\":\"app\"}"}`))
		}
	}))
	defer srv.Close()
	cfg := Config{Name: "aws", Type: TypeAWSSM, Region: "us-east-1", BaseURL: srv.URL}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("validate: %v", err)
	}
	r := NewResolver()
	fetch := func(ref string) (string, error) {
		parsed, ok, err := ParseRef(ref)
		if !ok || err != nil {
			t.Fatalf("parse %q: %v %v", ref, ok, err)
		}
		return r.Fetch(context.Background(), cfg, fakeAWSCreds, parsed, tunables())
	}
	if v, err := fetch("awssm://aws/prod/db#password?version_stage=AWSCURRENT"); err != nil || v != fakeAWSPayload {
		t.Fatalf("json key read = %q, %v", v, err)
	}
	_, err := fetch("awssm://aws/missing")
	if !errors.Is(err, ErrNotFound) || strings.Contains(err.Error(), fakeAWSPayload) || strings.Contains(err.Error(), "fake-secret-access-key") {
		t.Fatalf("missing secret error = %v", err)
	}
	if _, err := fetch("awssm://aws/bin"); !errors.Is(err, ErrBinarySecret) {
		t.Fatalf("binary secret error = %v", err)
	}
	if _, ok, err := ParseRef("awssm://aws/x?other=1"); !ok || err == nil {
		t.Fatalf("unknown query option must be refused, got %v", err)
	}
}
