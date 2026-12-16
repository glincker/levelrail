package secretprovider

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSSMReadsDecryptedAndSigned(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(r.Header.Get("Authorization"), "/us-east-1/ssm/aws4_request") ||
			r.Header.Get("X-Amz-Target") != "AmazonSSM.GetParameter" || !strings.Contains(string(body), `"WithDecryption":true`) {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if strings.Contains(string(body), "/app/missing") {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"__type":"ParameterNotFound"}`))
			return
		}
		if strings.Contains(string(body), "/app/denied") {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"__type":"AccessDeniedException"}`))
			return
		}
		_, _ = w.Write([]byte(`{"Parameter":{"Value":"ssm-value"}}`))
	}))
	defer srv.Close()
	r := NewResolver()
	r.defaultBase, r.trustDefaultBase = map[string]string{TypeAWSSSM: srv.URL}, true
	cfg := Config{Name: "ps", Type: TypeAWSSSM, Region: "us-east-1"}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	read := func(v string) (string, error) {
		ref, ok, err := ParseRef(v)
		if !ok || err != nil {
			t.Fatalf("parse %s: %v", v, err)
		}
		return r.Fetch(context.Background(), cfg, "AKIAFAKE:fake-secret", ref, tunables())
	}
	if got, err := read("awsps://ps/app/db"); err != nil || got != "ssm-value" {
		t.Fatalf("got %q, %v", got, err)
	}
	if _, err := read("awsps://ps/app/missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want not found, got %v", err)
	}
	if _, err := read("awsps://ps/app/denied"); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("want unauthorized, got %v", err)
	}
}

func TestAzureKVSignsInOnceAndMapsErrors(t *testing.T) {
	logins := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/tenant-1/oauth2/v2.0/token":
			logins++
			if r.PostFormValue("grant_type") != "client_credentials" || r.PostFormValue("client_secret") != "fake:secret" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(`{"access_token":"fake-access","expires_in":3600}`))
		case r.Header.Get("Authorization") != "Bearer fake-access" || r.URL.Query().Get("api-version") != "7.4":
			w.WriteHeader(http.StatusUnauthorized)
		case r.URL.Path == "/secrets/denied":
			w.WriteHeader(http.StatusForbidden)
		case r.URL.Path == "/secrets/missing":
			w.WriteHeader(http.StatusNotFound)
		default:
			_, _ = w.Write([]byte(`{"value":"kv-value"}`))
		}
	}))
	defer srv.Close()
	r := NewResolver()
	r.defaultBase, r.trustDefaultBase = map[string]string{TypeAzureKV: srv.URL, azureLoginType: srv.URL}, true
	cfg := Config{Name: "kv", Type: TypeAzureKV, Project: "my-vault"}
	read := func(v string) (string, error) {
		ref, _, err := ParseRef(v)
		if err != nil {
			t.Fatal(err)
		}
		return r.Fetch(context.Background(), cfg, "tenant-1:client-1:fake:secret", ref, tunables())
	}
	for _, v := range []string{"azkv://kv/db", "azkv://kv/api"} {
		if got, err := read(v); err != nil || got != "kv-value" {
			t.Fatalf("got %q, %v", got, err)
		}
	}
	if logins != 1 {
		t.Fatalf("token must be reused, got %d sign ins", logins)
	}
	if _, err := read("azkv://kv/missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want not found, got %v", err)
	}
	_, err := read("azkv://kv/denied")
	if !errors.Is(err, ErrUnauthorized) || strings.Contains(err.Error(), "fake:secret") {
		t.Fatalf("want unauthorized without the secret, got %v", err)
	}
}

func TestDerivedHostsAreGuarded(t *testing.T) {
	for _, c := range []Config{
		{Name: "kv", Type: TypeAzureKV, Project: "evil.example/x"},
		{Name: "kv", Type: TypeAzureKV, Project: "my-vault", BaseURL: "https://x.example"},
		{Name: "ps", Type: TypeAWSSSM, Region: "us-east-1", BaseURL: "https://x.example"},
		{Name: "ps", Type: TypeAWSSSM, Region: "x.example#"},
	} {
		if c.Validate() == nil {
			t.Fatalf("%+v must be refused", c)
		}
	}
	// Without the test trust flag a loopback host is refused like any public provider.
	r := NewResolver()
	r.defaultBase = map[string]string{azureLoginType: "http://127.0.0.1:1"}
	cfg := Config{Name: "kv", Type: TypeAzureKV, Project: "my-vault"}
	ref, _, _ := ParseRef("azkv://kv/db")
	if _, err := r.Fetch(context.Background(), cfg, "tenant-1:c:s", ref, tunables()); !errors.Is(err, ErrBlockedAddress) {
		t.Fatalf("want blocked, got %v", err)
	}
	if _, err := ParseAzureCredentials("../x:c:s"); err == nil {
		t.Fatal("tenant with a path must be refused")
	}
}
