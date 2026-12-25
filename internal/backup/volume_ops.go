package backup

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/docker"
)

// ErrVolumeUsageUnavailable means the runtime cannot report a volume size.
var ErrVolumeUsageUnavailable = errors.New("backup: volume usage is not available on this runtime")

// VolumeOps is the one seam for volume archive, restore and usage, keyed by node id so a later
// implementation can route to the owning node. An empty node id means this server.
type VolumeOps interface {
	Archive(ctx context.Context, nodeID, volume string) (io.ReadCloser, error)
	Restore(ctx context.Context, nodeID, volume string, archive io.Reader) error
	Usage(ctx context.Context, nodeID, volume string) (int64, error)
}

// LocalVolumeOps runs every operation against one runtime and ignores the node id: the caller
// has already picked the runtime of the node that owns the volume.
type LocalVolumeOps struct {
	Archiver VolumeArchiver
	Restorer VolumeRestorer
	Runtime  docker.Runtime
}

// NewLocalVolumeOps wires the container archiver and restorer onto rt.
func NewLocalVolumeOps(rt docker.Runtime) *LocalVolumeOps {
	// ref: 8f0db76a1b17
	return &LocalVolumeOps{
		Archiver: &ContainerVolumeArchiver{Runtime: rt},
		Restorer: &ContainerVolumeRestorer{Runtime: rt},
		Runtime:  rt,
	}
}

// Archive implements VolumeOps.
func (l *LocalVolumeOps) Archive(ctx context.Context, _, volume string) (io.ReadCloser, error) {
	if l.Archiver == nil {
		return nil, errors.New("backup: no volume archiver configured")
	}
	return l.Archiver.Archive(ctx, volume)
}

// ArchiveExcluding is Archive without the files the tar patterns name.
func (l *LocalVolumeOps) ArchiveExcluding(ctx context.Context, _, volume string, excludes []string) (io.ReadCloser, error) {
	ea, ok := l.Archiver.(ExcludingArchiver)
	if !ok {
		return nil, errCannotExclude
	}
	return ea.ArchiveExcluding(ctx, volume, excludes)
}

// Restore implements VolumeOps.
func (l *LocalVolumeOps) Restore(ctx context.Context, _, volume string, archive io.Reader) error {
	if l.Restorer == nil {
		return errors.New("backup: no volume restorer configured")
	}
	return l.Restorer.Restore(ctx, volume, archive)
}

// Usage implements VolumeOps. It returns -1 when the driver reports no size.
func (l *LocalVolumeOps) Usage(ctx context.Context, _, volume string) (int64, error) {
	lister, ok := l.Runtime.(nodeVolumeLister)
	if !ok {
		return 0, ErrVolumeUsageUnavailable
	}
	vols, err := lister.ListNodeVolumes(ctx)
	if err != nil {
		return 0, fmt.Errorf("backup: list volumes: %w", err)
	}
	for _, v := range vols {
		if v.Name == volume {
			return v.SizeBytes, nil
		}
	}
	return 0, fmt.Errorf("backup: volume %q does not exist", volume)
}

// opsArchiver adapts VolumeOps back to the VolumeArchiver the runners hold.
type opsArchiver struct {
	ops    VolumeOps
	nodeID string
}

func (a opsArchiver) Archive(ctx context.Context, volume string) (io.ReadCloser, error) {
	return a.ops.Archive(ctx, a.nodeID, volume)
}

// ArchiveExcluding implements ExcludingArchiver when the ops behind it can.
func (a opsArchiver) ArchiveExcluding(ctx context.Context, volume string, excludes []string) (io.ReadCloser, error) {
	ea, ok := a.ops.(interface {
		ArchiveExcluding(ctx context.Context, nodeID, volume string, excludes []string) (io.ReadCloser, error)
	})
	if !ok {
		return nil, errCannotExclude
	}
	return ea.ArchiveExcluding(ctx, a.nodeID, volume, excludes)
}
