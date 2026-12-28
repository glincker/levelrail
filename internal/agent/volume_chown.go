package agent

import (
	"context"
	"errors"

	"github.com/glincker/levelrail/internal/docker"
)

var errVolumeChownUnsupported = errors.New("agent: this node's runtime cannot change volume owners")

func (l Local) volumeChowner() (docker.VolumeChowner, error) {
	// ref: 98ca4fe16403
	c, ok := l.Runtime.(docker.VolumeChowner)
	if !ok {
		return nil, errVolumeChownUnsupported
	}
	return c, nil
}

// VolumeOwnership forwards to the wrapped runtime, which embedding would hide.
func (l Local) VolumeOwnership(ctx context.Context, volume string) (docker.VolumeOwnership, error) {
	c, err := l.volumeChowner()
	if err != nil {
		return docker.VolumeOwnership{}, err
	}
	return c.VolumeOwnership(ctx, volume)
}

// ImageRunUser forwards to the wrapped runtime.
func (l Local) ImageRunUser(ctx context.Context, image string) (int, int, error) {
	c, err := l.volumeChowner()
	if err != nil {
		return 0, 0, err
	}
	return c.ImageRunUser(ctx, image)
}

// ChownVolumeTree forwards to the wrapped runtime.
func (l Local) ChownVolumeTree(ctx context.Context, volume string, uid, gid int) error {
	c, err := l.volumeChowner()
	if err != nil {
		return err
	}
	return c.ChownVolumeTree(ctx, volume, uid, gid)
}
