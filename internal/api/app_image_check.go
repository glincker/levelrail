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
	"github.com/glincker/levelrail/internal/registrypin"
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

// checkImageExists returns found=false only on an authoritative registry 404. Anything
// else keeps the save and reports a warning, so an unclear answer never blocks.
func (rt *Router) checkImageExists(ctx context.Context, existing, desired store.DesiredService) (warning string, found bool) {
	image := desired.Image
	if rt.imageManifests == nil || spec.IsPendingImage(image) || strings.Contains(image, "@") || rt.imageIsLocal(ctx, existing, image) {
		return "", true
	}
	ctx, cancel := rt.imageCheckContext(ctx)
	defer cancel()
	auth, credentialID := rt.imageCheckLogin(ctx, desired)
	_, err := rt.manifestCheckerFor(ctx, image).ManifestDigest(ctx, image, auth)
	switch {
	case err == nil:
		return "", true
	case errors.Is(err, imageupdate.ErrImageNotFound) && rt.notFoundIsFinal(ctx, existing, desired, auth, credentialID):
		return "", false
	}
	rt.logger.Warn("api: image not verified", slog.String("error", err.Error()), slog.String("name", desired.Name))
	return "the image could not be verified in its registry, used as given", true
}

// notFoundIsFinal reports whether the node's own pull would get the same 404. It may not
// behind a mirror, on a remote node, or when a login this check did not use exists.
func (rt *Router) notFoundIsFinal(ctx context.Context, existing, desired store.DesiredService, auth *docker.RegistryAuth, credentialID string) bool {
	nodes := append([]string{existing.NodeID, desired.NodeID}, existing.ReplicaNodes...)
	if slices.ContainsFunc(nodes, func(id string) bool { return !rt.isLocalNode(rt.canonicalNodeID(id)) }) {
		return false
	}
	if _, mirrored := registrypin.Current(ctx).Rewrite(desired.Image); mirrored {
		return false
	}
	// A refused login is ErrCredentialsRequired, so a 404 with one in hand authenticated.
	if auth != nil {
		return true
	}
	// A credential that could not be resolved or does not fit leaves an anonymous guess.
	if credentialID != "" {
		return false
	}
	if rt.registryCredentials == nil {
		return true
	}
	creds, err := rt.registryCredentials.ListRegistryCredentials(ctx)
	return err == nil && !slices.ContainsFunc(creds, func(c store.RegistryCredential) bool {
		return docker.CredentialFitsImage(c.RegistryHost, desired.Image)
	})
}

// imageCheckLogin is the login the pull would use and the credential it came from. Without
// one the lookup is anonymous: a minted token would show other teams' repositories.
func (rt *Router) imageCheckLogin(ctx context.Context, desired store.DesiredService) (*docker.RegistryAuth, string) {
	id := desired.RegistryCredentialID
	if id == "" {
		id = rt.hostMatchedCredentialID(ctx, desired)
	}
	if id == "" {
		return nil, ""
	}
	auth, err := rt.registryAuthFor(ctx, id, desired.Image)
	if err != nil {
		return nil, id
	}
	return auth, id
}

// hostMatchedCredentialID is the saved credential a pull picks by registry host, when that setting is on.
func (rt *Router) hostMatchedCredentialID(ctx context.Context, desired store.DesiredService) string {
	if desired.Labels[spec.NoRegistryMatchLabel] != "" || rt.registryCredentials == nil ||
		!rt.runtimeSettings.Bool(ctx, runtimesettings.KeyRegistryMatchCredentialsByHost) {
		return ""
	}
	lookup, _ := rt.registryCredentials.(store.ProjectOrgLookup)
	if !store.RegistryHostMatchAllowed(ctx, lookup, desired.ProjectID) {
		return ""
	}
	creds, err := rt.registryCredentials.ListRegistryCredentials(ctx)
	if err != nil {
		return ""
	}
	host := docker.NormalizeImage(docker.RegistryHost(desired.Image))
	for _, c := range creds {
		if docker.Normalize(c.RegistryHost) == host {
			return c.ID
		}
	}
	return ""
}

