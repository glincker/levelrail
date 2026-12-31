package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/distribution/reference"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/imagesig"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// buildPreviewCompose inlines the repository files of a pull request's compose file and
// builds its build: services. The code is untrusted: build arguments see only p.env, never
// the app's variables, and images go only to repos this preview owns.
func (rt *Router) buildPreviewCompose(ctx context.Context, appName string, p *composePreview, gs store.GitSource, dir, headSHA string, body []byte) (out repoComposeResult, err error) {
	// ref: 8a76c9ae7e3c
	commit := checkoutCommit(dir, headSHA)
	resolved, err := compose.ResolveRepo(body, compose.RepoSource{
		Root: dir, ComposePath: gs.ComposePath, Vars: p.env,
		ImageFor: func(service string) string { return p.name + "-" + service + ":" + commit },
	})
	if err != nil {
		return repoComposeResult{}, err
	}
	if p.imagesOnly && len(resolved.Builds) > 0 {
		var missing []string
		for _, b := range resolved.Builds {
			missing = append(missing, b.Service)
		}
		return repoComposeResult{}, previewRefusal("send an image for every service the compose file builds, missing: " + strings.Join(missing, ", "))
	}
	if limit := rt.runtimeSettings.Limit(ctx, runtimesettings.KeyComposeRepoMaxBuilds); len(resolved.Builds) > limit {
		return repoComposeResult{}, fmt.Errorf("this compose file builds %d services, over the limit of %d (%s)", len(resolved.Builds), limit, runtimesettings.KeyComposeRepoMaxBuilds)
	}
	// The production app's policy and allow list apply: a preview has none of its own.
	if err := rt.scanInlined(ctx, appName, resolved.Inlined); err != nil {
		return repoComposeResult{}, errors.New(deployErrorMessage(err))
	}
	progress := build.SlogProgress(rt.logger)
	for _, n := range resolved.Notes {
		progress(build.ProgressEvent{Step: "compose", Log: "note: " + n, Stream: "stderr"})
	}
	out = repoComposeResult{body: resolved.Body, built: map[string]deploy.ImageResolution{}}
	if len(resolved.Builds) == 0 {
		return out, nil
	}
	if commit == "" {
		return repoComposeResult{}, errors.New("the pull request commit is unknown, so its images cannot be named")
	}
	builder, ok := rt.builder.(serviceBuilder)
	if !ok {
		return repoComposeResult{}, errors.New("this compose file uses build:, but builds are not configured on this control plane")
	}
	// The stack limit is checked again on the final services; here it stops the builds themselves.
	if p.maxServices > 0 && len(resolved.Builds) > p.maxServices {
		return repoComposeResult{}, fmt.Errorf("a preview may start at most %d services, this file builds %d (setting %s)", p.maxServices, len(resolved.Builds), runtimesettings.KeyPreviewComposeMaxServices)
	}
	keys := make([]string, len(resolved.Builds))
	for i, b := range resolved.Builds {
		keys[i] = b.Service
	}
	if err := rt.claimPreviewRepos(ctx, p.name, keys); err != nil {
		return repoComposeResult{}, err
	}
	defer func() {
		if err != nil {
			rt.dropUnusedPreviewBuilds(ctx, p.name, keys)
		}
	}()
	ctx = imagesig.WithProjectID(ctx, p.project)
	for i, b := range resolved.Builds {
		if err := p.checkCurrent(ctx); err != nil {
			return repoComposeResult{}, err
		}
		if i > 0 {
			// A name can change hands while an earlier service builds.
			if err := rt.claimPreviewRepos(ctx, p.name, []string{b.Service}); err != nil {
				return repoComposeResult{}, err
			}
		}
		repo := p.name + "-" + b.Service
		res, err := builder.BuildService(ctx, deploy.Request{
			ServiceName: repo, SourceDir: dir, CommitSHA: commit, ImageRepo: repo, Target: b.Target,
			Preview: true, PreviewParent: appName, ProjectID: p.project,
			CheckBaseImage: rt.previewImageCheck(p.name),
			Service: spec.Service{
				Build:   spec.Build{Type: spec.BuildDockerfile, BaseDirectory: b.ContextDir, Path: b.Dockerfile, Args: b.Args},
				Runtime: &spec.RuntimeOptions{Platform: b.Platform},
			},
		}, progress)
		if err != nil {
			rt.logger.Warn("api: compose preview: build failed", slog.String("preview", p.name), slog.String("service", b.Service))
			return repoComposeResult{}, errors.New(deployErrorMessage(err))
		}
		out.built[repo+":"+commit] = res
	}
	return out, nil
}

// builtKeys are the compose service keys this result built an image for.
func (r repoComposeResult) builtKeys(name string) []string {
	keys := make([]string, 0, len(r.built))
	for ref := range r.built {
		repo, _, _ := strings.Cut(ref, ":")
		keys = append(keys, strings.TrimPrefix(repo, name+"-"))
	}
	return keys
}

