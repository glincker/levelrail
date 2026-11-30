package agent

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/agent/agentpb"
	"github.com/glincker/levelrail/internal/docker"
)

// ownedExecRuntime refuses a volume already held by another app, like docker.Client does.
type ownedExecRuntime struct {
	*execRuntime
	holder string
	got    docker.VolumeOwner
}

func (f *ownedExecRuntime) EnsureOwnedVolume(_ context.Context, name string, owner docker.VolumeOwner) error {
	f.volumeName, f.got = name, owner
	if owner.App != "" && owner.App != f.holder {
		return fmt.Errorf("docker: volume %q: %w", name, docker.ErrVolumeOwnerMismatch)
	}
	return nil
}

func TestEnsureVolumeOverGRPCKeepsOwner(t *testing.T) {
	ensure := func(rt *ownedExecRuntime, req *agentpb.EnsureVolumeRequest) *agentpb.AgentResponse {
		return Execute(context.Background(), rt, &agentpb.AgentRequest{
			RequestId: "r1", Op: &agentpb.AgentRequest_EnsureVolume{EnsureVolume: req},
		}, nil)
	}
	rt := &ownedExecRuntime{execRuntime: newExecRuntime(), holder: "billing"}
	resp := ensure(rt, &agentpb.EnsureVolumeRequest{Name: "app-web-data", OwnerApp: "shop", OwnerService: "web", OwnerVolume: "data"})
	if !strings.Contains(resp.GetError(), docker.ErrVolumeOwnerMismatch.Error()) {
		t.Fatalf("foreign owner: resp = %+v, want an owner mismatch", resp)
	}
	if rt.got != (docker.VolumeOwner{App: "shop", Service: "web", Name: "data"}) {
		t.Fatalf("owner = %+v, want shop/web/data", rt.got)
	}
	resp = ensure(rt, &agentpb.EnsureVolumeRequest{Name: "app-web-data"})
	if resp.GetEmpty() == nil || rt.got.App != "" {
		t.Fatalf("no owner: resp = %+v owner = %+v, want the unchecked ensure", resp, rt.got)
	}
}
