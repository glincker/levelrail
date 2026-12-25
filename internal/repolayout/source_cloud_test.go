package repolayout

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
)

type cannedTransport struct {
	t      *testing.T
	auth   string
	host   string
	status int
	bodies map[string]string
}

func (c cannedTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host != c.host || r.URL.Scheme != "https" {
		c.t.Errorf("request left the provider api: %s", r.URL)
	}
	if got := r.Header.Get("Authorization"); got != c.auth {
		c.t.Errorf("authorization = %q, want %q", got, c.auth)
	}
	status := c.status
	body, ok := c.bodies[r.URL.Path]
	if !ok && status == 0 {
		status = http.StatusNotFound
	}
	if status == 0 {
		status = http.StatusOK
	}
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
}

func cannedSource(t *testing.T, repoURL, ref string, tr cannedTransport) Source {
	t.Helper()
	tr.t = t
	src, err := NewAPISource(&http.Client{Transport: tr}, repoURL, ref, "tok", Hosts{})
	if err != nil {
		t.Fatalf("NewAPISource: %v", err)
	}
	return src
}

func TestBitbucketCloudSource(t *testing.T) {
	const repo = "/2.0/repositories/acme/web"
	tr := cannedTransport{host: "api.bitbucket.org", auth: "Bearer tok", bodies: map[string]string{
		repo:                           `{"mainbranch":{"name":"trunk"}}`,
		repo + "/refs/branches/feat/x": `{"target":{"hash":"abc"}}`,
		repo + "/src/abc/":             `{"values":[{"path":"package.json","type":"commit_file"},{"path":"src","type":"commit_directory"}]}`,
		repo + "/src/abc/package.json": `{}`,
	}}
	src := cannedSource(t, "https://bitbucket.org/acme/web.git", "feat/x", tr)
	paths, truncated, err := src.Paths(context.Background())
	if err != nil || truncated || !slices.Equal(paths, []string{"package.json"}) {
		t.Fatalf("Paths = %v %v %v", paths, truncated, err)
	}
	if b, err := src.Read(context.Background(), "package.json", 10); err != nil || string(b) != "{}" {
		t.Fatalf("Read = %q %v", b, err)
	}
	if db, err := src.(DefaultBrancher).DefaultBranch(context.Background()); err != nil || db != "trunk" {
		t.Fatalf("DefaultBranch = %q %v", db, err)
	}
}

func TestBitbucketCloudSourceRefusesForeignNextLink(t *testing.T) {
	const repo = "/2.0/repositories/acme/web"
	tr := cannedTransport{host: "api.bitbucket.org", auth: "Bearer tok", bodies: map[string]string{
		repo + "/refs/branches/main": `{"target":{"hash":"abc"}}`,
		repo + "/src/abc/":           `{"values":[],"next":"https://evil.example/steal"}`,
	}}
	if _, _, err := cannedSource(t, "https://bitbucket.org/acme/web", "main", tr).Paths(context.Background()); err == nil {
		t.Fatal("want an error for a next link off the api")
	}
}

func TestAzureSource(t *testing.T) {
	const repo = "/org/My%20Project/_apis/git/repositories/web"
	decoded, _ := url.PathUnescape(repo)
	tr := cannedTransport{host: "dev.azure.com", auth: AzureAuth("tok"), bodies: map[string]string{
		decoded:            `{"defaultBranch":"refs/heads/trunk"}`,
		decoded + "/items": `{"value":[{"path":"/","isFolder":true},{"path":"/go.mod"}]}`,
	}}
	src := cannedSource(t, "https://org@dev.azure.com/org/My%20Project/_git/web", "trunk", tr)
	paths, _, err := src.Paths(context.Background())
	if err != nil || !slices.Equal(paths, []string{"go.mod"}) {
		t.Fatalf("Paths = %v %v", paths, err)
	}
	if db, err := src.(DefaultBrancher).DefaultBranch(context.Background()); err != nil || db != "trunk" {
		t.Fatalf("DefaultBranch = %q %v", db, err)
	}
}

func TestAzureSignInPageIsUnauthorized(t *testing.T) {
	tr := cannedTransport{host: "dev.azure.com", auth: AzureAuth("tok"), status: http.StatusNonAuthoritativeInfo}
	_, _, err := cannedSource(t, "https://dev.azure.com/org/p/_git/web", "main", tr).Paths(context.Background())
	var se *StatusError
	if !errors.As(err, &se) || se.Status != http.StatusUnauthorized {
		t.Fatalf("err = %v, want 401", err)
	}
}

func TestAzureRepoAPI(t *testing.T) {
	cases := map[string]string{
		"https://dev.azure.com/org/proj/_git/web":         "https://dev.azure.com/org/proj/_apis/git/repositories/web",
		"https://dev.azure.com/org/_git/web":              "https://dev.azure.com/org/web/_apis/git/repositories/web",
		"http://org.visualstudio.com/proj/_git/web":       "https://org.visualstudio.com/proj/_apis/git/repositories/web",
		"https://tfs.example.com/tfs/Coll/proj/_git/web":  "https://tfs.example.com/tfs/Coll/proj/_apis/git/repositories/web",
		"https://dev.azure.com/_git/web":                  "",
		"https://dev.azure.com/org/proj/web":              "",
		"https://dev.azure.com/org/../_git/web":           "",
		"https://dev.azure.com/org/proj/_git/web/pulls/1": "",
	}
	for in, want := range cases {
		u, err := url.Parse(in)
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := AzureRepoAPI(u); got != want {
			t.Errorf("AzureRepoAPI(%s) = %q, want %q", in, got, want)
		}
	}
}