// claimPreviewRepos admits the name of every service to build and claims its image repo, so a
// pull request can never write a tag another app runs. A refusal keeps no new claim.
func (rt *Router) claimPreviewRepos(ctx context.Context, previewName string, keys []string) error {
	ctx = withAppViewer(ctx, nil)
	for _, k := range keys {
		if err := spec.ValidateServiceName(previewName + "-" + k); err != nil {
			return fmt.Errorf("service %q cannot be built: %w", k, err)
		}
	}
	release, err := rt.lockAdmitPreviewServices(ctx, previewName, keys)
	if err != nil {
		return err
	}
	defer release()
	for i, k := range keys {
		repo := previewName + "-" + k
		if status, msg := rt.checkFinalImageRepo(ctx, repo, repo, true); status != 0 {
			for _, done := range keys[:i] {
				rt.releaseUnusedPreviewClaim(ctx, previewName+"-"+done)
			}
			return errors.New(msg)
		}
	}
	return nil
}

// releaseUnusedPreviewClaim frees the claim of a name with no service. The caller holds the name lock.
func (rt *Router) releaseUnusedPreviewClaim(ctx context.Context, name string) {
	if _, err := rt.apps.GetDesiredService(ctx, name); errors.Is(err, store.ErrServiceNotFound) {
		rt.releaseImageRepoClaim(ctx, name)
	}
}

// dropUnusedPreviewBuilds undoes the claims and images of a deploy that did not save its services.
func (rt *Router) dropUnusedPreviewBuilds(ctx context.Context, previewName string, keys []string) {
	ctx = context.WithoutCancel(ctx)
	for _, k := range keys {
		unlock := lockAppName(previewName + "-" + k)
		rt.releaseUnusedPreviewClaim(ctx, previewName+"-"+k)
		unlock()
	}
	rt.removePreviewImages(ctx, previewName)
}

// removePreviewImages deletes the images built for a preview's services that no longer exist.
// It finds them by name, so a service an earlier push removed is covered too. Best effort.
func (rt *Router) removePreviewImages(ctx context.Context, previewName string) {
	if rt.imageInventory == nil {
		return
	}
	inv, err := rt.imageInventory("")
	if err != nil {
		rt.logger.Warn("api: compose preview: image inventory unavailable", slog.String("error", err.Error()), slog.String("preview", previewName))
		return
	}
	recs, err := inv.ListAllImages(ctx)
	if err != nil {
		rt.logger.Warn("api: compose preview: list images failed", slog.String("error", err.Error()), slog.String("preview", previewName))
		return
	}
	var repos []string
	for _, r := range recs {
		// Only images this server built, never one an operator loaded under a similar name.
		if !r.Owned() {
			continue
		}
		for _, tag := range r.Tags {
			repo, _, _ := strings.Cut(tag, ":")
			if strings.HasPrefix(repo, previewName+"-") && !strings.Contains(repo, "/") && !slices.Contains(repos, repo) {
				repos = append(repos, repo)
			}
		}
	}
	for _, repo := range repos {
		if _, err := rt.apps.GetDesiredService(ctx, repo); !errors.Is(err, store.ErrServiceNotFound) {
			continue
		}
		if owner, err := rt.apps.ImageRepoOwner(ctx, normalizeImageRepo(repo)); err != nil || (owner != "" && owner != repo) {
			continue
		}
		if rt.imageGuard != nil {
			// Holders go first, or Docker keeps the images they reference.
			if err := rt.imageGuard.DropApp(ctx, repo); err != nil {
				rt.logger.Warn("api: compose preview: remove image holders failed", slog.String("error", err.Error()), slog.String("name", repo))
			}
		}
		rt.removeAppImages(ctx, repo, "", nil)
	}
}

// refuseLocalImagesOfOthers applies refuseLocalImageOfOthers to every image a preview would run.
// nodePins are the nodes the compose file itself picks, which win over the stored ones.
func (rt *Router) refuseLocalImagesOfOthers(ctx context.Context, previewName string, services []store.DesiredService, nodePins map[string]string) error {
	for _, svc := range services {
		nodeID := svc.NodeID
		if pin, ok := nodePins[svc.Name]; ok {
			nodeID = pin
		}
		if err := rt.refuseLocalImageOfOthers(ctx, previewName, svc.Image, nodeID); err != nil {
			return fmt.Errorf("service %q: %w", strings.TrimPrefix(svc.Name, previewName+"-"), err)
		}
	}
	return nil
}

// previewImageCheck is the CheckBaseImage of every build made for a preview.
func (rt *Router) previewImageCheck(previewName string) func(context.Context, string) error {
	return func(ctx context.Context, image string) error {
		return rt.refuseLocalImageOfOthers(ctx, previewName, image, "")
	}
}

