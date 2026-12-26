package build

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	bkclient "github.com/moby/buildkit/client"
	"github.com/moby/buildkit/solver/pb"
	rpplan "github.com/railwayapp/railpack/core/plan"
	"google.golang.org/protobuf/proto"
)

func TestGenerateRailpackPlan(t *testing.T) {
	tests := []struct {
		name         string
		req          RailpackRequest
		wantErr      error // checked with errors.Is when set
		wantProvider string
		wantUnsup    string // checked against UnsupportedProviderError.Provider when non-empty test expects that type
		wantErrAny   bool
	}{
		{
			name:         "node fixture detected as node",
			req:          RailpackRequest{SourceDir: "testdata/railpack-node", Tag: "levelrail-railpack:node"},
			wantProvider: "node",
		},
		{
			name:         "go fixture detected as golang",
			req:          RailpackRequest{SourceDir: "testdata/railpack-go", Tag: "levelrail-railpack:go"},
			wantProvider: "golang",
		},
		{
			name:         "spring boot fixture detected as java",
			req:          RailpackRequest{SourceDir: "testdata/railpack-java-spring-boot", Tag: "levelrail-railpack:java"},
			wantProvider: "java",
		},
		{
			name:         "django fixture detected as python",
			req:          RailpackRequest{SourceDir: "testdata/railpack-python", Tag: "levelrail-railpack:python"},
			wantProvider: "python",
		},
		{
			name:         "rails fixture detected as ruby",
			req:          RailpackRequest{SourceDir: "testdata/railpack-rails", Tag: "levelrail-railpack:rails"},
			wantProvider: "ruby",
		},
		{
			name:         "sinatra fixture detected as ruby",
			req:          RailpackRequest{SourceDir: "testdata/railpack-sinatra", Tag: "levelrail-railpack:sinatra"},
			wantProvider: "ruby",
		},
		{
			name:         "laravel fixture detected as php",
			req:          RailpackRequest{SourceDir: "testdata/railpack-laravel", Tag: "levelrail-railpack:laravel"},
			wantProvider: "php",
		},
		{
			name:         "plain php fixture detected as php",
			req:          RailpackRequest{SourceDir: "testdata/railpack-php", Tag: "levelrail-railpack:php"},
			wantProvider: "php",
		},
		{
			name:      "unsupported: deno detected but out of scope",
			req:       RailpackRequest{SourceDir: "testdata/railpack-unsupported", Tag: "levelrail-railpack:unsupported"},
			wantUnsup: "deno",
		},
		{
			name:    "missing source dir fails before touching the filesystem",
			req:     RailpackRequest{Tag: "levelrail-railpack:x"},
			wantErr: ErrRailpackSourceDirRequired,
		},
		{
			name:    "missing tag fails before touching the filesystem",
			req:     RailpackRequest{SourceDir: "testdata/railpack-node"},
			wantErr: ErrRailpackTagRequired,
		},
		{
			name:       "nonexistent source dir",
			req:        RailpackRequest{SourceDir: "testdata/does-not-exist", Tag: "levelrail-railpack:x"},
			wantErrAny: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := generateRailpackPlan(tt.req)

			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("generateRailpackPlan() err = %v, want %v", err, tt.wantErr)
				}
				return
			}

			if tt.wantUnsup != "" {
				var unsupported *UnsupportedProviderError
				if !errors.As(err, &unsupported) {
					t.Fatalf("generateRailpackPlan() err = %v, want *UnsupportedProviderError", err)
				}
				if unsupported.Provider != tt.wantUnsup {
					t.Errorf("UnsupportedProviderError.Provider = %q, want %q", unsupported.Provider, tt.wantUnsup)
				}
				if msg := unsupported.Error(); !strings.Contains(msg, "ruby, and php") || !strings.Contains(msg, "Dockerfile") {
					t.Errorf("UnsupportedProviderError.Error() = %q, want the supported list and a Dockerfile hint", msg)
				}
				return
			}

			if tt.wantErrAny {
				if err == nil {
					t.Fatal("generateRailpackPlan() err = nil, want a non-nil error")
				}
				return
			}

			if err != nil {
				t.Fatalf("generateRailpackPlan() unexpected error: %v", err)
			}
			if result == nil || result.Plan == nil {
				t.Fatal("generateRailpackPlan() result or result.Plan is nil, want a real plan")
			}
			if len(result.DetectedProviders) != 1 || result.DetectedProviders[0] != tt.wantProvider {
				t.Errorf("DetectedProviders = %v, want [%q]", result.DetectedProviders, tt.wantProvider)
			}
		})
	}
}

