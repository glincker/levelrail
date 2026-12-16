package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/glincker/levelrail/internal/agent/agentpb"
	"github.com/glincker/levelrail/internal/sshguard"
)

// CapSSHGuard means the agent manages SSH source blocks on its own host.
const CapSSHGuard = "ssh_guard"

func executeSSHGuard(ctx context.Context, req *agentpb.SSHGuardRequest) (*agentpb.SSHGuardResponse, error) {
	// ref: ee2c80c13140
	var in sshguard.Request
	if err := json.Unmarshal(req.GetBody(), &in); err != nil {
		return nil, fmt.Errorf("agent: ssh guard request: %w", err)
	}
	out, err := sshguard.Handle(ctx, sshguard.SystemDeps(), in)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(out)
	if err != nil {
		return nil, fmt.Errorf("agent: ssh guard response: %w", err)
	}
	return &agentpb.SSHGuardResponse{Body: body}, nil
}

// SSHGuard runs one SSH guard operation on the node.
func (t *GRPCTransport) SSHGuard(ctx context.Context, in sshguard.Request) (sshguard.Response, error) {
	var out sshguard.Response
	if !t.caps.has(CapSSHGuard) {
		return out, ErrAgentLacksCapability
	}
	body, err := json.Marshal(in)
	if err != nil {
		return out, fmt.Errorf("agent: ssh guard: %w", err)
	}
	resp, err := t.mux.Call(ctx, &agentpb.AgentRequest{Op: &agentpb.AgentRequest_SshGuard{SshGuard: &agentpb.SSHGuardRequest{Body: body}}})
	if err != nil {
		return out, fmt.Errorf("agent: ssh guard: %w", err)
	}
	r := resp.GetSshGuard()
	if r == nil {
		return out, errors.New("agent: ssh guard: empty response")
	}
	if err := json.Unmarshal(r.GetBody(), &out); err != nil {
		return out, fmt.Errorf("agent: ssh guard: %w", err)
	}
	return out, nil
}
