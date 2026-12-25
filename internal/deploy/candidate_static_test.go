package deploy

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

type candidateSiteStore struct{ saved []store.StaticSite }

func (s *candidateSiteStore) SaveStaticSite(_ context.Context, site store.StaticSite) error {
	s.saved = append(s.saved, site)
	return nil
}

func TestStaticCandidateLeavesTheSiteAloneUntilPublished(t *testing.T) {
	ctx := context.Background()
	root, src := t.TempDir(), t.TempDir()
	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	read := func(path string) string {
		t.Helper()
		b, err := os.ReadFile(path) //nolint:gosec // test path
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	write(filepath.Join(src, "index.html"), "new")
	write(filepath.Join(src, "_redirects"), "/old /new 301\n")
	live := filepath.Join(root, "site", "abc")
	write(filepath.Join(live, "index.html"), "live")

	sites := &candidateSiteStore{}
	p := New(nil, nil, WithStaticSiteStore(sites), WithStaticRootDir(root))
	req := Request{ServiceName: "site", Service: spec.Service{Build: spec.Build{Type: spec.BuildStatic}}, SourceDir: src, CommitSHA: "abc", CandidateTree: "site--try-1"}
	dir, stats, err := BuildStaticCandidate(ctx, p, req, root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if dir != filepath.Join(root, "site--try-1", "abc") || len(sites.saved) != 0 || read(filepath.Join(live, "index.html")) != "live" {
		t.Fatalf("trial at %s touched the site: %+v", dir, sites.saved)
	}

	if _, err := PublishCandidateTree(root, dir, "site", "abc", "sha256:other"); !errors.Is(err, ErrCandidateTreeChanged) {
		t.Fatalf("publish of changed files = %v", err)
	}
	if read(filepath.Join(live, "index.html")) != "live" {
		t.Fatal("a refused publish replaced files")
	}
	if _, err := PublishCandidateTree(root, filepath.Join(root, "..", "elsewhere"), "site", "abc", stats.Digest); err == nil {
		t.Fatal("files outside the static root were accepted")
	}
	dest, err := PublishCandidateTree(root, dir, "site", "abc", stats.Digest)
	if err != nil || dest != live || read(filepath.Join(live, "index.html")) != "new" {
		t.Fatalf("publish = %s, %v", dest, err)
	}
	if rules, err := spec.LoadStaticSidecar(dest); err != nil || rules == nil || len(rules.Rules) != 1 {
		t.Fatalf("the routing rules did not follow the files: %+v, %v", rules, err)
	}

	req.CandidateTree = ""
	if _, _, err := BuildStaticCandidate(ctx, p, req, root, nil); err == nil {
		t.Fatal("a trial without a directory of its own would replace a release")
	}
}
