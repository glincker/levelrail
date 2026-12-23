package docker

import (
	"context"
	"log/slog"
	"path"
	"strings"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/mount"
)

// AnonymousVolumeLabel marks an unnamed volume created for one of our containers.
// Docker records no creator, so without it a later cleanup cannot claim the volume.
const AnonymousVolumeLabel = "levelrail.volume.anonymous"

// Owned reports whether labels prove Levelrail built the image. Anything else on
// a shared host, pulled images included, is left alone by cleanup.
func (r ImageRecord) Owned() bool { return LevelrailOwned(r.Labels) }

// ownsVolume is strict: with an instance label configured only an exact match counts.
func (c *Client) ownsVolume(labels map[string]string) bool {
	if c.hasInstanceLabel() {
		return labels[c.instanceLabelKey] == c.instanceLabelValue
	}
	return managedBy(labels, "") == ManagedPlatform
}

// labelImageVolumes declares each VOLUME path of the image as a labelled unnamed
// volume. A failed inspect changes nothing, so that volume is kept by cleanup.
func (c *Client) labelImageVolumes(ctx context.Context, ref string, hc *container.HostConfig) {
	img, err := c.cli.ImageInspect(ctx, ref)
	if err != nil {
		slog.Debug("docker: image volumes not labelled", slog.String("image", ref), slog.String("error", err.Error()))
		return
	}
	if img.Config == nil || len(img.Config.Volumes) == 0 {
		return
	}
	taken := map[string]bool{}
	for _, m := range hc.Mounts {
		taken[path.Clean(m.Target)] = true
	}
	for p := range hc.Tmpfs {
		taken[path.Clean(p)] = true
	}
	for _, b := range hc.Binds {
		if parts := strings.Split(b, ":"); len(parts) > 1 {
			taken[path.Clean(parts[1])] = true
		}
	}
	for p := range img.Config.Volumes {
		target := path.Clean(p)
		if !path.IsAbs(target) || target == "/" || taken[target] {
			continue
		}
		taken[target] = true
		hc.Mounts = append(hc.Mounts, mount.Mount{
			Type:   mount.TypeVolume,
			Target: target,
			VolumeOptions: &mount.VolumeOptions{
				Labels: c.withInstanceLabel(map[string]string{AnonymousVolumeLabel: "true"}),
			},
		})
	}
}
