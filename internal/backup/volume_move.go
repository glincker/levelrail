package backup

import (
	"context"
	"fmt"
	"io"
)

type byteCounterKey struct{}

// WithByteCounter makes MoveVolume report each chunk it reads to count. A nil count is ignored.
func WithByteCounter(ctx context.Context, count func(int)) context.Context {
	return context.WithValue(ctx, byteCounterKey{}, count)
}

type copyCounter struct {
	r     io.Reader
	count func(int)
}

func (c copyCounter) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if n > 0 {
		c.count(n)
	}
	return n, err
}

// MoveVolume pipes archiver's Archive stream directly into restorer's
// Restore: no S3 target or store.BackupHistory row needed, since the data
// only ever exists transiently in flight. Callers must construct archiver
// against the volume's current node and restorer against its destination,
// and keep dockerVolumeName identical on both ends (see internal/api's
// handleMoveAppWithVolumes).
func MoveVolume(ctx context.Context, archiver VolumeArchiver, restorer VolumeRestorer, dockerVolumeName string) error {
	rc, err := archiver.Archive(ctx, dockerVolumeName)
	if err != nil {
		return fmt.Errorf("backup: move volume %q: archive: %w", dockerVolumeName, err)
	}
	defer func() {
		_ = rc.Close()
	}()

	var src io.Reader = rc
	if count, _ := ctx.Value(byteCounterKey{}).(func(int)); count != nil {
		src = copyCounter{r: rc, count: count}
	}

	if err := restorer.Restore(ctx, dockerVolumeName, src); err != nil {
		return fmt.Errorf("backup: move volume %q: restore: %w", dockerVolumeName, err)
	}
	return nil
}
