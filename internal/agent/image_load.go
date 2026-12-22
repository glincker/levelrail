package agent

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/agent/agentpb"
	"github.com/glincker/levelrail/internal/docker"
)

// CapImageLoad means the agent loads an image archive streamed to it and can inspect its own images.
const CapImageLoad = "image_load"

func executeInspectImage(ctx context.Context, rt docker.Runtime, req *agentpb.InspectImageRequest) (*agentpb.InspectImageResponse, error) {
	ids, okID := rt.(docker.ImageInspector)
	layers, okLayers := rt.(docker.ImageLayerInspector)
	if !okID || !okLayers {
		return nil, ErrImageLoadUnsupported
	}
	id, err := ids.InspectImageID(ctx, req.GetRef())
	if err != nil {
		return nil, err
	}
	if id == "" {
		return &agentpb.InspectImageResponse{}, nil
	}
	diffIDs, err := layers.InspectImageLayers(ctx, req.GetRef())
	if err != nil {
		return nil, err
	}
	return &agentpb.InspectImageResponse{Id: id, Layers: diffIDs}, nil
}

// attachImageLoad feeds the arriving input frames to the image store and ends the stream when it returns.
func (r *ExecRelay) attachImageLoad(ctx context.Context, ex *agentExec, op *agentpb.ImageLoadOp, stdinR *io.PipeReader) (io.ReadCloser, error) {
	loader, ok := r.rt.(docker.ImageLoader)
	if !ok {
		return nil, ErrImageLoadUnsupported
	}
	if op.GetRef() == "" {
		return nil, errors.New("agent: image load needs a reference")
	}
	pr, pw := io.Pipe()
	if !ex.attach(pr) {
		_ = pr.Close()
		return nil, nil
	}
	go func() {
		content := docker.CapReader(stdinR, op.GetMaxBytes())
		err := loader.LoadImage(ctx, content)
		if err == nil {
			// The engine may stop at the archive's end marker; the sender checks the content to its last byte.
			_, err = io.Copy(io.Discard, content)
		}
		_ = pw.CloseWithError(err)
	}()
	return pr, nil
}

func (t *GRPCTransport) inspectImage(ctx context.Context, ref string) (*agentpb.InspectImageResponse, error) {
	resp, err := t.mux.Call(ctx, &agentpb.AgentRequest{Op: &agentpb.AgentRequest_InspectImage{InspectImage: &agentpb.InspectImageRequest{Ref: ref}}})
	if err != nil {
		return nil, fmt.Errorf("agent: inspect image on the node: %w", err)
	}
	return resp.GetInspectImage(), nil
}

// loadImage streams one archive to the node with the exec window, credit and cancel.
func (t *GRPCTransport) loadImage(ctx context.Context, ref string, content io.Reader, limits ImageDeliveryLimits) error {
	rc, _, err := t.startExecAck(ctx, "", nil, content, execAttach{
		stdin:     true,
		chunk:     limits.ChunkBytes,
		imageLoad: &agentpb.ImageLoadOp{Ref: ref, MaxBytes: limits.MaxBytes},
	})
	if err != nil {
		return err
	}
	defer func() { _ = rc.Close() }()
	_, err = io.Copy(io.Discard, rc)
	return err
}
