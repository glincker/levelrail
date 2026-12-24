package gitwriteback

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/deploy/secretscan"
)

func TestCheckRefusals(t *testing.T) {
	lim := Limits{MaxFiles: 2, MaxFileBytes: 10, BranchPrefix: "levelrail/"}
	cases := []struct {
		name   string
		req    CommitRequest
		branch string
		want   string
	}{
		{"default branch", CommitRequest{Branch: "main", Message: "m", Changes: []Change{{Path: "a", Content: "x"}}}, "main", RefuseDefaultBranch},
		{"protected name", CommitRequest{Branch: "master", Message: "m", Changes: []Change{{Path: "a", Content: "x"}}}, "trunk", RefuseDefaultBranch},
		{"wrong prefix", CommitRequest{Branch: "fix/a", Message: "m", Changes: []Change{{Path: "a", Content: "x"}}}, "main", RefuseBadBranch},
		{"traversal", CommitRequest{Branch: "levelrail/a", Message: "m", Changes: []Change{{Path: "../a", Content: "x"}}}, "main", RefuseBadPath},
		{"in .git", CommitRequest{Branch: "levelrail/a", Message: "m", Changes: []Change{{Path: "x/.git/config", Content: "x"}}}, "main", RefuseBadPath},
		{"too large", CommitRequest{Branch: "levelrail/a", Message: "m", Changes: []Change{{Path: "a", Content: strings.Repeat("x", 11)}}}, "main", RefuseTooLarge},
		{"binary", CommitRequest{Branch: "levelrail/a", Message: "m", Changes: []Change{{Path: "a", Content: "a\x00b"}}}, "main", RefuseBinary},
		{"no message", CommitRequest{Branch: "levelrail/a", Changes: []Change{{Path: "a", Content: "x"}}}, "main", RefuseNoMessage},
		{"duplicate", CommitRequest{Branch: "levelrail/a", Message: "m", Changes: []Change{{Path: "a", Content: "x"}, {Path: "a", Content: "y"}}}, "main", RefuseDuplicatePath},
	}
	for _, c := range cases {
		got := Check(c.req, c.branch, lim)
		found := false
		for _, r := range got {
			found = found || r.Code == c.want
		}
		if !found {
			t.Errorf("%s: refusals %+v lack %s", c.name, got, c.want)
		}
	}
	ok := CommitRequest{Branch: "levelrail/a", Message: "m", Changes: []Change{{Path: "docs/a.md", Content: "x"}, {Path: "old.txt", Delete: true}}}
	if got := Check(ok, "main", lim); len(got) != 0 {
		t.Errorf("valid request refused: %+v", got)
	}
}

func TestAuthorFor(t *testing.T) {
	over := []string{"acme/web=Web Bot <web@acme.test>", "broken"}
	if id := AuthorFor(Repo{"Acme", "Web"}, "levelrail-bot", "b@x", over); id.Name != "Web Bot" || id.Email != "web@acme.test" {
		t.Errorf("override not applied: %+v", id)
	}
	if id := AuthorFor(Repo{"acme", "api"}, "levelrail-bot", "b@x", over); id.Name != "levelrail-bot" {
		t.Errorf("default not used: %+v", id)
	}
}

func TestWriteRefusesSecretBeforeAnyWrite(t *testing.T) {
	writes := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writes++
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"default_branch": "main"})
	}))
	defer srv.Close()
	g := &GitHub{HTTP: srv.Client(), API: srv.URL}
	req := CommitRequest{Repo: Repo{"a", "b"}, Branch: "levelrail/x", Message: "m", Changes: []Change{{Path: "k.txt", Content: "key = AKIAIOSFODNN7EXAMPLE\naws_secret_access_key = wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY\n"}}} //nolint:gosec // fake credential for the scanner
	out, err := Write(context.Background(), g, "tok", req, Limits{MaxFiles: 5, MaxFileBytes: 1000}, secretscan.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Findings) == 0 || out.Refusals[0].Code != RefuseSecret {
		t.Fatalf("secret not refused: %+v", out)
	}
	if writes != 0 {
		t.Errorf("%d write calls reached the provider", writes)
	}
	for _, f := range out.Findings {
		b, _ := json.Marshal(f)
		if strings.Contains(string(b), "AKIAIOSFODNN7EXAMPLE") {
			t.Error("finding leaks the value")
		}
	}
}

