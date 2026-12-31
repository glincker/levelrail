package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/distribution/reference"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/store"
)

// normalizeImageRepo folds docker.io/library prefixes and case so spellings of one repo compare equal.
func normalizeImageRepo(repo string) string {
	repo = strings.ToLower(strings.TrimSpace(repo))
	named, err := reference.ParseNormalizedNamed(repo)
	if err != nil {
		return repo
	}
	return named.Name()
}

// checkFinalImageRepo is the single ownership gate on the repo a build or spec will
// actually use. claim records ownership atomically; otherwise it only reads. Errors fail closed.
func (rt *Router) checkFinalImageRepo(ctx context.Context, name, repo string, claim bool) (int, string) {
	if repo == "" {
		return 0, ""
	}
	norm := normalizeImageRepo(repo)
	all, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return http.StatusInternalServerError, "could not verify the image repo is unused"
	}
	// A clone still holding the source image only borrows that repo, so it must not count as its owner.
	all = slices.Clone(all)
	for i, o := range all {
		if rt.ownImageRepo(ctx, o.Name, o.Image) == o.Name {
			all[i].Image = ""
		}
	}
	if other := imageRepoOwner(all, name, norm); other != "" {
		return http.StatusConflict, imageRepoTakenMsg(ctx, repo, other)
	}
	var owner string
	if claim {
		owner, err = rt.apps.ClaimImageRepo(ctx, norm, name)
	} else {
		owner, err = rt.apps.ImageRepoOwner(ctx, norm)
	}
	if err != nil {
		return http.StatusInternalServerError, "could not verify the image repo is unused"
	}
	if owner != "" && owner != name {
		return http.StatusConflict, imageRepoTakenMsg(ctx, repo, owner)
	}
	return 0, ""
}

// checkRunImage is the ownership gate for an image an app wants to run, not build. ownImageRepo would answer
// with the app's own name for a repo another app owns, so the repo of the image itself is checked here.
// Several apps may run one image pulled from a registry; an image this server built stays with its app and
// siblings, the other services of the same stack.
func (rt *Router) checkRunImage(ctx context.Context, name, image string, siblings ...string) (int, string) {
	row, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil && !errors.Is(err, store.ErrServiceNotFound) {
		return http.StatusInternalServerError, "could not verify which app owns image " + image
	}
	// What the app runs now was admitted before, or handed over by a clone or a promotion.
	if err == nil && row.Image == image {
		return 0, ""
	}
	named, err := reference.ParseNormalizedNamed(image)
	if err != nil {
		return http.StatusBadRequest, "image " + image + " is not a valid image reference, use name:tag or name@sha256:digest"
	}
	repo := reference.FamiliarName(named)
	// Docker reads these as the ID of any local image, which names no owner to check.
	if repo == "sha256" || shortImageIDRe.MatchString(image) || reference.IsNameOnly(named) && shortImageIDRe.MatchString(repo) {
		return http.StatusBadRequest, "image " + image + " can be a local image ID, use name:tag or name@sha256:digest"
	}
	owner, err := rt.localImageOwner(ctx, name, repo, named)
	if err != nil {
		return http.StatusInternalServerError, "could not verify which app owns image " + image
	}
	if owner != "" && slices.Contains(siblings, owner) {
		return 0, ""
	}
	if st, msg := rt.checkFinalImageRepo(ctx, name, rt.ownImageRepo(ctx, name, image), false); st != 0 {
		return st, msg
	}
	if owner == "" || owner == name {
		return 0, ""
	}
	if appLabelFor(ctx, owner) == hiddenAppLabel {
		return http.StatusConflict, "image " + image + " was built on this server for another app, so app " + name +
			" cannot use it. Push the image to a registry and use that reference."
	}
	return http.StatusConflict, "image " + image + " was built on this server for app " + owner + ", so app " + name +
		" cannot use it. Promote or clone app " + owner + " instead, or push the image to a registry and use that reference."
}

// localImageOwner is the app whose build on this server named is, or "" for an image no app here built.
func (rt *Router) localImageOwner(ctx context.Context, name, repo string, named reference.Named) (string, error) {
	owner, err := rt.apps.ImageRepoOwner(ctx, normalizeImageRepo(named.Name()))
	if err != nil {
		return "", err
	}
	if owner != "" {
		// A bare name tagged with a commit is how builds here are named, also for rows with no build record.
		if tagged, ok := named.(reference.Tagged); ok && !strings.Contains(repo, "/") && commitSHATag.MatchString(tagged.Tag()) {
			return owner, nil
		}
		local, err := rt.builtLocallyFor(ctx, owner, repo, named)
		if err != nil || !local {
			return "", err
		}
		return owner, nil
	}
	// Builds from before every repo was claimed have no owner on record, so the app that built the image is it.
	own, err := rt.builtLocallyFor(ctx, name, repo, named)
	if err != nil {
		return "", err
	}
	if own {
		return name, nil
	}
	all, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return "", err
	}
	for _, o := range all {
		if o.Name == name || !sameImageRepo(o.Image, named.Name()) {
			continue
		}
		local, err := rt.builtLocallyFor(ctx, o.Name, repo, named)
		if err != nil {
			return "", err
		}
		if local {
			return o.Name, nil
		}
	}
	return "", nil
}

