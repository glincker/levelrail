package agent

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/agent/agentpb"
	"github.com/glincker/levelrail/internal/docker"
)

// CapImagePull means the agent pulls an image into its own store when asked. An older
// agent never receives the request and the control plane skips the pre-pull.
const CapImagePull = "image_pull"

// ErrImagePullUnsupported is returned when the node runtime cannot pull on request.
var ErrImagePullUnsupported = fmt.Errorf("agent: this node's container runtime: %w", docker.ErrCannotPrePull)

func executeImagePull(ctx context.Context, rt docker.Runtime, req *agentpb.PullImageRequest) error {
	p, ok := rt.(docker.ImagePuller)
	if !ok {
		return ErrImagePullUnsupported
	}
	var auth *docker.RegistryAuth
	if req.GetRegistryBearer() != "" {
		auth = &docker.RegistryAuth{Bearer: req.GetRegistryBearer()}
	}
	return p.PullImage(ctx, req.GetRef(), auth)
}

// PullImage makes ref present on the node: an image built on the control plane is sent, any other
// is pulled by the node. No pull is sent to an agent without the capability.
func (t *GRPCTransport) PullImage(ctx context.Context, ref string, auth *docker.RegistryAuth) error {
	if _, sent, err := t.deliverImage(ctx, ref); sent || err != nil {
		return err
	}
	if !t.caps.has(CapImagePull) {
		return fmt.Errorf("%w: %w", ErrAgentLacksCapability, docker.ErrCannotPrePull)
	}
	req := &agentpb.PullImageRequest{Ref: ref}
	if auth != nil {
		req.RegistryBearer = auth.Bearer
	}
	if _, err := t.mux.Call(ctx, &agentpb.AgentRequest{Op: &agentpb.AgentRequest_PullImage{PullImage: req}}); err != nil {
		return fmt.Errorf("agent: pull image: %w", err)
	}
	return nil
}
