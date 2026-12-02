package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/kit/dockerhub"
)

// tagBrowseHub wraps a real client pointed at a fake Hub. Validation is
// stubbed so saving a credential does not need the whole Hub token flow.
type tagBrowseHub struct {
	*dockerhub.Client
}

func (tagBrowseHub) CachedValidate(context.Context, dockerhub.Credentials, time.Duration, bool) (dockerhub.CachedValidation, error) {
	return dockerhub.CachedValidation{CheckedAt: time.Now()}, nil
}

func (tagBrowseHub) SearchRepositories(context.Context, string, int) ([]dockerhub.Repository, error) {
	return nil, nil
}

func (tagBrowseHub) ListTags(context.Context, string, string, int) ([]dockerhub.Tag, error) {
	return nil, nil
}

type tagFakeHub struct {
	tagCalls  atomic.Int32
	anonCalls atomic.Int32
	lastName  atomic.Value
	status    int
}

func newTagFakeHub(t *testing.T) (*tagFakeHub, *dockerhub.Client) {
	t.Helper()
	f := &tagFakeHub{status: http.StatusOK}
	tags := func(w http.ResponseWriter, r *http.Request) {
		f.tagCalls.Add(1)
		f.lastName.Store(r.URL.Query().Get("name"))
		if r.Header.Get("Authorization") == "" {
			f.anonCalls.Add(1)
		}
		if f.status != http.StatusOK {
			w.Header().Set("Retry-After", "30")
			w.WriteHeader(f.status)
			return
		}
		_, _ = w.Write([]byte(`{"count":3,"next":null,"results":[
			{"name":"1.27","full_size":50000000,"last_updated":"2026-11-01T00:00:00Z","images":[{"architecture":"amd64","os":"linux"}]},
			{"name":"1.27-alpine","full_size":20000000,"last_updated":"2026-11-02T00:00:00Z","images":[]},
			{"name":"latest","full_size":50000000,"last_updated":"2026-11-03T00:00:00Z","images":[]}]}`))
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/v2/repositories/library/nginx/tags", tags)
	mux.HandleFunc("/v2/namespaces/library/repositories/nginx/tags", tags)
	mux.HandleFunc("/v2/auth/token", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"access_token":"hub-bearer"}`))
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"token":"reg-token","expires_in":300}`))
	})
	mux.HandleFunc("/v2/ratelimitpreview/test/manifests/latest", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("RateLimit-Limit", "100;w=21600")
		w.Header().Set("RateLimit-Remaining", "7;w=21600")
		w.Header().Set("Docker-RateLimit-Source", "203.0.113.9")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return f, &dockerhub.Client{HTTP: srv.Client(), BaseURL: srv.URL, AuthURL: srv.URL, RegistryURL: srv.URL}
}

func getTagBrowse(t *testing.T, rt *Router, cookie *http.Cookie, target string) (*httptest.ResponseRecorder, dockerHubTagBrowseResponse) {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, target, ""))
	var out dockerHubTagBrowseResponse
	if rec.Code == http.StatusOK {
		if err := json.NewDecoder(strings.NewReader(rec.Body.String())).Decode(&out); err != nil {
			t.Fatalf("decode: %v", err)
		}
	}
	return rec, out
}

func TestDockerHubTagBrowse_AnonymousFilterCacheAndLimits(t *testing.T) {
	hub, client := newTagFakeHub(t)
	rt, db := newTestRouter(t)
	rt.dockerHubClient = tagBrowseHub{client}
	cookie := loginTestSession(t, rt, db)

	rec, got := getTagBrowse(t, rt, cookie, "/api/v1/registries/dockerhub/tags?image=nginx&q=1.27&limit=5")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d %s", rec.Code, rec.Body.String())
	}
	if got.Authenticated || got.Image != "library/nginx" || len(got.Tags) != 2 || got.Tags[0].Name != "1.27-alpine" || got.Tags[0].SizeBytes != 20000000 {
		t.Fatalf("got %+v", got)
	}
	if hub.lastName.Load() != "1.27" || hub.anonCalls.Load() != 1 {
		t.Fatalf("name filter %v anon calls %d", hub.lastName.Load(), hub.anonCalls.Load())
	}
	if got.PullLimit == nil || got.PullLimit.Remaining != 7 || rec.Header().Get("RateLimit-Remaining") != "7;w=21600" {
		t.Fatalf("pull limit %+v headers %v", got.PullLimit, rec.Header())
	}

	rec, got = getTagBrowse(t, rt, cookie, "/api/v1/registries/dockerhub/tags?image=docker.io/library/nginx:latest&q=1.27&limit=5")
	if rec.Code != http.StatusOK || !got.Cached || hub.tagCalls.Load() != 1 {
		t.Fatalf("second call cached=%v hub calls=%d", got.Cached, hub.tagCalls.Load())
	}

	_, got = getTagBrowse(t, rt, cookie, "/api/v1/registries/dockerhub/tags?image=nginx&limit=1")
	if len(got.Tags) != 1 || !got.HasMore {
		t.Fatalf("limit cap: %+v", got)
	}
}

