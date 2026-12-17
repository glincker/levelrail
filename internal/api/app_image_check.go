package api

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/distribution/reference"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/imageupdate"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// ImageManifestChecker asks a registry what a tag points at without pulling it.
type ImageManifestChecker interface {
	ManifestDigest(ctx context.Context, ref string, auth *docker.RegistryAuth) (string, error)
}

// WithImageCheck makes an app update refuse an image tag its registry does not have.
func WithImageCheck(c ImageManifestChecker) Option {
	return func(rt *Router) { rt.imageManifests = c }
}

// checkImageExists returns found=false only on a definite registry 404. Any other
// failure keeps the save and reports a warning, so offline registries keep working.
func (rt *Router) checkImageExists(ctx context.Context, existing, desired store.DesiredService) (warning string, found bool) {
	image := desired.Image
	if rt.imageManifests == nil || spec.IsPendingImage(image) || strings.Contains(image, "@") || rt.imageIsLocal(ctx, existing, image) {
		return "", true
	}
	seconds := rt.runtimeSettings.Int(ctx, runtimesettings.KeyAppsImageCheckTimeout)
	ctx, cancel := context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
	defer cancel()
	// A missing or unusable credential means an anonymous check, which can only warn or confirm.
	auth, err := rt.registryAuthFor(ctx, desired.RegistryCredentialID, image)
	if err != nil {
		auth = nil
	}
	_, err = rt.imageManifests.ManifestDigest(ctx, image, auth)
	switch {
	case err == nil:
		return "", true
	case errors.Is(err, imageupdate.ErrImageNotFound):
		return "", false
	}
	rt.logger.Warn("api: update app: image not verified", slog.String("error", err.Error()), slog.String("name", desired.Name))
	return "the image could not be verified in its registry, saved as given", true
}

// imageIsLocal reports an image this server built or already holds, which no registry has to know.
func (rt *Router) imageIsLocal(ctx context.Context, existing store.DesiredService, image string) bool {
	if existing.LocalImageID() != "" && sameImageRepo(existing.Image, image) {
		return true
	}
	inspector, ok := rt.imageResolver.(docker.ImageInspector)
	if !ok {
		return false
	}
	id, err := inspector.InspectImageID(ctx, image)
	return err == nil && id != ""
}

func sameImageRepo(a, b string) bool {
	na, errA := reference.ParseNormalizedNamed(a)
	nb, errB := reference.ParseNormalizedNamed(b)
	return errA == nil && errB == nil && na.Name() == nb.Name()
}
