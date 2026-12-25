package gitprovider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLookupRepoFollowsRenameOnSameHostOnly(t *testing.T) {
	t.Parallel()
	var leaked string
	foreign := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { leaked = r.Header.Get("Authorization") }))
	defer foreign.Close()
	forge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/acme/shop":
			http.Redirect(w, r, "/repositories/1", http.StatusMovedPermanently)
		case "/repositories/1":
			_, _ = w.Write([]byte(`{"full_name":"acme-labs/shop","default_branch":"main"}`))
		case "/repos/acme/away":
			http.Redirect(w, r, foreign.URL+"/x", http.StatusMovedPermanently)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer forge.Close()
	target := RepoTarget{Flavor: FlavorGitHub, APIBase: forge.URL, Path: "acme/shop", Token: "test-token"}

	info, err := LookupRepo(context.Background(), forge.Client(), target)
	if err != nil || info.Path != "acme-labs/shop" || info.DefaultBranch != "main" {
		t.Fatalf("renamed: %+v %v", info, err)
	}
	target.Path = "acme/away"
	if _, err := LookupRepo(context.Background(), forge.Client(), target); err == nil || leaked != "" {
		t.Fatalf("foreign redirect: err=%v leaked=%q", err, leaked)
	}
	target.Path = "acme/shop"
	found, err := CommitExists(context.Background(), forge.Client(), target, "abc")
	if err != nil || found {
		t.Fatalf("missing commit: found=%v err=%v", found, err)
	}
}