// admitImage checks desired's image and writes the refusal itself. The check and
// the tag suggestions share one time limit.
func (rt *Router) admitImage(w http.ResponseWriter, r *http.Request, existing, desired store.DesiredService) (warning string, ok bool) {
	ctx, cancel := rt.imageCheckContext(r.Context())
	defer cancel()
	warning, found := rt.checkImageExists(ctx, existing, desired)
	if found {
		return warning, true
	}
	msg := fmt.Sprintf("image %q was not found in its registry: check the name and tag", desired.Image)
	if tags := rt.closestImageTags(ctx, r, desired); len(tags) > 0 {
		msg += " (closest tags: " + strings.Join(tags, ", ") + ")"
	}
	writeCodedError(w, http.StatusUnprocessableEntity, "image_not_found", msg)
	return "", false
}

// admitDeployImage is admitImage for an image named on a deploy; cluster apps skip it, as on update.
func (rt *Router) admitDeployImage(w http.ResponseWriter, r *http.Request, existing store.DesiredService, image string) (warning string, ok bool) {
	if _, k8s := rt.appK8sTargetOf(r.Context(), existing.Name); k8s {
		return "", true
	}
	candidate := existing
	candidate.Image = image
	return rt.admitImage(w, r, existing, candidate)
}

// tagSuggester finds the existing tags nearest to the one ref names.
type tagSuggester interface {
	SuggestTags(ctx context.Context, ref string, auth *docker.RegistryAuth) ([]string, error)
}

// closestImageTags is best effort: any failure means no suggestion.
func (rt *Router) closestImageTags(ctx context.Context, r *http.Request, desired store.DesiredService) []string {
	suggester, ok := rt.manifestCheckerFor(ctx, desired.Image).(tagSuggester)
	if !ok {
		return nil
	}
	auth, credentialID := rt.imageCheckLogin(ctx, desired)
	if !rt.mayListImageTags(r, credentialID, auth) {
		return nil
	}
	tags, err := suggester.SuggestTags(ctx, desired.Image, auth)
	if err != nil {
		return nil
	}
	return tags
}

// mayListImageTags requires the caller's own grant for any stored login, since a tag
// list says more than one lookup. A minted built-in token is never used to list.
func (rt *Router) mayListImageTags(r *http.Request, credentialID string, auth *docker.RegistryAuth) bool {
	if auth == nil {
		return true
	}
	if auth.Bearer != "" {
		return false
	}
	denied, err := rt.firstDeniedRef(r, AbilityReadSensitive, []resourceRef{registryCredentialRef(credentialID)})
	return err == nil && denied == nil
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
	if !ok || lister.Client != nil || rt.registryHostKnown(ctx, docker.NormalizeImage(docker.RegistryHost(image))) {
		return rt.imageManifests
	}
	lister.Client = netguard.NewClient()
	return lister
}

// registryHostKnown reports a host named by a stored credential or the built-in registry.
func (rt *Router) registryHostKnown(ctx context.Context, host string) bool {
	if rt.registry != nil {
		if s, err := rt.registry.GetRegistrySettings(ctx); err == nil && s.Enabled && docker.Normalize(s.Host) == host {
			return true
		}
	}
	if rt.registryCredentials == nil {
		return false
	}
	creds, err := rt.registryCredentials.ListRegistryCredentials(ctx)
	return err == nil && slices.ContainsFunc(creds, func(c store.RegistryCredential) bool {
		return docker.Normalize(c.RegistryHost) == host
	})
}

func sameImageRepo(a, b string) bool {
	na, errA := reference.ParseNormalizedNamed(a)
	nb, errB := reference.ParseNormalizedNamed(b)
	return errA == nil && errB == nil && na.Name() == nb.Name()
}
