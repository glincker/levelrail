package backup

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/docker"
)

// VolumeRestorer untars a previously archived stream back into a named
// Docker volume, in place: it wipes every existing file the volume holds
// first, so this is always a full replace, never a merge, matching
// Restorer's own "the restore command exited zero" contract.
type VolumeRestorer interface {
	Restore(ctx context.Context, volumeName string, archive io.Reader) error
}

// ContainerVolumeRestorer is the real VolumeRestorer: it runs the
// wipe-then-extract command inside a short-lived helper container with
// volumeName mounted read-write.
type ContainerVolumeRestorer struct {
	Runtime docker.Runtime
}

// Restore implements VolumeRestorer. A stream that is not a tar is refused. A volume that holds files is copied
// aside first and put back if the extract or the file check fails.
func (r *ContainerVolumeRestorer) Restore(ctx context.Context, volumeName string, archive io.Reader) error {
	archive, err := requireTar(archive)
	if err != nil {
		return fmt.Errorf("backup: restore volume %q: %w", volumeName, err)
	}
	id, err := createVolumeHelper(ctx, r.Runtime, volumeName, "volrestore", false)
	if err != nil {
		return fmt.Errorf("backup: restore volume %q: %w", volumeName, err)
	}
	defer func() {
		_ = docker.RemoveDetached(context.Background(), r.Runtime, id)
	}()

	if err := refuseHeldVolume(ctx, r.Runtime, id); err != nil {
		return fmt.Errorf("backup: restore volume %q: %w", volumeName, err)
	}

	var safety *safetyCopy
	if skip, _ := ctx.Value(skipSafetyKey{}).(bool); !skip {
		held, err := volumeHoldsFiles(ctx, r.Runtime, id)
		if err != nil {
			return fmt.Errorf("backup: restore volume %q: %w", volumeName, err)
		}
		if held {
			if safety, err = takeSafetyCopy(ctx, r.Runtime, volumeName, id); err != nil {
				return fmt.Errorf("backup: restore volume %q: safety copy failed, nothing was changed (free disk space, or turn on volumes.restore_skip_safety_copy): %w", volumeName, err)
			}
			defer safety.remove()
		}
	}

	if err := startSwap(ctx); err != nil {
		return fmt.Errorf("backup: restore volume %q: %w", volumeName, err)
	}
	if err := r.extract(ctx, id, archive); err != nil {
		if safety == nil {
			return fmt.Errorf("backup: restore volume %q: %w", volumeName, err)
		}
		if rbErr := safety.rollback(context.WithoutCancel(ctx)); rbErr != nil {
			return fmt.Errorf("backup: restore volume %q: %w; putting the previous files back also failed (%w), they are kept in docker volume %q", volumeName, err, rbErr, safety.volume)
		}
		return fmt.Errorf("backup: restore volume %q, previous files were put back: %w", volumeName, err)
	}
	return nil
}

func (r *ContainerVolumeRestorer) extract(ctx context.Context, id string, archive io.Reader) error {
	tally := newArchiveTally(archive)
	defer tally.finish()

	rc, err := r.Runtime.ExecWithInput(ctx, id, volumeRestoreCmd, tally)
	if err != nil {
		return err
	}
	defer func() {
		_ = rc.Close()
	}()
	// Draining reaches the exec's EOF, where a non-zero exit surfaces.
	if _, err := io.Copy(io.Discard, rc); err != nil {
		return err
	}
	if _, err := io.Copy(io.Discard, tally); err != nil {
		return fmt.Errorf("read backup stream: %w", err)
	}
	if tally.readErr != nil {
		return fmt.Errorf("read backup stream: %w", tally.readErr)
	}
	tally.finish()
	return verifyRestored(ctx, r.Runtime, id, tally)
}

// volumeRestoreCmd wipes volumeMountPath's entire existing contents,
// including dotfiles, before extracting the incoming tar stream over it:
// a full replace, matching postgresRestoreCmd/mysqlRestoreCmd's own
// "drop and recreate" framing in restore.go, applied to a filesystem
// instead of a schema. The three glob patterns (regular entries, single-
// dot-prefixed entries, double-dot-prefixed entries) are the standard
// POSIX-shell way to clear a directory's contents without also matching
// "." or ".." themselves; rm -f silently tolerates whichever pattern
// matches nothing.
var volumeRestoreCmd = []string{"sh", "-c", wipeVolumeScript + "; exec tar -xf - -C " + volumeMountPath}
