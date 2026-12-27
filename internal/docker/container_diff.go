package docker

import (
	"context"
	"fmt"
	"io/fs"
	"time"

	"github.com/moby/moby/api/types/container"
	dockerclient "github.com/moby/moby/client"
)

// FileChangeKind says how a path differs from the container's image.
type FileChangeKind string

// The kinds of change the Engine's container diff reports.
const (
	FileAdded    FileChangeKind = "added"
	FileModified FileChangeKind = "modified"
	FileDeleted  FileChangeKind = "deleted"
)

// FileChange is one path in a container's writable layer. Contents are never read.
type FileChange struct {
	Path string
	Kind FileChangeKind
}

// DiffStat is one path's metadata. LinkTarget is set for symlinks.
type DiffStat struct {
	Mode       fs.FileMode
	LinkTarget string
	Size       int64
	ModTime    time.Time
}

// FilesystemLayout lists the mounted destinations and the working directory.
type FilesystemLayout struct {
	MountTargets []string
	WorkingDir   string
}

// ContainerDiffer is optional, discovered by type assertion like AnonVolumeRemover.
// Only the local client implements it, the agent protocol does not carry it.
type ContainerDiffer interface {
	ContainerFileChanges(ctx context.Context, id string) ([]FileChange, error)
	StatContainerPath(ctx context.Context, id, path string) (DiffStat, error)
	ContainerLayout(ctx context.Context, id string) (FilesystemLayout, error)
}

var _ ContainerDiffer = (*Client)(nil)

// ContainerFileChanges implements ContainerDiffer.
func (c *Client) ContainerFileChanges(ctx context.Context, id string) ([]FileChange, error) {
	// ref: 567a1d6dd608
	raw, err := c.cli.ContainerDiff(ctx, id, dockerclient.ContainerDiffOptions{})
	if err != nil {
		return nil, fmt.Errorf("docker: diff container %s: %w", id, err)
	}
	return fileChanges(raw.Changes), nil
}

func fileChanges(raw []container.FilesystemChange) []FileChange {
	out := make([]FileChange, 0, len(raw))
	for _, r := range raw {
		kind := FileModified
		switch r.Kind {
		case container.ChangeAdd:
			kind = FileAdded
		case container.ChangeDelete:
			kind = FileDeleted
		}
		out = append(out, FileChange{Path: r.Path, Kind: kind})
	}
	return out
}

// StatContainerPath implements ContainerDiffer. It reads only the file's metadata.
func (c *Client) StatContainerPath(ctx context.Context, id, path string) (DiffStat, error) {
	res, err := c.cli.ContainerStatPath(ctx, id, dockerclient.ContainerStatPathOptions{Path: path})
	if err != nil {
		return DiffStat{}, fmt.Errorf("docker: stat path in container %s: %w", id, err)
	}
	st := res.Stat
	return DiffStat{Mode: st.Mode, LinkTarget: st.LinkTarget, Size: st.Size, ModTime: st.Mtime}, nil
}

// ContainerLayout implements ContainerDiffer: volume, bind and tmpfs destinations.
func (c *Client) ContainerLayout(ctx context.Context, id string) (FilesystemLayout, error) {
	info, err := c.containerInspect(ctx, id)
	if err != nil {
		return FilesystemLayout{}, fmt.Errorf("docker: inspect container %s layout: %w", id, err)
	}
	var out FilesystemLayout
	for _, m := range info.Mounts {
		out.MountTargets = append(out.MountTargets, m.Destination)
	}
	if info.HostConfig != nil {
		for target := range info.HostConfig.Tmpfs {
			out.MountTargets = append(out.MountTargets, target)
		}
	}
	if info.Config != nil {
		out.WorkingDir = info.Config.WorkingDir
	}
	return out, nil
}
