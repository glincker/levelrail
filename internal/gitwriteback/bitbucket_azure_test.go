package gitwriteback

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const testSHA = "0123456789abcdef0123456789abcdef01234567"

func TestBitbucketCommitNewBranch(t *testing.T) {
	const repo = "/repositories/acme/app"
	posted := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, pass, ok := r.BasicAuth(); !ok || user != "me@example.test" || pass != "secret" {
			t.Errorf("credential of %s: %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		switch r.Method + " " + r.URL.Path {
		case "GET " + repo:
			_, _ = io.WriteString(w, `{"mainbranch":{"name":"main"}}`)
		case "GET " + repo + "/refs/branches/main":
			_, _ = io.WriteString(w, `{"target":{"hash":"`+testSHA+`"}}`)
		case "GET " + repo + "/src/" + testSHA + "/run.sh":
			_, _ = io.WriteString(w, `{"type":"commit_file","path":"run.sh","attributes":["executable"]}`)
		case "GET " + repo + "/src/" + testSHA + "/old.txt":
			_, _ = io.WriteString(w, `{"type":"commit_file","path":"old.txt"}`)
		case "GET " + repo + "/refs/branches/levelrail/x":
			if !posted {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = io.WriteString(w, `{"target":{"hash":"c1"}}`)
		case "POST " + repo + "/src":
			posted = true
			form, err := r.MultipartReader()
			if err != nil {
				t.Errorf("form: %v", err)
				return
			}
			got := map[string]string{}
			for {
				part, err := form.NextPart()
				if err != nil {
					break
				}
				raw, _ := io.ReadAll(part)
				got[part.FormName()] = string(raw)
				if exec := strings.Contains(part.Header.Get("Content-Disposition"), `x-attributes="executable"`); exec != (part.FormName() == "/run.sh") {
					t.Errorf("executable flag of %s: %v", part.FormName(), exec)
				}
			}
			for k, want := range map[string]string{
				"message": "m", "author": "bot <bot@example.test>", "branch": "levelrail/x", "parents": testSHA,
				"/run.sh": "new", "/message": "a file named like a field", "files": "/old.txt",
			} {
				if got[k] != want {
					t.Errorf("form %s = %q, want %q", k, got[k], want)
				}
			}
			w.WriteHeader(http.StatusCreated)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	b := &Bitbucket{HTTP: srv.Client(), API: srv.URL}

	res, err := b.Commit(context.Background(), "me@example.test:secret", CommitRequest{
		Repo: Repo{Owner: "acme", Name: "app"}, Branch: "levelrail/x", Message: "m",
		Changes: []Change{{Path: "run.sh", Content: "new"}, {Path: "message", Content: "a file named like a field"}, {Path: "old.txt", Delete: true}},
		Author:  Identity{Name: "bot", Email: "bot@example.test"},
	})
	if err != nil || res.CommitSHA != "c1" || res.Base != "main" || res.CommitURL != "https://bitbucket.org/acme/app/commits/c1" {
		t.Fatalf("commit: %+v %v", res, err)
	}
}

// A listing follows pages by their key only, and a symbolic link is neither read nor overwritten.
func TestBitbucketReads(t *testing.T) {
	const dir = "/repositories/acme/app/src/" + testSHA + "/"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method != http.MethodGet:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		case r.URL.Path == dir && r.URL.Query().Get("page") == "":
			_, _ = io.WriteString(w, `{"values":[{"type":"commit_directory","path":"web"}],"next":"https://elsewhere.test/x?page=k2"}`)
		case r.URL.Path == dir && r.URL.Query().Get("page") == "k2":
			_, _ = io.WriteString(w, `{"values":[{"type":"commit_file","path":"a.txt","size":3}]}`)
		case r.URL.Path == dir+"a.txt" && r.URL.Query().Get("format") == "meta":
			_, _ = io.WriteString(w, `{"type":"commit_file","path":"a.txt","size":3}`)
		case r.URL.Path == dir+"a.txt":
			_, _ = io.WriteString(w, "raw")
		case r.URL.Path == dir+"link":
			_, _ = io.WriteString(w, `{"type":"commit_file","path":"link","attributes":["link"]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	b, repo, ctx := &Bitbucket{HTTP: srv.Client(), API: srv.URL}, Repo{Owner: "acme", Name: "app"}, context.Background()

	entries, err := b.ListDir(ctx, "tok", repo, testSHA, "")
	if err != nil || len(entries) != 2 || entries[0].Type != "dir" || entries[1].Path != "a.txt" {
		t.Fatalf("list: %+v %v", entries, err)
	}
	if f, err := b.GetFile(ctx, "tok", repo, testSHA, "a.txt"); err != nil || f.Content != "raw" {
		t.Fatalf("file: %+v %v", f, err)
	}
	for _, p := range []string{"link", "../../other/src/main/a.txt"} {
		if _, err := b.GetFile(ctx, "tok", repo, testSHA, p); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: %v", p, err)
		}
	}
	req := CommitRequest{Repo: repo, Base: "main", BaseSHA: testSHA, Branch: "levelrail/x", Message: "m", Changes: []Change{{Path: "link", Content: "x"}}}
	if _, err := b.Commit(ctx, "tok", req); !errors.Is(err, ErrNotFound) {
		t.Errorf("overwrote a link: %v", err)
	}
}

func TestAzureCommitAndPullRequest(t *testing.T) {
	const repo = "/org/My%20Shop/_apis/git/repositories/app"
	posts := map[string]map[string]any{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, pass, ok := r.BasicAuth(); !ok || user != "" || pass != "pat" || r.URL.Query().Get("api-version") == "" {
			t.Errorf("request %s, credential %q", r.URL, r.Header.Get("Authorization"))
		}
		q := r.URL.Query()
		switch key := r.Method + " " + r.URL.EscapedPath(); key {
		case "GET " + repo:
			_, _ = io.WriteString(w, `{"defaultBranch":"refs/heads/main"}`)
		case "GET " + repo + "/refs":
			// The server answers with every ref that starts with the filter.
			refs := `{"value":[{"name":"refs/heads/levelrail/x2","objectId":"bad"}]}`
			if q.Get("filter") == "heads/main" {
				refs = `{"value":[{"name":"refs/heads/main-old","objectId":"bad"},{"name":"refs/heads/main","objectId":"` + testSHA + `"}]}`
			}
			_, _ = io.WriteString(w, refs)
		case "GET " + repo + "/items":
			if q.Get("versionDescriptor.version") != testSHA || q.Get("path") != "/a.txt" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = io.WriteString(w, `{"objectId":"b1","gitObjectType":"blob","path":"/a.txt"}`)
		case "POST " + repo + "/pushes", "POST " + repo + "/pullrequests":
			body := map[string]any{}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode %s: %v", key, err)
			}
			posts[strings.TrimPrefix(key, "POST "+repo)] = body
			_, _ = io.WriteString(w, `{"commits":[{"commitId":"c1"}],"pullRequestId":5}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	a := &Azure{HTTP: srv.Client(), Instance: srv.URL + "/org"}
	req := forgeCommit()
	req.Repo = Repo{Owner: "My Shop", Name: "app"}

	res, err := a.Commit(context.Background(), "pat", req)
	if err != nil || res.CommitSHA != "c1" || res.CommitURL != srv.URL+"/org/My%20Shop/_git/app/commit/c1" {
		t.Fatalf("commit: %+v %v", res, err)
	}
	raw, _ := json.Marshal(posts["/pushes"])
	for _, want := range []string{`"oldObjectId":"` + testSHA + `"`, `"name":"refs/heads/levelrail/x"`, `"changeType":"edit"`, `"changeType":"add"`, `"content":"bmV3"`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("push lacks %s: %s", want, raw)
		}
	}
	pr, err := a.OpenPullRequest(context.Background(), "pat", PullRequestRequest{Repo: req.Repo, Head: "levelrail/x", Title: "t", Body: strings.Repeat("é", azurePRBodyMax+1)})
	if err != nil || pr.Number != 5 || pr.Base != "main" || pr.URL != srv.URL+"/org/My%20Shop/_git/app/pullrequest/5" {
		t.Fatalf("pull request: %+v %v", pr, err)
	}
	body := posts["/pullrequests"]
	if body["sourceRefName"] != "refs/heads/levelrail/x" || body["targetRefName"] != "refs/heads/main" || body["description"] != strings.Repeat("é", azurePRBodyMax) {
		t.Fatalf("pull request body: %v", body["sourceRefName"])
	}
}

// A redirect is an answer, never a second request that carries the token.
func TestWriteTokensStayOnTheirHost(t *testing.T) {
	leaked := false
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { leaked = true }))
	t.Cleanup(other.Close)
	srv := httptest.NewServer(http.RedirectHandler(other.URL, http.StatusFound))
	t.Cleanup(srv.Close)
	req := forgeCommit()
	req.Repo.Owner, req.Base, req.BaseSHA = "acme", "main", testSHA
	for name, p := range map[string]Provider{
		"bitbucket": &Bitbucket{HTTP: srv.Client(), API: srv.URL},
		"azure":     &Azure{HTTP: srv.Client(), Instance: srv.URL},
	} {
		if _, err := p.DefaultBranch(context.Background(), "tok", req.Repo); !errors.Is(err, ErrNeedsWriteApp) {
			t.Errorf("%s read: %v", name, err)
		}
		if _, err := p.Commit(context.Background(), "tok", req); err == nil {
			t.Errorf("%s commit followed a redirect", name)
		}
		if _, err := p.OpenPullRequest(context.Background(), "tok", PullRequestRequest{Repo: req.Repo, Head: "h", Base: "main", Title: "t"}); err == nil {
			t.Errorf("%s pull request followed a redirect", name)
		}
	}
	if leaked {
		t.Fatal("a request reached the redirect target")
	}
}

// Azure DevOps answers an expired token with its sign-in page and a success status.
func TestAzureSignInPageNeedsAccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNonAuthoritativeInfo)
		_, _ = io.WriteString(w, "<html>Sign in</html>")
	}))
	t.Cleanup(srv.Close)
	a := &Azure{HTTP: srv.Client(), Instance: srv.URL}
	if _, err := a.DefaultBranch(context.Background(), "tok", Repo{Owner: "a", Name: "b"}); !errors.Is(err, ErrNeedsWriteApp) {
		t.Fatalf("err: %v", err)
	}
}
