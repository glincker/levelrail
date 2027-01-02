package backup

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/docker"
)

// VolumeArchiver produces a tar archive of a named Docker volume's
// contents, the app-volume counterpart of Dumper for a database engine.
// The returned ReadCloser's Close must be called by every caller once
// done, the same contract Dumper's own doc comment establishes.
type VolumeArchiver interface {
	Archive(ctx context.Context, volumeName string) (io.ReadCloser, error)
}

// ContainerVolumeArchiver is the real VolumeArchiver: it creates a
// helper container with volumeName mounted read-only, tars its contents
// to stdout, and removes the container once the caller has read the
// stream to completion (or given up partway through).
type ContainerVolumeArchiver struct {
	Runtime docker.Runtime
}

// Archive implements VolumeArchiver.
func (a *ContainerVolumeArchiver) Archive(ctx context.Context, volumeName string) (io.ReadCloser, error) {
	id, err := createVolumeHelper(ctx, a.Runtime, volumeName, "volbackup", true)
	if err != nil {
		return nil, fmt.Errorf("backup: archive volume %q: %w", volumeName, err)
	}

	rc, err := a.Runtime.Exec(ctx, id, volumeArchiveCmd)
	if err != nil {
		_ = docker.RemoveDetached(context.Background(), a.Runtime, id)
		return nil, fmt.Errorf("backup: archive volume %q: %w", volumeName, err)
	}
	return &removeContainerOnClose{ReadCloser: rc, runtime: a.Runtime, containerID: id}, nil
}

// ErrVolumeMissing refuses a backup of a volume Docker does not have, since mounting it would create it.
var ErrVolumeMissing = errors.New("backup: the volume does not exist yet, deploy the app first; nothing was backed up")

type volumeChecker interface {
	CheckVolume(ctx context.Context, volumeName string) (exists, known bool, err error)
}

// CheckVolume reports whether volumeName exists, without creating it.
func (a *ContainerVolumeArchiver) CheckVolume(ctx context.Context, volumeName string) (exists, known bool, err error) {
	return volumeExists(ctx, a.Runtime, volumeName)
}

// requireVolume runs before any helper mounts a volume on this server.
func (r *Runner) requireVolume(ctx context.Context, dockerVolumeName string) error {
	checker, ok := r.VolumeArchiver.(volumeChecker)
	if !ok {
		return nil
	}
	exists, known, err := checker.CheckVolume(ctx, dockerVolumeName)
	if err != nil {
		return fmt.Errorf("backup: volume %q: %w", dockerVolumeName, err)
	}
	if known && !exists {
		return fmt.Errorf("%w (volume %q)", ErrVolumeMissing, dockerVolumeName)
	}
	return nil
}

// emptyBackupMarker records that a backup held no files.
type emptyBackupMarker interface {
	SetBackupEmpty(ctx context.Context, id string) error
}

// ExcludingArchiver is a VolumeArchiver that can leave tar patterns out of the archive.
type ExcludingArchiver interface {
	ArchiveExcluding(ctx context.Context, volumeName string, excludes []string) (io.ReadCloser, error)
}

// ArchiveExcluding implements ExcludingArchiver with tar's --exclude, matched at any path component boundary.
func (a *ContainerVolumeArchiver) ArchiveExcluding(ctx context.Context, volumeName string, excludes []string) (io.ReadCloser, error) {
	id, err := createVolumeHelper(ctx, a.Runtime, volumeName, "volbackup", true)
	if err != nil {
		return nil, fmt.Errorf("backup: archive volume %q: %w", volumeName, err)
	}
	cmd := []string{"tar", "-cf", "-"}
	for _, p := range excludes {
		cmd = append(cmd, "--exclude="+p)
	}
	cmd = append(cmd, "-C", volumeMountPath, ".")
	rc, err := a.Runtime.Exec(ctx, id, cmd)
	if err != nil {
		_ = docker.RemoveDetached(context.Background(), a.Runtime, id)
		return nil, fmt.Errorf("backup: archive volume %q: %w", volumeName, err)
	}
	return &removeContainerOnClose{ReadCloser: rc, runtime: a.Runtime, containerID: id}, nil
}

// errCannotExclude fails a backup closed rather than archive files it was told to leave out.
var errCannotExclude = errors.New("backup: this volume has files to leave out and the archiver cannot leave them out")

// archiveVolume archives one app volume without the files ArchiveExcludes names for it, nor the user's own excludes.
func (r *Runner) archiveVolume(ctx context.Context, serviceName, volumeName, dockerVolumeName string, userExcludes []string) (io.ReadCloser, error) {
	var excludes []string
	if r.ArchiveExcludes != nil && !IsExternalOwner(serviceName) {
		ex, err := r.ArchiveExcludes(ctx, serviceName, volumeName)
		if err != nil {
			return nil, fmt.Errorf("backup: resolve protected files of %q: %w", volumeName, err)
		}
		excludes = ex
	}
	excludes = append(excludes, tarExcludes(userExcludes)...)
	if len(excludes) == 0 {
		return r.VolumeArchiver.Archive(ctx, dockerVolumeName)
	}
	ea, ok := r.VolumeArchiver.(ExcludingArchiver)
	if !ok {
		return nil, errCannotExclude
	}
	return ea.ArchiveExcluding(ctx, dockerVolumeName, excludes)
}

// volumeArchiveCmd tars volumeMountPath's entire contents to stdout,
// uncompressed: the object this produces goes through the same
// S3-compatible upload path every database dump already does, so there
// is no local-disk reason to compress, and busybox tar (the only tar
// Alpine ships without adding a package) has inconsistent gzip support
// across builds, plain tar does not.
var volumeArchiveCmd = []string{"tar", "-cf", "-", "-C", volumeMountPath, "."}

// removeContainerOnClose wraps an exec stream's ReadCloser so Close also
// force-removes the helper container it came from: the container has no
// reason to exist past that point, and a caller of Archive has no other
// way to know its ID to clean it up itself.
type removeContainerOnClose struct {
	io.ReadCloser
	runtime     docker.Runtime
	containerID string
}

func (r *removeContainerOnClose) Close() error {
	err := r.ReadCloser.Close()
	// Cleanup runs against context.Background(), not whatever ctx Archive
	// was called with: the ordinary caller (Runner.runDumpAndUpload's own
	// defer) closes this the instant it's done reading, which is exactly
	// when its own ctx is most likely to already be near cancellation;
	// removing the helper container must not be skipped just because of
	// that timing.
	if rmErr := docker.RemoveDetached(context.Background(), r.runtime, r.containerID); rmErr != nil && err == nil {
		err = rmErr
	}
	return err
}