func TestDockerHubTagBrowse_UsesSavedTokenAndNeverReturnsIt(t *testing.T) {
	hub, client := newTagFakeHub(t)
	setter := &fakeRegistryCredentialSecretsSetter{resolveValue: "dckr_pat_topsecret"}
	rt, db := newTestRouterWithRegistryCredentialSecrets(t, setter)
	rt.dockerHubClient = tagBrowseHub{client}
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/registry-credentials", hubCreateBody))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body.String())
	}

	rec, got := getTagBrowse(t, rt, cookie, "/api/v1/registries/dockerhub/tags?image=library/nginx")
	if rec.Code != http.StatusOK || !got.Authenticated || hub.anonCalls.Load() != 0 {
		t.Fatalf("status %d authenticated=%v anon=%d", rec.Code, got.Authenticated, hub.anonCalls.Load())
	}
	if strings.Contains(rec.Body.String(), "topsecret") {
		t.Fatal("response leaks the token")
	}
}

func TestDockerHubTagBrowse_Errors(t *testing.T) {
	hub, client := newTagFakeHub(t)
	rt, db := newTestRouter(t)
	rt.dockerHubClient = tagBrowseHub{client}
	cookie := loginTestSession(t, rt, db)

	for _, bad := range []string{"", "a/b/c", "../etc", "UP%20per", "x?limit=0"} {
		rec, _ := getTagBrowse(t, rt, cookie, "/api/v1/registries/dockerhub/tags?image="+bad)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("image %q status %d", bad, rec.Code)
		}
	}
	rec, _ := getTagBrowse(t, rt, cookie, "/api/v1/registries/dockerhub/tags?image=nginx&limit=abc")
	if rec.Code != http.StatusBadRequest {
		t.Errorf("bad limit status %d", rec.Code)
	}

	hub.status = http.StatusTooManyRequests
	rec, _ = getTagBrowse(t, rt, cookie, "/api/v1/registries/dockerhub/tags?image=nginx&q=zz")
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") != "30" {
		t.Errorf("rate limited: %d %v", rec.Code, rec.Header())
	}

	rt.dockerHubClient = &fakeDockerHubClient{}
	rec, _ = getTagBrowse(t, rt, cookie, "/api/v1/registries/dockerhub/tags?image=nginx")
	if rec.Code != http.StatusNotImplemented {
		t.Errorf("no browser: %d", rec.Code)
	}

	anon := httptest.NewRecorder()
	rt.Handler().ServeHTTP(anon, httptest.NewRequest(http.MethodGet, "/api/v1/registries/dockerhub/tags?image=nginx", nil))
	if anon.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated: %d", anon.Code)
	}
}

func TestParseDockerHubImage(t *testing.T) {
	t.Parallel()
	cases := map[string][2]string{
		"nginx":                           {"library", "nginx"},
		"Bitnami/Redis:7":                 {"bitnami", "redis"},
		"docker.io/library/nginx:1.27":    {"library", "nginx"},
		"nginx@sha256:abc":                {"library", "nginx"},
		"index.docker.io/acme/app":        {"acme", "app"},
		"registry.example.com:5000/a/b/c": {},
	}
	for in, want := range cases {
		ns, repo, ok := parseDockerHubImage(in)
		if want == ([2]string{}) {
			if ok {
				t.Errorf("%q should be rejected", in)
			}
			continue
		}
		if !ok || ns != want[0] || repo != want[1] {
			t.Errorf("%q = %q %q %v", in, ns, repo, ok)
		}
	}
}