func TestNewRailpackSolveOpt(t *testing.T) {
	tests := []struct {
		name string
		dir  string
		tag  string
	}{
		{name: "node plan", dir: "testdata/railpack-node", tag: "levelrail-railpack:node"},
		{name: "go plan", dir: "testdata/railpack-go", tag: "levelrail-railpack:go"},
		{name: "java plan", dir: "testdata/railpack-java-spring-boot", tag: "levelrail-railpack:java"},
		{name: "python plan", dir: "testdata/railpack-python", tag: "levelrail-railpack:python"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := generateRailpackPlan(RailpackRequest{SourceDir: tt.dir, Tag: tt.tag})
			if err != nil {
				t.Fatalf("generateRailpackPlan() unexpected error: %v", err)
			}

			out := discardWriteCloser{io.Discard}
			def, opt, err := newRailpackSolveOpt(context.Background(), result.Plan, RailpackRequest{SourceDir: tt.dir, Tag: tt.tag}, out)
			if err != nil {
				t.Fatalf("newRailpackSolveOpt() unexpected error: %v", err)
			}
			if def == nil {
				t.Fatal("newRailpackSolveOpt() Definition is nil")
			}

			if len(opt.Exports) != 1 || opt.Exports[0].Type != bkclient.ExporterDocker {
				t.Fatalf("Exports = %+v, want exactly one entry of type %q", opt.Exports, bkclient.ExporterDocker)
			}
			if opt.Exports[0].Attrs["name"] != tt.tag {
				t.Errorf("Exports[0].Attrs[name] = %q, want %q", opt.Exports[0].Attrs["name"], tt.tag)
			}
			rawConfig := opt.Exports[0].Attrs["containerimage.config"]
			if rawConfig == "" {
				t.Fatal("Exports[0].Attrs[containerimage.config] is empty, want the marshaled image config Railpack computed")
			}
			var parsed map[string]any
			if err := json.Unmarshal([]byte(rawConfig), &parsed); err != nil {
				t.Errorf("containerimage.config is not valid JSON: %v", err)
			}
			if _, ok := opt.LocalMounts["context"]; !ok {
				t.Error("LocalMounts missing \"context\" mount")
			}
			// Unlike newSolveOpt's dockerfile.v0 path, a Railpack solve
			// never sets a Frontend: BuildKit is driven entirely by def.
			if opt.Frontend != "" {
				t.Errorf("Frontend = %q, want empty: a Railpack solve is Definition-based, not frontend-based", opt.Frontend)
			}
		})
	}
}

// TestNewRailpackSolveOpt_NoMergeOp guards against the deploy-image hang
// this codebase's BuildKit connection has for llb.Merge (see
// deployStateWithoutMerge's doc comment in railpack.go): it never
// completes, only unblocking on context cancellation with "failed to
// create lease: context canceled". Confirmed independently of Railpack
// with a bare two-state llb.Merge against the same connection.
// newRailpackSolveOpt must never hand BuildKit a Definition containing a
// MergeOp, for any supported provider's deploy layer assembly.
func TestNewRailpackSolveOpt_NoMergeOp(t *testing.T) {
	tests := []struct {
		name string
		dir  string
		tag  string
	}{
		{name: "node plan", dir: "testdata/railpack-node", tag: "levelrail-railpack:node"},
		{name: "go plan", dir: "testdata/railpack-go", tag: "levelrail-railpack:go"},
		{name: "java plan", dir: "testdata/railpack-java-spring-boot", tag: "levelrail-railpack:java"},
		{name: "python plan", dir: "testdata/railpack-python", tag: "levelrail-railpack:python"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := generateRailpackPlan(RailpackRequest{SourceDir: tt.dir, Tag: tt.tag})
			if err != nil {
				t.Fatalf("generateRailpackPlan() unexpected error: %v", err)
			}

			out := discardWriteCloser{io.Discard}
			def, _, err := newRailpackSolveOpt(context.Background(), result.Plan, RailpackRequest{SourceDir: tt.dir, Tag: tt.tag}, out)
			if err != nil {
				t.Fatalf("newRailpackSolveOpt() unexpected error: %v", err)
			}

			for _, opBytes := range def.Def {
				var op pb.Op
				if err := proto.Unmarshal(opBytes, &op); err != nil {
					t.Fatalf("unmarshal LLB op: %v", err)
				}
				if _, ok := op.Op.(*pb.Op_Merge); ok {
					t.Fatalf("newRailpackSolveOpt(%q) produced a MergeOp in the deploy image assembly; this hangs against this codebase's BuildKit connection (see deployStateWithoutMerge)", tt.dir)
				}
			}
		})
	}
}

