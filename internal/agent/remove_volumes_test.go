package agent

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/agent/agentpb"
)

type volumeExecRuntime struct {
	*execRuntime
	withVolumesID string
}

func (v *volumeExecRuntime) RemoveWithVolumes(_ context.Context, id string, _ bool) error {
	v.withVolumesID = id
	return nil
}

func TestExecute_RemoveVolumesFlag(t *testing.T) {
	for _, tc := range []struct {
		name        string
		volumes     bool
		wantVolumes bool
	}{
		{"flag set uses volume removal", true, true},
		{"flag unset keeps plain remove", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt := &volumeExecRuntime{execRuntime: newExecRuntime()}
			Execute(context.Background(), rt, &agentpb.AgentRequest{
				Op: &agentpb.AgentRequest_Remove{Remove: &agentpb.RemoveRequest{Id: "c1", Force: true, RemoveVolumes: tc.volumes}},
			}, nil)
			if got := rt.withVolumesID == "c1"; got != tc.wantVolumes {
				t.Errorf("RemoveWithVolumes called = %v, want %v", got, tc.wantVolumes)
			}
			if tc.wantVolumes != (rt.removeID == "") {
				t.Errorf("plain Remove id = %q, mismatch with volumes=%v", rt.removeID, tc.volumes)
			}
		})
	}
}

func TestExecute_RemoveVolumesFlagOnRuntimeWithoutSupport(t *testing.T) {
	rt := newExecRuntime()
	Execute(context.Background(), rt, &agentpb.AgentRequest{
		Op: &agentpb.AgentRequest_Remove{Remove: &agentpb.RemoveRequest{Id: "c1", Force: true, RemoveVolumes: true}},
	}, nil)
	if rt.removeID != "c1" {
		t.Errorf("removeID = %q, want plain Remove fallback", rt.removeID)
	}
}
