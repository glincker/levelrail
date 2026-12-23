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

// ImageBuiltLabel holds the id of the instance that built an image. Containers
// inherit image labels, so it never says anything about a container's owner.
const ImageBuiltLabel = "levelrail.image.built"

// Owned reports whether the listing instance built the image. Without a known
// instance nothing is owned, so cleanup leaves every image alone.
func (r ImageRecord) Owned() bool {
	return r.Instance != "" && r.Labels[ImageBuiltLabel] == r.Instance
}

type imageInstanceKey struct{}

// WithImageInstance names the control plane an image listing is for. An agent has
// no instance of its own, so the id comes with each cleanup request.
func WithImageInstance(ctx context.Context, instance string) context.Context {
	return context.WithValue(ctx, imageInstanceKey{}, instance)
}

// ImageInstance returns the id set by WithImageInstance, empty without one.
func ImageInstance(ctx context.Context) string {
	id, _ := ctx.Value(imageInstanceKey{}).(string)
	return id
}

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
