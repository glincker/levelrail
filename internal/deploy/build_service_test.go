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
	foreign := errors.New("image of another app")
	req.CheckBaseImage = func(_ context.Context, image string) error {
		if image == "other-web:prod" {
			return foreign
		}
		return nil
	}
	if _, err := p.BuildService(context.Background(), req, nil); err != nil || !b.lastReq.PullBase {
		t.Fatalf("checked build = %v, pull base %v, want bases from the registry", err, b.lastReq.PullBase)
	}
	calls = b.calls
	if err := os.WriteFile(filepath.Join(src, "Dockerfile"), []byte("FROM scratch\nCOPY --from=other-web:prod / /\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := p.BuildService(context.Background(), req, nil); !errors.Is(err, foreign) || b.calls != calls {
		t.Fatalf("foreign base = %v, builds %d, want a refusal before the build", err, b.calls-calls)
	}
	req.CheckBaseImage = nil
	refused := errors.New("builder not allowed")
	p.buildGate = refusingGate{refused}
	if _, err := p.BuildService(context.Background(), req, nil); !errors.Is(err, refused) {
		t.Fatalf("err = %v, want the build gate refusal", err)
	}
}

// guardedRequest refuses other-web:prod, as a preview does for another app's local image.
func guardedRequest(src string, svc spec.Service) (Request, error) {
	foreign := errors.New("image of another app")
	return Request{ServiceName: "web-pr-7", Service: svc, SourceDir: src, CommitSHA: "abc", ImageRepo: "web-pr-7", Preview: true,
		CheckBaseImage: func(_ context.Context, image string) error {
			if image == "other-web:prod" {
				return foreign
			}
			return nil
		}}, foreign
}

func TestDeployDockerfileChecksUntrustedImages(t *testing.T) {
	for name, tc := range map[string]struct {
		dockerfile string
		refused    bool
	}{
		"registry base": {"FROM golang:1.27\n", false},
		"from":          {"FROM other-web:prod\n", true},
		"copy from":     {"FROM scratch\nCOPY --from=other-web:prod / /\n", true},
		"mount from":    {"FROM alpine\nRUN --mount=from=other-web:prod,target=/x cp -r /x /y\n", true},
		"custom syntax": {"# syntax=evil/frontend:1\nFROM scratch\n", true},
	} {
		t.Run(name, func(t *testing.T) {
			src := t.TempDir()
			writeTree(t, src, map[string]string{"Dockerfile": tc.dockerfile})
			b := &fakeBuilder{result: &build.Result{Tag: "web-pr-7:abc"}}
			req, foreign := guardedRequest(src, dockerfileService())
			_, err := New(b, &fakeServiceStore{}).Deploy(context.Background(), req, nil)
			if !tc.refused {
				if err != nil || !b.lastReq.PullBase {
					t.Fatalf("err = %v, pull base %v, want a build with bases from the registry", err, b.lastReq.PullBase)
				}
				return
			}
			if b.calls != 0 || (!errors.Is(err, foreign) && !errors.Is(err, build.ErrUntrustedDockerfile)) {
				t.Fatalf("err = %v, builds %d, want a refusal before the build", err, b.calls)
			}
		})
	}
}

func TestDeployStaticChecksUntrustedImages(t *testing.T) {
	src := t.TempDir()
	req, foreign := guardedRequest(src, builtService())
	b := &fakeBuilder{}
	p := newBuiltPipeline(b, &fakeStaticSiteStore{}, &fakeExtractor{files: map[string]string{"index.html": "x"}}, t.TempDir())
	if _, err := p.Deploy(context.Background(), req, nil); err != nil || !b.lastReq.PullBase {
		t.Fatalf("err = %v, pull base %v", err, b.lastReq.PullBase)
	}
	calls := b.calls
	req.Service.Build.Command = "--mount=from=other-web:prod,target=/x cp -r /x dist"
	if _, err := p.Deploy(context.Background(), req, nil); !errors.Is(err, foreign) || b.calls != calls {
		t.Fatalf("err = %v, builds %d, want a refusal before the build", err, b.calls-calls)
	}
}

func TestDeployRailpackChecksUntrustedImages(t *testing.T) {
	src := t.TempDir()
	writeTree(t, src, map[string]string{
		"package.json":  `{"name":"x","scripts":{"start":"node index.js"}}`,
		"index.js":      "",
		"railpack.json": `{"deploy":{"base":{"image":"other-web:prod"}}}`,
	})
	b := &fakeBuilder{railpackResult: &build.Result{Tag: "web-pr-7:abc"}}
	req, foreign := guardedRequest(src, railpackService())
	if _, err := New(b, &fakeServiceStore{}).Deploy(context.Background(), req, nil); !errors.Is(err, foreign) || b.railpackCalls != 0 {
		t.Fatalf("err = %v, builds %d, want a refusal before the build", err, b.railpackCalls)
	}
}

func TestDeploySpecChecksUntrustedImages(t *testing.T) {
	src := t.TempDir()
	writeTree(t, src, map[string]string{
		"Dockerfile":  "FROM other-web:prod\n",
		"compose.yml": "services:\n  api:\n    image: other-web:prod\n",
	})
	req, foreign := guardedRequest(src, spec.Service{})
	multi := MultiRequest{AppName: "web-pr-7", SourceDir: src, CommitSHA: "abc", ImageRepoBase: "web-pr-7", Preview: true, CheckBaseImage: req.CheckBaseImage}
	b := &fakeBuilder{}
	p := New(b, &fakeServiceStore{}, WithAppStore(newFakeAppStore()))

	multi.Services = map[string]spec.Service{"web": dockerfileService()}
	out, err := p.DeploySpec(context.Background(), multi, nil)
	if err != nil || len(out) != 1 || !errors.Is(out[0].Err, foreign) || b.calls != 0 {
		t.Fatalf("dockerfile service = %+v, %v, builds %d", out, err, b.calls)
	}
	multi.Services = map[string]spec.Service{"stack": {Build: spec.Build{Type: spec.BuildCompose, Path: "compose.yml"}}}
	if _, err := p.DeploySpec(context.Background(), multi, nil); !errors.Is(err, foreign) {
		t.Fatalf("compose image = %v, want a refusal", err)
	}
}
