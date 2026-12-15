package forgepreset_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/glincker/levelrail/internal/giteaapp"
	"github.com/glincker/levelrail/internal/gitprovider"
	"github.com/glincker/levelrail/internal/gitprovider/forgepreset"
)

// hostRewrite sends every request to the fake server, so the preset host is used without any live call.
type hostRewrite struct{ target *url.URL }

func (h hostRewrite) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.URL.Scheme, r.URL.Host = h.target.Scheme, h.target.Host
	return http.DefaultTransport.RoundTrip(r)
}

func TestCodebergPreset_ListsReposThroughGiteaClient(t *testing.T) {
	p, ok := forgepreset.Lookup("Codeberg")
	if !ok || p.Kind != "forgejo" || p.Host() != "codeberg.org" || p.APIBase != "https://codeberg.org/api/v1" {
		t.Fatalf("preset = %+v ok=%v", p, ok)
	}
	if back, ok := forgepreset.ForHost("CODEBERG.ORG"); !ok || back.ID != "codeberg" {
		t.Fatalf("ForHost = %+v ok=%v", back, ok)
	}
	var gotAuth, gotHost string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotHost = r.Header.Get("Authorization"), r.Host
		if r.URL.Path != "/api/v1/user/repos" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode([]map[string]any{{"full_name": "me/site", "clone_url": "https://codeberg.org/me/site.git"}})
	}))
	defer srv.Close()
	target, _ := url.Parse(srv.URL)
	c := &giteaapp.Client{HTTP: &http.Client{Transport: hostRewrite{target}}}

	got, _, err := c.ListRepos(t.Context(), p.InstanceURL, "tok", gitprovider.ListOptions{})
	if err != nil || len(got) != 1 || got[0].FullName != "me/site" {
		t.Fatalf("repos = %+v err=%v", got, err)
	}
	if gotAuth != "Bearer tok" || gotHost != "codeberg.org" {
		t.Errorf("auth=%q host=%q, want Bearer tok at codeberg.org", gotAuth, gotHost)
	}
}
