package backup

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/docker"
)

const copySourceMountPath = "/src"

// copyIntoEmptyScript refuses a target that holds files, so a copy never overwrites data.
const copyIntoEmptyScript = `test -z "$(ls -A ` + volumeMountPath + ` | head -n 1)" || { echo "the target volume is not empty" >&2; exit 3; }
cp -a ` + copySourceMountPath + `/. ` + volumeMountPath + `/ && rm -f ` + volumeMountPath + `/standby.signal`

// CopyVolumeIntoEmpty copies every file of volume from into the empty volume to and drops standby.signal.
// The source is mounted read-only and never changed.
func CopyVolumeIntoEmpty(ctx context.Context, rt docker.Runtime, from, to string) error {
	// ref: 4a88517a319e
	suffix, err := randomHelperSuffix()
	if err != nil {
		return fmt.Errorf("generate helper container name: %w", err)
	}
	id, err := rt.Create(ctx, docker.ContainerSpec{
		Name:    "volcopy-" + suffix,
		Image:   volumeHelperImage,
		Command: []string{"sleep", "86400"},
		Volumes: []docker.VolumeMount{
			{Name: from, ContainerPath: copySourceMountPath, ReadOnly: true},
			{Name: to, ContainerPath: volumeMountPath},
		},
	})
	if err != nil {
		return fmt.Errorf("create copy helper: %w", err)
	}
	defer func() { _ = docker.RemoveDetached(context.Background(), rt, id) }()
	if err := rt.Start(ctx, id); err != nil {
		return fmt.Errorf("start copy helper: %w", err)
	}
	if _, err := helperOutput(ctx, rt, id, copyIntoEmptyScript); err != nil {
		return fmt.Errorf("copy volume %q into %q: %w", from, to, err)
	}
	return nil
}
