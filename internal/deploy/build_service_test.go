package deploy

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/spec"
)

type refusingGate struct{ err error }

func (g refusingGate) CheckBuild(context.Context, string, string, string, string, string, string) error {
	return g.err
}

func TestBuildServiceKeepsGatesAndHidesArgs(t *testing.T) {
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "Dockerfile"), []byte("FROM scratch\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(src, "out")); err != nil {
		t.Fatal(err)
	}
	b := &fakeBuilder{result: &build.Result{Tag: "stack-web:abc"}}
	p := New(b, nil)
	req := Request{ServiceName: "stack-web", SourceDir: src, CommitSHA: "abc", ImageRepo: "stack-web",
		Service: spec.Service{Build: spec.Build{Type: spec.BuildDockerfile, Args: map[string]string{"VERSION": "hidden-value"}}}}
	var log strings.Builder
	res, err := p.BuildService(context.Background(), req, func(ev build.ProgressEvent) { log.WriteString(ev.Log) })
	if err != nil || res.Image != "stack-web:abc" || b.lastReq.RootDir != src || b.lastReq.BuildArgs["VERSION"] != "hidden-value" {
		t.Fatalf("res = %+v, req = %+v, %v", res, b.lastReq, err)
	}
	if !strings.Contains(log.String(), "VERSION") || strings.Contains(log.String(), "hidden-value") {
		t.Errorf("log = %q", log.String())
	}

	calls := b.calls
	req.Service.Build.BaseDirectory = "out"
	if _, err := p.BuildService(context.Background(), req, nil); err == nil || b.calls != calls {
		t.Fatalf("a context behind an escaping symlink was built: %v", err)
	}

	req.Service.Build.BaseDirectory = ""
	refused := errors.New("builder not allowed")
	p.buildGate = refusingGate{refused}
	if _, err := p.BuildService(context.Background(), req, nil); !errors.Is(err, refused) {
		t.Fatalf("err = %v, want the build gate refusal", err)
	}
}
