package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/distribution/reference"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/imageupdate"
	"github.com/glincker/levelrail/internal/registryhost"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/netguard"
)

// ImageManifestChecker asks a registry what a tag points at without pulling it.
type ImageManifestChecker interface {
	ManifestDigest(ctx context.Context, ref string, auth *docker.RegistryAuth) (string, error)
}

// WithImageCheck makes an app update refuse an image tag its registry does not have.
func WithImageCheck(c ImageManifestChecker) Option {
	// ref: 6cb50f2bfb7e
	return func(rt *Router) { rt.imageManifests = c }
}

// checkImageExists returns found=false only on a definite registry 404. Any other
// failure keeps the save and reports a warning, so offline registries keep working.
func (rt *Router) checkImageExists(ctx context.Context, existing, desired store.DesiredService) (warning string, found bool) {
	image := desired.Image
	if rt.imageManifests == nil || spec.IsPendingImage(image) || strings.Contains(image, "@") || rt.imageIsLocal(ctx, existing, image) {
		return "", true
	}
	ctx, cancel := rt.imageCheckContext(ctx)
	defer cancel()
	// Without an attached credential the check is anonymous: a minted built-in token
	// would tell an app writer which tags other teams' repositories hold.
	var auth *docker.RegistryAuth
	if desired.RegistryCredentialID != "" {
		if a, aerr := rt.registryAuthFor(ctx, desired.RegistryCredentialID, image); aerr == nil {
			auth = a
		}
	}
	_, err := rt.manifestCheckerFor(ctx, image).ManifestDigest(ctx, image, auth)
	switch {
	case err == nil:
		return "", true
	case errors.Is(err, imageupdate.ErrImageNotFound):
		return "", false
	}
	rt.logger.Warn("api: image not verified", slog.String("error", err.Error()), slog.String("name", desired.Name))
	return "the image could not be verified in its registry, used as given", true
}

// checkDeployImage runs checkImageExists for an image named on a deploy; cluster apps skip it, as on update.
func (rt *Router) checkDeployImage(ctx context.Context, existing store.DesiredService, image string) (warning string, found bool) {
	if _, ok := rt.appK8sTargetOf(ctx, existing.Name); ok {
		return "", true
	}
	candidate := existing
	candidate.Image = image
	return rt.checkImageExists(ctx, existing, candidate)
}

func writeImageNotFound(w http.ResponseWriter, image string) {
	writeCodedError(w, http.StatusUnprocessableEntity, "image_not_found",
		fmt.Sprintf("image %q was not found in its registry: check the name and tag", image))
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
	ctx, cancel := rt.imageCheckContext(ctx)
	defer cancel()
	id, err := inspector.InspectImageID(ctx, image)
	return err == nil && id != ""
}

func (rt *Router) imageCheckContext(ctx context.Context) (context.Context, context.CancelFunc) {
	seconds := rt.runtimeSettings.Int(ctx, runtimesettings.KeyAppsImageCheckTimeout)
	return context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
}

// manifestCheckerFor keeps the lookup off private networks unless an operator already
// named the registry, so an app writer cannot use an image name to probe internal hosts.
func (rt *Router) manifestCheckerFor(ctx context.Context, image string) ImageManifestChecker {
	lister, ok := rt.imageManifests.(imageupdate.HTTPTagLister)
	if !ok || lister.Client != nil || rt.registryHostKnown(ctx, registryhost.NormalizeImage(docker.RegistryHost(image))) {
		return rt.imageManifests
	}
	lister.Client = netguard.NewClient()
	return lister
}

// registryHostKnown reports a host named by a stored credential or the built-in registry.
func (rt *Router) registryHostKnown(ctx context.Context, host string) bool {
	if rt.registry != nil {
		if s, err := rt.registry.GetRegistrySettings(ctx); err == nil && s.Enabled && registryhost.Normalize(s.Host) == host {
			return true
		}
	}
	if rt.registryCredentials == nil {
		return false
	}
	creds, err := rt.registryCredentials.ListRegistryCredentials(ctx)
	return err == nil && slices.ContainsFunc(creds, func(c store.RegistryCredential) bool {
		return registryhost.Normalize(c.RegistryHost) == host
	})
}

func sameImageRepo(a, b string) bool {
	na, errA := reference.ParseNormalizedNamed(a)
	nb, errB := reference.ParseNormalizedNamed(b)
	return errA == nil && errB == nil && na.Name() == nb.Name()
}
