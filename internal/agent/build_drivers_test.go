package agent

import (
	"context"
	"errors"
	"io"
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/agent/agentpb"
	"github.com/glincker/levelrail/internal/build"
)

type namedRunner struct{ ran *string }

func (n namedRunner) SolveRemote(_ context.Context, req build.RemoteRequest, _ io.Writer, _ func(build.ProgressEvent)) (*build.Result, error) {
	*n.ran = req.Driver
	return &build.Result{Tag: req.Tag}, nil
}

func TestAgentInfoAdvertisesDrivers(t *testing.T) {
	var ran string
	if got := agentInfoFor(nil).GetBuildDrivers(); len(got) != 0 {
		t.Fatalf("no runner advertised %v", got)
	}
	if got := agentInfoFor(namedRunner{&ran}).GetBuildDrivers(); !slices.Equal(got, []string{"buildkit"}) {
		t.Fatalf("plain runner advertised %v, want buildkit only", got)
	}
	both := NewDriverRunners(map[string]BuildRunner{"buildkit": namedRunner{&ran}, "Buildah": namedRunner{&ran}})
	if got := agentInfoFor(both).GetBuildDrivers(); !slices.Equal(got, []string{"buildah", "buildkit"}) {
		t.Fatalf("composite advertised %v", got)
	}
	if !slices.Contains(agentInfoFor(both).GetCapabilities(), CapBuildDriverV1) {
		t.Fatal("build_driver_v1 not advertised")
	}
}

func TestDriverRunnersRouteAndRefuse(t *testing.T) {
	var ran string
	r := NewDriverRunners(map[string]BuildRunner{"buildah": namedRunner{&ran}})
	if _, err := r.SolveRemote(context.Background(), build.RemoteRequest{Driver: "buildah"}, io.Discard, nil); err != nil || ran != "buildah" {
		t.Fatalf("err %v ran %q", err, ran)
	}
	if _, err := r.SolveRemote(context.Background(), build.RemoteRequest{}, io.Discard, nil); !errors.Is(err, ErrAgentLacksBuildDriver) {
		t.Fatalf("buildkit-less node accepted a default build: %v", err)
	}
}

func TestRelayRefusesDriverTheNodeLacks(t *testing.T) {
	var ran string
	var sent []*agentpb.AgentMessage
	relay := NewBuildRelay(namedRunner{&ran}, func(m *agentpb.AgentMessage) { sent = append(sent, m) })
	relay.Start(context.Background(), "b1", &agentpb.BuildRequest{Kind: agentpb.BuildKind_BUILD_KIND_DOCKERFILE, Tag: "t:1", Driver: "buildah"})
	if len(sent) != 1 || sent[0].GetResponse().GetError() == "" {
		t.Fatalf("want one refusal, got %v", sent)
	}
	if ran != "" {
		t.Fatal("build ran on a node without the driver")
	}
}

func TestBuildWireCarriesDriverAndPlatform(t *testing.T) {
	pb, err := buildRequestToPB(build.RemoteRequest{Kind: build.RemoteKindDockerfile, Tag: "t:1", Driver: "buildah", Platform: "linux/arm64"})
	if err != nil {
		t.Fatal(err)
	}
	back, err := buildRequestFromPB(pb)
	if err != nil || back.Driver != "buildah" || back.Platform != "linux/arm64" {
		t.Fatalf("round trip %+v err %v", back, err)
	}
	old, _ := buildRequestToPB(build.RemoteRequest{Kind: build.RemoteKindDockerfile, Tag: "t:1"})
	if old.GetDriver() != "" || old.GetPlatform() != "" {
		t.Fatal("default request must leave driver and platform empty")
	}
}

func TestTransportRefusesDriverNotAdvertised(t *testing.T) {
	tr := newGRPCTransport(nil)
	_, err := tr.BuildOnNode(context.Background(), build.RemoteRequest{Kind: build.RemoteKindDockerfile, Tag: "t:1", Driver: "buildah"}, io.Discard, nil)
	if !errors.Is(err, ErrAgentLacksBuildDriver) {
		t.Fatalf("err %v", err)
	}
	tr.caps.store([]string{CapBuildDriverV1})
	tr.caps.storeDrivers([]string{"buildah"})
	if !tr.offersBuildDriver("buildah") {
		t.Fatal("advertised driver not recorded")
	}
}
