package docker

import (
	"context"
	"strings"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/docker/docker/api/types/image"

	"github.com/glincker/levelrail/internal/runtimesettings/registrymirror"
)

// mirrorImageLabel keeps the reference a container was asked to run when it was
// created from the mirrored name, so observed state still matches desired state.
const mirrorImageLabel = "io.levelrail.image-ref"

// mirrorAuth is the login for a mirrored ref. An upstream credential is never reused.
func mirrorAuth(ctx context.Context, ref string) *RegistryAuth {
	// ref: 3f3e9deb9a3b
	host, _, _ := strings.Cut(ref, "/")
	user, password, ok := registrymirror.Credential(ctx, host)
	if !ok {
		return nil
	}
	return &RegistryAuth{Username: user, Password: password}
}

// inspectImage inspects ref, falling back to its mirrored name: a digest pin
// pulled through a mirror is only known to the engine under the mirror.
func (c *Client) inspectImage(ctx context.Context, ref string) (image.InspectResponse, error) {
	resp, err := c.cli.ImageInspect(ctx, ref)
	if err == nil || !strings.Contains(ref, "@") || !cerrdefs.IsNotFound(err) {
		return resp, err
	}
	if to, ok := registrymirror.Current(ctx).Rewrite(ref); ok {
		return c.cli.ImageInspect(ctx, to)
	}
	return resp, err
}

// runRef is the name the engine can create a container from.
func (c *Client) runRef(ctx context.Context, ref string) string {
	to, ok := registrymirror.Current(ctx).Rewrite(ref)
	if !ok || !strings.Contains(ref, "@") {
		return ref
	}
	if _, err := c.cli.ImageInspect(ctx, ref); !cerrdefs.IsNotFound(err) {
		return ref
	}
	return to
}

// mirrorFrom is where ref is pulled from. An image with its own credential is pulled
// directly, the mirror never sees that login.
func mirrorFrom(ctx context.Context, ref string, auth *RegistryAuth) (string, bool) {
	if auth != nil {
		return ref, false
	}
	return registrymirror.Current(ctx).Rewrite(ref)
}

// mirrorLabels always sets the label so an image or caller cannot supply its own.
func mirrorLabels(labels map[string]string, requested, runImage string) map[string]string {
	v := ""
	if runImage != requested {
		v = requested
	}
	out := mergeNetworkLabels(nil, labels)
	if out == nil {
		out = map[string]string{}
	}
	out[mirrorImageLabel] = v
	return out
}

// requestedImage trusts the label only when it mirrors to the engine's image or names the
// same digest, so changing the mirror does not recreate pinned containers.
func requestedImage(ctx context.Context, labels map[string]string, engineImage string) string {
	if v := labels[mirrorImageLabel]; v != "" {
		_, want, pinned := strings.Cut(v, "@")
		if _, have, ok := strings.Cut(engineImage, "@"); pinned && ok && want == have {
			return v
		}
		if to, ok := registrymirror.Current(ctx).Rewrite(v); ok && to == engineImage {
			return v
		}
	}
	return engineImage
}
