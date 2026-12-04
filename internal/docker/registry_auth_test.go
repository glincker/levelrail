package docker

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRegistryAuthConfigAndPullKey(t *testing.T) {
	basic := &RegistryAuth{Username: "u", Password: "p"}
	if c := basic.authConfig(); c.Username != "u" || c.Password != "p" || c.RegistryToken != "" {
		t.Fatalf("basic auth changed: %+v", c)
	}
	if pullKey("r", basic) != "r\x00u\x00p" || pullKey("r", nil) != "r\x00" {
		t.Fatal("htpasswd pull keys must stay byte for byte the same")
	}
	bearer := &RegistryAuth{Bearer: "tok"}
	if c := bearer.authConfig(); c.RegistryToken != "tok" || c.Username != "" || c.Password != "" {
		t.Fatalf("bearer must use the token field only: %+v", c)
	}
	if pullKey("r", bearer) == pullKey("r", basic) {
		t.Fatal("bearer and basic pulls must not share a key")
	}
}

func TestPullImageSendsRegistryAuthHeader(t *testing.T) {
	var header string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/_ping"):
			w.Header().Set("Api-Version", "1.47")
		case strings.HasSuffix(r.URL.Path, "/images/create"):
			header = r.Header.Get("X-Registry-Auth")
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"message":"error from registry: unauthorized"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv("DOCKER_HOST", "tcp://"+strings.TrimPrefix(srv.URL, "http://"))
	c, err := NewClient()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })

	err = c.PullImage(context.Background(), "ghcr.io/org/pkg:v1", &RegistryAuth{Username: "bot", Password: "pat"})
	if err == nil || !strings.Contains(err.Error(), "credential was sent to ghcr.io") {
		t.Fatalf("PullImage() error = %v, want the refused-credential hint", err)
	}
	raw, derr := base64.URLEncoding.DecodeString(header)
	if derr != nil {
		t.Fatalf("X-Registry-Auth = %q, not base64: %v", header, derr)
	}
	var got struct{ Username, Password string }
	if err := json.Unmarshal(raw, &got); err != nil || got.Username != "bot" || got.Password != "pat" {
		t.Fatalf("X-Registry-Auth decoded = %s (err %v), want bot/pat", raw, err)
	}

	err = c.PullImage(context.Background(), "ghcr.io/org/pkg:v2", nil)
	if err == nil || !strings.Contains(err.Error(), "no registry credential was sent") {
		t.Fatalf("anonymous PullImage() error = %v, want the no-credential hint", err)
	}
}

func TestPullImageHintsOnStreamedRefusal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/_ping"):
			w.Header().Set("Api-Version", "1.47")
		case strings.HasSuffix(r.URL.Path, "/images/create"):
			_, _ = w.Write([]byte("{\"status\":\"Pulling\"}\n{\"errorDetail\":{\"message\":\"unauthorized\"},\"error\":\"unauthorized\"}\n"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv("DOCKER_HOST", "tcp://"+strings.TrimPrefix(srv.URL, "http://"))
	c, err := NewClient()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })

	err = c.pullImage(context.Background(), "ghcr.io/org/pkg:v3", nil, func(PullEvent) {}, "")
	if err == nil || !strings.Contains(err.Error(), "registry.match_credentials_by_host") {
		t.Fatalf("pullImage() error = %v, want the hint naming the setting", err)
	}
}

func TestPullAuthHintSkipsDaemonSocketErrors(t *testing.T) {
	for _, msg := range []string{
		"permission denied while trying to connect to the Docker daemon socket at unix:///var/run/docker.sock",
		"permission denied while trying to connect to the docker API at unix:///var/run/docker.sock",
	} {
		if got := pullAuthHint("ghcr.io/org/pkg:v1", &RegistryAuth{Username: "bot"}, errors.New(msg)); got != "" {
			t.Errorf("pullAuthHint(%q) = %q, want none", msg, got)
		}
	}
}
