package azuredevops

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/gitprovider"
)

func TestStatuses(t *testing.T) {
	const repo = "/acme/Shop/_apis/git/repositories/app"
	var posts []string
	var bodies []statusBody
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var b statusBody
			_ = json.NewDecoder(r.Body).Decode(&b)
			posts, bodies = append(posts, r.URL.Path), append(bodies, b)
			return
		}
		switch r.URL.Path {
		case repo + "/pullrequests":
			_, _ = w.Write([]byte(`{"value":[{"pullRequestId":4,"lastMergeSourceCommit":{"commitId":"abc"}},{"pullRequestId":5,"lastMergeSourceCommit":{"commitId":"other"}}]}`))
		case repo + "/pullRequests/4/iterations":
			_, _ = w.Write([]byte(`{"value":[{"id":1,"sourceRefCommit":{"commitId":"old"}},{"id":2,"sourceRefCommit":{"commitId":"abc"}}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c, base, ctx := &Client{HTTP: srv.Client()}, srv.URL+"/acme", context.Background()
	s := Status{State: StatusSucceeded, Context: "levelrail/deploy/shop", Description: "ok"}

	if err := c.CreateCommitStatus(ctx, base, "pat", "Shop/app", "abc", s); err != nil {
		t.Fatal(err)
	}
	if err := c.CreatePullRequestStatuses(ctx, base, "pat", "Shop/app", "abc", s, gitprovider.ListOptions{}); err != nil {
		t.Fatal(err)
	}
	if want := []string{repo + "/commits/abc/statuses", repo + "/pullRequests/4/statuses"}; !slices.Equal(posts, want) {
		t.Fatalf("posts = %v, want %v", posts, want)
	}
	want := statusContext{Genre: "levelrail", Name: "deploy/shop"}
	if bodies[0].Context != want || bodies[0].State != StatusSucceeded || bodies[0].IterationID != 0 || bodies[1].IterationID != 2 {
		t.Fatalf("bodies = %+v", bodies)
	}
	if err := c.CreatePullRequestStatuses(ctx, base, "pat", "Shop/missing", "abc", s, gitprovider.ListOptions{}); err == nil {
		t.Fatal("a failed pull request listing was swallowed")
	}
}

func TestRepoFor(t *testing.T) {
	for _, tc := range []struct{ instance, host, path, want string }{
		{"https://dev.azure.com/acme", "dev.azure.com", "acme/Shop/_git/app", "Shop/app"},
		{"https://dev.azure.com/Acme/", "dev.azure.com", "acme/My Shop/_git/app", "My Shop/app"},
		{"https://dev.azure.com/acme", "dev.azure.com", "acme/_git/app", "app/app"},
		{"https://dev.azure.com/acme", "acme.visualstudio.com", "DefaultCollection/Shop/_git/app", "Shop/app"},
		{"https://acme.visualstudio.com", "dev.azure.com", "acme/Shop/_git/app", "Shop/app"},
		{"https://dev.azure.com/acme", "dev.azure.com", "other/Shop/_git/app", ""},
		{"https://dev.azure.com/acme", "other.visualstudio.com", "Shop/_git/app", ""},
		{"https://dev.azure.com/acme", "github.com", "acme/app", ""},
		{"https://tfs.corp/tfs/Main", "tfs.corp", "tfs/Main/Shop/_git/app", "Shop/app"},
		{"https://tfs.corp/tfs/Main", "tfs.corp", "tfs/Other/Shop/_git/app", ""},
		{"https://tfs.corp/tfs/Main", "evil.example", "tfs/Main/Shop/_git/app", ""},
		{"https://dev.azure.com/acme", "", "", ""},
	} {
		got, ok := RepoFor(tc.instance, tc.host, tc.path)
		if got != tc.want || ok != (tc.want != "") {
			t.Errorf("RepoFor(%q, %q, %q) = %q, %t, want %q", tc.instance, tc.host, tc.path, got, ok, tc.want)
		}
	}
}
