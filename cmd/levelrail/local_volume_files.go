package main

import (
	"context"
	"io"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/volumefiles"
)

// localVolumeFiles gives the control plane's own docker client the volume file surface
// that agent.Local provides, so a single host install without a mesh node id can browse volumes.
type localVolumeFiles struct {
	*docker.Client
	files agent.Local
}

func newLocalVolumeFiles(c *docker.Client) *localVolumeFiles {
	// ref: 3596a216e73d
	return &localVolumeFiles{Client: c, files: agent.NewLocal(c)}
}

func (l *localVolumeFiles) VolumeList(ctx context.Context, volume, dir string, limit int) ([]volumefiles.Entry, bool, error) {
	return l.files.VolumeList(ctx, volume, dir, limit)
}

func (l *localVolumeFiles) VolumeRead(ctx context.Context, volume, path string) (io.ReadCloser, error) {
	return l.files.VolumeRead(ctx, volume, path)
}

func (l *localVolumeFiles) VolumeWrite(ctx context.Context, volume, path string, content io.Reader, maxBytes int64) error {
	return l.files.VolumeWrite(ctx, volume, path, content, maxBytes)
}

func (l *localVolumeFiles) VolumeWritePrivate(ctx context.Context, volume, path string, content io.Reader, maxBytes int64) error {
	return l.files.VolumeWritePrivate(ctx, volume, path, content, maxBytes)
}

func (l *localVolumeFiles) VolumeRemove(ctx context.Context, volume, path string) error {
	return l.files.VolumeRemove(ctx, volume, path)
}

// execNodeTransport resolves a node for exec and volume file calls: the local node gets the volume file surface.
func execNodeTransport(client *docker.Client, registry *agent.Registry, nodeID string) (docker.Runtime, error) {
	if nodeID == "" && client != nil {
		return newLocalVolumeFiles(client), nil
	}
	return resolveNodeTransport(client, registry, nodeID)
}