func TestGenerateRailpackPlan_RubyPHPStartCommands(t *testing.T) {
	tests := []struct {
		fixture   string
		wantStart string
	}{
		{"testdata/railpack-rails", "bundle exec bin/rails server -b 0.0.0.0 -p ${PORT:-3000}"},
		{"testdata/railpack-sinatra", "bundle exec rackup config.ru -o 0.0.0.0 -p ${PORT:-3000}"},
		{"testdata/railpack-laravel", "/start-container.sh"},
		{"testdata/railpack-php", "/start-container.sh"},
	}
	for _, tt := range tests {
		t.Run(tt.fixture, func(t *testing.T) {
			res, err := generateRailpackPlan(RailpackRequest{SourceDir: tt.fixture, Tag: "levelrail-railpack:x"})
			if err != nil {
				t.Fatal(err)
			}
			if got := res.Plan.Deploy.StartCmd; got != tt.wantStart {
				t.Errorf("start command = %q, want %q", got, tt.wantStart)
			}
		})
	}
}

func TestDropBuildHeapEnv(t *testing.T) {
	got := dropBuildHeapEnv([]string{"A=1", "NODE_OPTIONS=--max-old-space-size=2655"}, 2655)
	if len(got) != 1 || got[0] != "A=1" {
		t.Fatalf("got %v", got)
	}
	keep := dropBuildHeapEnv([]string{"NODE_OPTIONS=--max-old-space-size=100"}, 2655)
	if len(keep) != 1 {
		t.Fatalf("other value must stay: %v", keep)
	}
}

func TestRailpackPullBase(t *testing.T) {
	plan := &rpplan.BuildPlan{
		Steps: []rpplan.Step{{
			Name:     "build",
			Inputs:   []rpplan.Layer{rpplan.NewImageLayer("step:1")},
			Commands: []rpplan.Command{rpplan.CopyCommand{Image: "copy:1", Src: "/a", Dest: "/a"}},
		}},
		Deploy: rpplan.Deploy{Base: rpplan.NewImageLayer("base:1"), Inputs: []rpplan.Layer{rpplan.NewImageLayer("input:1", rpplan.Filter{Include: []string{"/b"}})}},
	}
	if got := planImages(plan); !slices.Equal(got, []string{"base:1", "input:1", "step:1", "copy:1"}) {
		t.Fatalf("planImages = %v", got)
	}
	def, _, err := newRailpackSolveOpt(t.Context(), plan, RailpackRequest{SourceDir: t.TempDir(), Tag: "x:1", PullBase: true}, discardWriteCloser{io.Discard})
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	if _, err := rewriteOps(def, func(op *pb.Op) {
		if src := op.GetSource(); src != nil && strings.HasPrefix(src.Identifier, "docker-image://") {
			seen++
			if src.Attrs[pb.AttrImageResolveMode] != pb.AttrImageResolveModeForcePull {
				t.Errorf("%s resolves with %q, want a registry pull", src.Identifier, src.Attrs[pb.AttrImageResolveMode])
			}
		}
	}); err != nil || seen == 0 {
		t.Fatalf("image sources = %d, %v", seen, err)
	}
	remote, err := NewRemoteRailpackRequest(RailpackRequest{SourceDir: "src", Tag: "x:1", PullBase: true}, CacheConfig{})
	if err != nil || !remote.NoCache {
		t.Fatalf("remote = %+v, %v, want the pull carried to the node", remote, err)
	}
}