// AdmitRunImage is checkRunImage for the prebuilt image a spec file names.
func (rt *Router) AdmitRunImage(ctx context.Context, name, image string) error {
	// The refusal is stored on the deploy, whose readers may not read the other app.
	ctx = withAppViewer(ctx, nil)
	if st, msg := rt.checkRunImage(ctx, name, image); st != 0 {
		return errors.New(msg)
	}
	return nil
}

// AdmitBuildRepo claims the repo a spec deploy is about to build into, so no app can write another app's tags.
// release undoes a new claim when the deploy left no app behind.
func (rt *Router) AdmitBuildRepo(ctx context.Context, name, repo string) (release func(), err error) {
	ctx = withAppViewer(ctx, nil)
	had, err := rt.apps.ImageRepoOwner(ctx, normalizeImageRepo(repo))
	if err != nil {
		return nil, fmt.Errorf("check image repo %q: %w", repo, err)
	}
	if st, msg := rt.checkFinalImageRepo(ctx, name, repo, true); st != 0 {
		return nil, errors.New(msg)
	}
	if had != "" {
		return func() {}, nil
	}
	return func() { rt.dropUnsavedClaims(ctx, []string{name}) }, nil
}

// checkServiceImageRepo gates and claims the repo a service's image derives for builds.
func (rt *Router) checkServiceImageRepo(ctx context.Context, svc store.DesiredService) (int, string) {
	return rt.checkFinalImageRepo(ctx, svc.Name, rt.ownImageRepo(ctx, svc.Name, svc.Image), true)
}

type appViewerKey struct{}

// withAppViewer sets which app names a refusal built from ctx may show; nil shows none.
func withAppViewer(ctx context.Context, canSee func(string) bool) context.Context {
	return context.WithValue(ctx, appViewerKey{}, canSee)
}

// appLabelFor names app only to a viewer who can read it; work with no viewer never does.
func appLabelFor(ctx context.Context, app string) string {
	canSee, _ := ctx.Value(appViewerKey{}).(func(string) bool)
	return visibleAppLabel(canSee, app, "app "+app)
}

func imageRepoTakenMsg(ctx context.Context, repo, other string) string {
	return "image repo " + repo + " is already used by " + appLabelFor(ctx, other) + ", choose a different image_repo"
}

// imageRepoOwner compares the derived repo of every other app, both sides normalized.
func imageRepoOwner(all []store.DesiredService, name, repo string) string {
	want := normalizeImageRepo(repo)
	for _, o := range all {
		if o.Name != name && normalizeImageRepo(defaultImageRepo(o.Name, o.Image)) == want {
			return o.Name
		}
	}
	return ""
}

// ownImageRepo is the repo this app builds to. An image tagged with a commit SHA whose
// repo another app owns is only a pulled base (a clone), so the app builds to its own name.
func (rt *Router) ownImageRepo(ctx context.Context, name, image string) string {
	repo := defaultImageRepo(name, image)
	if repo == name {
		return repo
	}
	owner, err := rt.apps.ImageRepoOwner(ctx, normalizeImageRepo(repo))
	if err == nil && owner != "" && owner != name {
		return name
	}
	return repo
}

// manualBuildRequestFor is manualBuildRequest with the app's own repo when none was requested.
func (rt *Router) manualBuildRequestFor(ctx context.Context, name string, existing store.DesiredService, req triggerBuildRequest, buildType string) deploy.Request {
	out := manualBuildRequest(name, existing, req, buildType)
	if req.ImageRepo == "" {
		out.ImageRepo = rt.ownImageRepo(ctx, name, existing.Image)
	}
	return out
}

// releaseImageRepoClaim frees the claims a failed create, clone or import took for a new app.
func (rt *Router) releaseImageRepoClaim(ctx context.Context, name string) {
	rel, ok := rt.apps.(interface {
		ReleaseImageRepos(ctx context.Context, app string) error
	})
	if !ok {
		return
	}
	if err := rel.ReleaseImageRepos(context.WithoutCancel(ctx), name); err != nil {
		rt.logger.Warn("api: release image repo claim failed", slog.String("name", name), slog.String("error", err.Error()))
	}
}