// PullRequestImageCheck vets the base images of a pull request pipeline build. Such a run owns
// no image, so every image built on this server is refused.
func (rt *Router) PullRequestImageCheck() func(context.Context, string) error {
	return rt.previewImageCheck("")
}

// shortImageIDRe matches a name Docker also resolves as the start of a local image ID.
var shortImageIDRe = lazyre.New(`^[a-f0-9]{1,64}$`)

// refuseLocalImageOfOthers stops a pull request from running or building on an image this server
// built for another app: it can hold that app's code and build-time values. Registry images are not affected.
func (rt *Router) refuseLocalImageOfOthers(ctx context.Context, previewName, image, nodeID string) error {
	if shortImageIDRe.MatchString(image) {
		return fmt.Errorf("image %q can be a local image ID, which a preview may not run or build on: add a tag", image)
	}
	named, err := reference.ParseNormalizedNamed(image)
	if err != nil {
		return fmt.Errorf("%q is not a valid image name", image)
	}
	repo := reference.FamiliarName(named)
	if repo == "sha256" {
		return errors.New("a preview may not run or build on an image by its local ID")
	}
	if reference.IsNameOnly(named) && shortImageIDRe.MatchString(repo) {
		return fmt.Errorf("image %q can be a local image ID, which a preview may not run or build on: add a tag", image)
	}
	if reference.Domain(named) == "localhost" {
		return fmt.Errorf("image %q exists only on this server, which a preview may not run or build on", image)
	}
	owner, err := rt.apps.ImageRepoOwner(ctx, named.Name())
	if err != nil {
		return fmt.Errorf("check image %q: %w", image, err)
	}
	for _, app := range []string{repo, owner} {
		if app == "" || strings.HasPrefix(app, previewName+"-") {
			continue
		}
		local, err := rt.builtLocallyFor(ctx, app, repo, named)
		if err != nil {
			return fmt.Errorf("check image %q: %w", image, err)
		}
		if local {
			return fmt.Errorf("image %q was built on this server for another app, which a preview may not run or build on", image)
		}
	}
	if owner != "" && strings.HasPrefix(owner, previewName+"-") {
		return nil
	}
	nodes := []string{""}
	if nodeID != "" {
		nodes = append(nodes, nodeID)
	}
	for _, node := range nodes {
		built, err := rt.builtImageOnNode(ctx, node, named)
		if err != nil {
			return fmt.Errorf("check image %q: %w", image, err)
		}
		if built {
			return fmt.Errorf("image %q was built on this server, which a preview may not run or build on", image)
		}
	}
	return nil
}

// builtImageOnNode reports whether node holds named with the label every build here sets. A
// pipeline build has no app that owns its image, so only the label tells.
func (rt *Router) builtImageOnNode(ctx context.Context, node string, named reference.Named) (bool, error) {
	if rt.imageInventory == nil {
		return false, nil
	}
	inv, err := rt.imageInventory(node)
	if err != nil {
		return false, err
	}
	recs, err := inv.ListAllImages(ctx)
	if err != nil {
		return false, err
	}
	_, digested := named.(reference.Digested)
	want := reference.TagNameOnly(named).String()
	return slices.ContainsFunc(recs, func(r docker.ImageRecord) bool {
		if _, built := r.Labels[docker.ImageBuiltLabel]; !built {
			return false
		}
		if digested {
			return r.MatchesRef([]string{want})
		}
		return slices.ContainsFunc(r.Tags, func(tag string) bool {
			have, err := reference.ParseNormalizedNamed(tag)
			return err == nil && have.String() == want
		})
	}), nil
}

// builtLocallyFor reports whether app runs or has built named on this server.
func (rt *Router) builtLocallyFor(ctx context.Context, app, repo string, named reference.Named) (bool, error) {
	tagged, digest := "", ""
	if d, ok := named.(reference.Digested); ok {
		digest = d.Digest().String()
	}
	if t, ok := reference.TagNameOnly(named).(reference.Tagged); ok {
		tagged = repo + ":" + t.Tag()
	}
	same := func(image, id string) bool {
		return (tagged != "" && taggedImageRef(image) == tagged) || (digest != "" && id == digest)
	}
	svc, err := rt.apps.GetDesiredService(ctx, app)
	if err != nil && !errors.Is(err, store.ErrServiceNotFound) {
		return false, err
	}
	if err == nil && svc.LocalImageID() != "" && same(svc.Image, svc.LocalImageID()) {
		return true, nil
	}
	if rt.deployAttempts == nil {
		return false, nil
	}
	attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, app)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(attempts, func(a store.DeployAttempt) bool {
		return a.DigestReason == store.DigestReasonLocalBuild && same(a.Image, a.ImageDigest)
	}), nil
}