func TestGitHubCommitCreatesBranchAndCommit(t *testing.T) {
	var gotCommit map[string]any
	var refCreated string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("auth header = %q", r.Header.Get("Authorization"))
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /repos/a/b":
			_ = json.NewEncoder(w).Encode(map[string]string{"default_branch": "main"})
		case "GET /repos/a/b/git/ref/heads/levelrail/x":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"Not Found"}`))
		case "GET /repos/a/b/git/ref/heads/main":
			_, _ = w.Write([]byte(`{"object":{"sha":"basesha"}}`))
		case "GET /repos/a/b/git/commits/basesha":
			_, _ = w.Write([]byte(`{"tree":{"sha":"basetree"}}`))
		case "POST /repos/a/b/git/blobs":
			_, _ = w.Write([]byte(`{"sha":"blobsha"}`))
		case "POST /repos/a/b/git/trees":
			_, _ = w.Write([]byte(`{"sha":"newtree"}`))
		case "POST /repos/a/b/git/commits":
			_ = json.NewDecoder(r.Body).Decode(&gotCommit)
			_, _ = w.Write([]byte(`{"sha":"newcommit","html_url":"https://x/c"}`))
		case "POST /repos/a/b/git/refs":
			var in map[string]string
			_ = json.NewDecoder(r.Body).Decode(&in)
			refCreated = in["ref"] + "@" + in["sha"]
			_, _ = w.Write([]byte(`{}`))
		default:
			t.Errorf("unexpected call %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusTeapot)
		}
	}))
	defer srv.Close()
	g := &GitHub{HTTP: srv.Client(), API: srv.URL}
	out, err := Write(context.Background(), g, "tok", CommitRequest{
		Repo: Repo{"a", "b"}, Branch: "levelrail/x", Message: "docs: add a",
		Changes: []Change{{Path: "docs/a.md", Content: "hello"}},
		Author:  Identity{Name: "levelrail-bot", Email: "bot@x"},
	}, Limits{MaxFiles: 5, MaxFileBytes: 1000, BranchPrefix: "levelrail/"}, secretscan.DefaultLimits())
	if err != nil || len(out.Refusals) != 0 {
		t.Fatalf("write failed: %v %+v", err, out)
	}
	if out.Result.CommitSHA != "newcommit" || refCreated != "refs/heads/levelrail/x@newcommit" {
		t.Errorf("result %+v ref %q", out.Result, refCreated)
	}
	author, _ := gotCommit["author"].(map[string]any)
	committer, _ := gotCommit["committer"].(map[string]any)
	if author["name"] != "levelrail-bot" || committer["email"] != "bot@x" {
		t.Errorf("identity not set: %+v", gotCommit)
	}
}

func TestCommitOnPinnedBase(t *testing.T) {
	var parents []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /repos/a/b/git/commits/reviewed":
			_, _ = w.Write([]byte(`{"tree":{"sha":"reviewedtree"}}`))
		case "POST /repos/a/b/git/blobs", "POST /repos/a/b/git/trees":
			_, _ = w.Write([]byte(`{"sha":"x"}`))
		case "POST /repos/a/b/git/commits":
			var in struct {
				Parents []string `json:"parents"`
			}
			_ = json.NewDecoder(r.Body).Decode(&in)
			parents = in.Parents
			_, _ = w.Write([]byte(`{"sha":"newcommit"}`))
		case "POST /repos/a/b/git/refs":
			_, _ = w.Write([]byte(`{}`))
		default:
			// Any branch lookup would pick up a commit nobody reviewed.
			t.Errorf("unexpected call %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusTeapot)
		}
	}))
	defer srv.Close()
	req := CommitRequest{Repo: Repo{"a", "b"}, Base: "main", BaseSHA: "reviewed", Branch: "levelrail/x", Message: "m", Changes: []Change{{Path: "a", Content: "x"}}}
	if _, err := (&GitHub{HTTP: srv.Client(), API: srv.URL}).Commit(context.Background(), "tok", req); err != nil {
		t.Fatal(err)
	}
	if len(parents) != 1 || parents[0] != "reviewed" {
		t.Errorf("parents = %v, want the pinned commit", parents)
	}
	if _, err := (&SSH{}).Commit(context.Background(), "", req); !errors.Is(err, ErrUnsupported) {
		t.Errorf("ssh must refuse a pinned base it cannot honour, got %v", err)
	}
}
