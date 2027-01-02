// Package deploy is the build integration: it connects
// internal/spec's build declaration to internal/build's BuildKit client,
// and a successful build's output to internal/store's desired state,
// closing the loop the application controller (internal/reconcile/
// application) reads from on every reconcile.
package deploy

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/baseimage"
	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/extdb"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// ImageBuilder is the narrow surface this package needs from
// internal/build, so tests can fake it without a real daemon or
// BuildKit connection. *build.Client satisfies this.
type ImageBuilder interface {
	Build(ctx context.Context, req build.Request, progress func(build.ProgressEvent)) (*build.Result, error)

	// BuildRailpack builds a service whose build.Type is
	// spec.BuildRailpack: Railpack's own provider detection replaces a
	// user-authored Dockerfile, scoped to node and golang only (see
	// deployRailpack). A separate method, not a build.Request field,
	// because internal/build's own solve path is genuinely different
	// (Definition-based, not dockerfile.v0-frontend-based; see
	// internal/build/railpack.go's package doc comment).
	BuildRailpack(ctx context.Context, req build.RailpackRequest, progress func(build.ProgressEvent)) (*build.Result, error)
}

// ServiceStore is the narrow surface this package needs from
// internal/store. *store.DB satisfies this.
type ServiceStore interface {
	SaveDesiredService(ctx context.Context, svc store.DesiredService) error
	// GetRegistryCredentialByName resolves build.type: image's optional
	// registryCredential field (a name, spec.Build.RegistryCredential's
	// own doc comment on why not an ID) at deploy time, in deployImage.
	GetRegistryCredentialByName(ctx context.Context, name string) (store.RegistryCredential, error)
	// GetRegistryCredentialByHost serves WithRegistryCredentialHostMatch.
	GetRegistryCredentialByHost(ctx context.Context, host string) (store.RegistryCredential, error)
	// GetDesiredDatabase resolves a { from: "<database>.<field>" } env
	// var's database at deploy time (validateEnv), so an app referencing
	// an unknown database fails the deploy itself rather than only
	// surfacing later as a reconcile failure.
	GetDesiredDatabase(ctx context.Context, name string) (*store.DesiredDatabase, error)
}

// SecretChecker is the narrow surface this package needs from
// internal/secrets.Manager: whether a value has been set for a
// { secret: true } env var, never the value itself. A deploy never
// needs to see a secret's plaintext, only confirm one exists (or
// doesn't, for a required one) before proceeding.
type SecretChecker interface {
	Exists(ctx context.Context, serviceName, envKey string) (bool, error)
}

// VaultConfigChecker is the narrow surface this package needs to check,
// at deploy validation time, whether an operator has actually turned on
// Vault integration before accepting a { vault: { path, key } } env var.
// Deliberately not the resolver itself (internal/vault.Manager's
// Resolve): reaching out to a live Vault server on every deploy
// validation would make an unrelated deploy's success depend on Vault's
// own uptime, so this only checks configuration, the same "confirm
// existence, never fetch the value" boundary SecretChecker draws above.
// Real Vault reachability is still checked, just later: the application
// controller's own resolveEnv step fails the deploy loudly at
// container-create time if the configured Vault is unreachable.
type VaultConfigChecker interface {
	VaultConfigured(ctx context.Context) (bool, error)
}

// BuildMetricsRecorder is the narrow surface this package needs to
// record the build-duration metric. *telemetry.DB satisfies
// this structurally; not imported directly to avoid a dependency this
// package doesn't otherwise need, the same reasoning ImageBuilder/
// ServiceStore/SecretChecker above already establish.
type BuildMetricsRecorder interface {
	RecordBuildDuration(ctx context.Context, serviceName string, d time.Duration, at time.Time) error
}

// AppStore is the narrow surface DeploySpec needs to create-or-reuse a
// store.App and link each fanned-out service to it. *store.DB satisfies
// this structurally. Optional: nil (the default) means DeploySpec
// itself is unavailable (see its own doc comment), not that a caller
// still expecting single-service Deploy calls needs to change.
type AppStore interface {
	SaveApp(ctx context.Context, a store.App) error
	GetAppByName(ctx context.Context, name string) (store.App, error)
	UpdateServiceApp(ctx context.Context, serviceName, appID string) error
}

// Option configures optional Pipeline behavior.
type Option func(*Pipeline)

// WithSecretChecker enables { secret: true } env vars to pass through
// deployment instead of being rejected outright. Without one configured
// (the default), a service declaring any secret-backed env var fails to
// deploy with an explicit error, the same as before envelope-encrypted
// secret storage existed: an operator running Levelrail without a
// master key configured should get a clear failure, not a container
// silently missing a variable it declared as required.
func WithSecretChecker(checker SecretChecker) Option {
	return func(p *Pipeline) { p.secrets = checker }
}

// WithVaultConfigChecker enables { vault: { path, key } } env vars to
// pass through deployment instead of being rejected outright. Without
// one configured (the default), a service declaring any vault-backed
// env var fails to deploy with an explicit error, the same "fail
// loudly without config" shape WithSecretChecker's own absence already
// produces for { secret: true }.
func WithVaultConfigChecker(checker VaultConfigChecker) Option {
	return func(p *Pipeline) { p.vault = checker }
}

// WithBuildMetricsRecorder enables recording build.Result.Duration as
// the build_duration_seconds metric after a successful
// build. Without one configured (the default), a deploy still succeeds
// exactly as before, it just isn't measured: a metrics-store outage
// must never block a real deploy.
func WithBuildMetricsRecorder(recorder BuildMetricsRecorder) Option {
	return func(p *Pipeline) { p.metrics = recorder }
}

// WithLogger overrides the logger used to report a non-fatal metrics
// recording failure. Defaults to slog.Default().
func WithLogger(logger *slog.Logger) Option {
	return func(p *Pipeline) { p.logger = logger }
}

// WithAppStore enables DeploySpec, the multi-service fan-out entry
// point (see that method's own doc comment). Without one configured
// (the default), DeploySpec fails loudly rather than fanning out
// services with no way to link them to an app row.
func WithAppStore(s AppStore) Option {
	return func(p *Pipeline) { p.apps = s }
}

// Request is one deploy attempt for a single service.
type Request struct {
	// ServiceName identifies the service, matching the name the
	// application controller (1.3) reconciles under.
	ServiceName string
	// AppID is the app group a DeploySpec deploys for, recorded as a static site's owner.
	AppID string
	// Service is the app.yaml service block: build config, port, env,
	// resources, health.
	Service spec.Service
	// SourceDir is the local checkout root, the build context.
	SourceDir string
	// CommitSHA tags the built image, and is what a future rollback
	// command points desired.Image back at.
	CommitSHA string
	// ImageRepo is the image name without a tag, e.g. "levelrail/thesvg".
	// Naming policy (namespacing, registry prefix) is the caller's
	// decision, not this package's.
	ImageRepo string

	// AttemptID, when set, receives the resolved digest (WithAttemptRecorder).
	AttemptID string
	// Order enables the stale-deploy guard (WithOrderedStore); nil skips it.
	Order *store.DeployOrder
	// RequireFreshImage fails an image deploy whose registry is unreachable
	// instead of falling back to the cached image.
	RequireFreshImage bool
	// Commit, when set, runs right before desired state is written and can
	// veto it (ErrCanceled), the last point a deploy is cancelable.
	Commit func() error
	// NoCache disables BuildKit's layer cache for a dockerfile build.
	NoCache bool
	// Platforms builds one image for every listed os/arch; empty builds for the app's server.
	Platforms []string
	// Target is the Dockerfile stage to build; empty builds the last stage.
	Target string
	// DockerfileOverride replaces the checkout's Dockerfile for this build.
	DockerfileOverride string
	// SourcePatches are applied in order to the checkout before the build.
	SourcePatches []build.SourcePatch
	// RailpackProvider, when set, fails a Railpack build that detects another provider.
	RailpackProvider string
	// RefreshDesired, when set, runs on the service just before it is saved so
	// fields edited during a long build are not overwritten by the snapshot
	// the request was built from.
	RefreshDesired func(ctx context.Context, desired *store.DesiredService) error
	// AfterSave, when set, runs right after the service row is saved; an error fails this deploy
	// but keeps the row. It runs under the caller's locks, so it must not take one.
	AfterSave func(ctx context.Context, name string) error
	// Stored is the app Service was rebuilt from, so fields a spec cannot
	// carry survive the save. Nil for a deploy of a user's own spec.
	Stored *store.DesiredService
	// CheckBaseImage, when set, vets every image the build reads before it starts, for source
	// this server does not trust. Bases then come from their registry, never a local copy.
	CheckBaseImage func(ctx context.Context, image string) error
	// Preview marks a pull request preview build, which may not use
	// build.secrets unless APP_PREVIEW_BUILD_SECRETS is true.
	Preview bool
	// Candidate marks a trial build: its copy starts even while the app's publish lock is on,
	// so the lock never skips the pre-deploy snapshot.
	Candidate bool
	// CandidateTree names the directory of a static trial build, so it never replaces files the site serves.
	CandidateTree string
	// PreviewParent is the production app a preview belongs to, from the preview record.
	PreviewParent string
	// ProjectID is the project owning the app, so registry host matching stays inside its team.
	// Empty falls back to the stored row's project.
	ProjectID string
	// ProxyAuthorizer vets each app a static site's proxy rules name and
	// returns its scope. Nil refuses every proxy rule.
	ProxyAuthorizer ProxyAuthorizer

	// LiveRoot marks a deploy a signed-in root caller is running now, never a stored approval.
	LiveRoot bool

	// specApproved marks a Service whose host mounts, and so whose own env, a root caller approved.
	specApproved bool
	// baseline is the stored row at deploy start, the base for merging this deploy's env edits at save time.
	baseline *store.DesiredService
	// nextDeploymentID is set by the Next.js build path and reaches the
	// container env in finishDeploy.
	nextDeploymentID string
	// nextBuildID is set for Next.js apps on the shared Redis cache.
	nextBuildID string
	// nextImageCacheMount is set for Next.js source builds that opted into the image cache volume.
	nextImageCacheMount string
	// PullBase resolves the Dockerfile's FROM tags at the registry again.
	PullBase bool
	// baseImages is set only when this deploy ran a build.
	baseImages *baseimage.Collector
}

// Pipeline builds a service (when its build type requires a build) and
// writes the result as that service's new desired state.
type Pipeline struct {
	builder ImageBuilder
	reuse   reuseLedger
	store   ServiceStore
	secrets SecretChecker        // nil is valid: secret-backed env vars are rejected without one
	vault   VaultConfigChecker   // nil is valid: vault-backed env vars are rejected without one
	metrics BuildMetricsRecorder // nil is valid: build duration just isn't recorded
	logger  *slog.Logger

	// staticSites and staticRootDir back build.type: static (static.go);
	// both nil/empty is valid, the same "fail loudly without config"
	// shape secrets above already establishes for a different optional
	// feature.
	staticSites   StaticSiteStore
	staticRootDir string
	// staticRouteLimits caps _redirects, _headers and spec routing rules.
	staticRouteLimits spec.StaticLimits
	staticRecorder    StaticPublishRecorder
	staticPublished   StaticPublishHook

	staticExtractor  StaticExtractor // nil is valid: build.command then fails its deploy loudly
	staticBuildImage string

	apps AppStore // nil is valid: every method except DeploySpec ignores it, see WithAppStore

	loadBalancers   LoadBalancerStore    // nil is valid: the loadbalancer: block is then ignored
	upstreamOptions UpstreamOptionsStore // nil is valid: upstreamProtocol and maxInFlight are ignored
	spendCaps       SpendCapStore        // nil is valid: the budget: block is then ignored
	autoscale       AutoscaleStore       // nil is valid: the autoscale: block is then ignored

	autoscaleCeiling int
	canaryPolicies   CanaryPolicyStore  // nil is valid: strategy: canary and canary: are then ignored
	rolloutPolicies  RolloutPolicyStore // nil is valid: rollout: is then ignored
	startAfter       StartAfterStore    // nil is valid: startAfter: is then ignored
	jobs             JobStore           // nil is valid: the jobs: list is then ignored

	buildCache BuildCacheProvider // nil is valid: builds use only the local and registry caches

	resolver     docker.ImageResolver  // nil keeps image references exactly as given
	inspector    docker.ImageInspector // nil skips recording a build's local image ID
	registryAuth RegistryAuthSource    // nil resolves private images without credentials
	ordered      OrderedStore          // nil disables the stale-deploy guard
	ports        PortAdmitter          // nil skips host port admission (tests, demo)
	names        NameAdmitter          // nil skips name admission before file secrets (tests, demo)
	helpers      HelperImageAdmitter   // nil skips the init and sidecar image gates (tests, demo)
	policies     PolicyAdmitter        // nil skips the deploy policy gate (tests, demo)
	mounts       MountAdmitter         // nil skips the gained host mount check (tests, demo)
	attempts     AttemptRecorder       // nil skips recording digests on attempts

	buildSecretValues BuildSecretValues // nil: build.secrets is rejected at deploy
	buildSecrets      BuildSecretSource // nil is valid: builds mount no package registry secrets

	attest    bool // request BuildKit SBOM and provenance on Dockerfile builds
	buildGate BuildGate
	// localRecorder signs control plane builds.
	localRecorder build.RecordSigner
	supplyChain   SupplyChainHook    // nil skips SBOM storage and the scan gate
	secretScan    SecretScanHook     // nil skips deploy-time secret scanning
	envContract   EnvContractHook    // nil skips the env contract gate
	spendGuard    SpendGuardHook     // nil skips the block_deploys spend cap guard
	imageSig      ImageSignatureHook // nil skips the image signature check
	snapshot      SnapshotHook       // nil falls back to the process default

	locks PublishLocks // nil is valid: no publish lock is ever consulted

	matchCredentialByHost func(context.Context) bool // nil keeps registry host matching off

	procfilePort func(context.Context) int // nil keeps the translator default web port
}

// New builds a Pipeline.
func New(builder ImageBuilder, svcStore ServiceStore, opts ...Option) *Pipeline {
	p := &Pipeline{builder: builder, store: svcStore, logger: slog.Default()}
	for _, opt := range opts {
		opt(p)
	}
	return p
}

// Deploy runs req's build (if its build.Type needs one) and saves the
// resulting desired state. For every build.Type except spec.BuildStatic,
// that means the full image reference the application controller
// converges to on its next reconcile, also what's returned: a freshly
// built one for spec.BuildDockerfile/spec.BuildRailpack, or, for
// spec.BuildImage, req.Service.Build.Image passed straight through with
// no build at all (see deployImage). spec.BuildStatic has no image and
// no container
// for the application controller to converge to at all (see static.go's
// package doc comment): its desired state is a store.StaticSite instead
// of a store.DesiredService, consumed directly by
// internal/reconcile/ingress rather than the application controller, and
// the string this returns is the local directory now being served, not
// an image reference.
//
// progress, if non-nil, receives build progress as it happens; see
// build.ProgressEvent and build.SlogProgress. A static deploy never
// invokes it: there is no build step to report progress on.
func (p *Pipeline) Deploy(ctx context.Context, req Request, progress func(build.ProgressEvent)) (string, error) {
	if err := p.checkSpendGuard(ctx, req); err != nil {
		return "", err
	}
	if err := p.scanSecrets(ctx, req); err != nil {
		return "", err
	}
	if err := p.checkEnvContract(ctx, req); err != nil {
		return "", err
	}
	ctx = build.WithAttempt(ctx, req.AttemptID)
	if r := req.Service.Runtime; r != nil && req.Service.Build.Type != spec.BuildStatic {
		ctx = build.WithPlatform(ctx, r.Platform)
	}
	req.baseline = p.captureBaseline(ctx, req.ServiceName)
	req.applySpecTarget()
	switch req.Service.Build.Type {
	case spec.BuildDockerfile:
		return p.deployBuilt(ctx, req, progress, p.deployDockerfile)
	case spec.BuildStatic:
		// No image, no build.ProgressEvent stream: see static.go's
		// package doc comment for why this is a directory copy plus a
		// store.StaticSite save, not a build.
		return p.deployStatic(ctx, req, progress)
	case spec.BuildCompose:
		// A compose file always declares its own set of services, so it
		// can never resolve to the one image a single-service Deploy call
		// expects back: only DeploySpec's own multi-service fan-out
		// (expandComposeServices, multi.go) can expand it, since expanding
		// means producing N services under one app, not one image under
		// this one.
		return "", fmt.Errorf("deploy: service %q: build.type %q is only supported via a multi-service deploy (POST /api/v1/apps/{name}/deploy-spec), not a single-service one", req.ServiceName, spec.BuildCompose)
	case spec.BuildRailpack:
		return p.deployBuilt(ctx, req, progress, p.deployRailpack)
	case spec.BuildImage:
		// No build.ProgressEvent stream, same reasoning spec.BuildStatic's
		// own case above gives: there is nothing to report progress on,
		// req.Service.Build.Image is already a real, already-pushed image
		// reference.
		return p.deployImage(ctx, req)
	default:
		return "", fmt.Errorf("deploy: service %q: unrecognized build.type %q", req.ServiceName, req.Service.Build.Type)
	}
}

// applySpecTarget lets build.target in app.yaml win over the saved build setting.
func (r *Request) applySpecTarget() {
	if r.Service.Build.Target != "" {
		r.Target = r.Service.Build.Target
	}
}

// deployBuilt claims the image repo before build writes a tag into it.
func (p *Pipeline) deployBuilt(ctx context.Context, req Request, progress func(build.ProgressEvent), deploy func(context.Context, Request, func(build.ProgressEvent)) (string, error)) (string, error) {
	if p.policies == nil {
		return deploy(ctx, req, progress)
	}
	release, err := p.policies.AdmitBuildRepo(ctx, req.ServiceName, req.ImageRepo)
	if err != nil {
		return "", fmt.Errorf("deploy: service %q: %w", req.ServiceName, err)
	}
	image, err := deploy(ctx, req, progress)
	if err != nil {
		release()
	}
	return image, err
}

func (p *Pipeline) deployDockerfile(ctx context.Context, req Request, progress func(build.ProgressEvent)) (string, error) {
	if err := p.validateEnv(ctx, req.ServiceName, req.Service.Env); err != nil {
		return "", fmt.Errorf("deploy: service %q: %w", req.ServiceName, err)
	}

	tag := req.ImageRepo + ":" + req.CommitSHA

	buildRoot, err := resolveBuildRoot(req.SourceDir, req.Service.Build.BaseDirectory)
	if err != nil {
		return "", fmt.Errorf("deploy: service %q: %w", req.ServiceName, err)
	}

	dockerfilePath := ""
	if req.Service.Build.Path != "" {
		dockerfilePath = filepath.Join(buildRoot, req.Service.Build.Path)
		if err := build.EnsureWithin(req.SourceDir, dockerfilePath); err != nil {
			return "", fmt.Errorf("deploy: service %q: build.path %q: %w", req.ServiceName, req.Service.Build.Path, err)
		}
	}

	if dockerfilePath == "" {
		if _, err := os.Stat(filepath.Join(buildRoot, "Dockerfile")); err != nil {
			dockerfilePath = definitionDockerfile(req.SourceDir, buildRoot)
		}
		if note := definitionIgnoredNote(req.SourceDir, buildRoot); note != "" && progress != nil {
			progress(build.ProgressEvent{Step: stepBuildEnv, Log: "warning: " + note, Stream: "stderr"})
		}
	}

	srcReceipt, err := p.prepareSource(req, buildRoot, dockerfilePath, progress)
	if err != nil {
		return "", fmt.Errorf("deploy: service %q: %w", req.ServiceName, err)
	}
	if err := p.checkNextCache(ctx, buildRoot, req); err != nil {
		return "", err
	}
	s3Cache, progress, cacheDone := p.prepareBuildCache(ctx, req.ServiceName, progress)
	dfPath := dockerfilePathOrDefault(buildRoot, dockerfilePath)
	buildArgs := dockerfileBuildArgs(req.Service.Env, req.Service.Build.Args, dfPath, StaticBuildEnvPrefixes())
	if dockerfileArgNames(dfPath)[buildArgGitCommit] {
		buildArgs = withCommitBuildArg(ctx, buildArgs, req.CommitSHA)
	}
	buildArgs = addNextDockerfileArgs(ctx, &req, buildRoot, dfPath, buildArgs, progress)
	if err := req.checkDockerfile(ctx, dfPath, buildArgs); err != nil {
		cacheDone()
		return "", fmt.Errorf("deploy: service %q: %w", req.ServiceName, err)
	}
	emitBrowserSecretWarnings(progress, req.Service.Env)
	emitBuildEnvKeys(progress, "dockerfile", buildArgs, len(req.Service.Env))
	buildReq := build.Request{
		ContextDir:     buildRoot,
		DockerfilePath: dockerfilePath,
		RootDir:        req.SourceDir,
		Tag:            tag,
		BuildArgs:      buildArgs,
		S3Cache:        s3Cache,
		Attest:         p.attest,
		NoCache:        req.NoCache,
		Target:         req.Target,
		Platforms:      req.Platforms,
		CacheID:        railpackCacheID(ctx, req, tag),
	}
	if err := checkPreviewBuildSecrets(req.Preview, req.Service.Build.Secrets); err != nil {
		cacheDone()
		return "", fmt.Errorf("deploy: service %q: %w", req.ServiceName, err)
	}
	progress, err = p.applyBuildSecrets(ctx, req.ServiceName, req.Service.Build.Secrets, &buildReq, progress)
	if err != nil {
		cacheDone()
		return "", fmt.Errorf("deploy: service %q: %w", req.ServiceName, err)
	}
	settings := buildSettingsHash(withPlatforms(req.Platforms, "dockerfile", dfPath, req.Target, sortedPairs(buildArgs), srcReceipt.Hash(), p.platformKey(ctx, req.ServiceName))...)
	if res, ok := p.reusableBuild(ctx, tag, settings, req.NoCache, len(req.Service.Build.Secrets) > 0); ok {
		cacheDone()
		if progress != nil {
			progress(build.ProgressEvent{Step: "builder", Log: "reusing the image built earlier for this commit and build settings", Stream: "stderr"})
		}
		return p.finishDeploy(ctx, req, res)
	}
	buildReq.PullBase = req.pullBase()
	req.baseImages = baseimage.NewCollector()
	res, err := p.builder.Build(ctx, buildReq, req.baseImages.Wrap(progress))
	cacheDone()
	if err != nil {
		return "", buildFailure(req.ServiceName, err)
	}
	p.rememberBuild(ctx, res, settings)

	return p.finishDeploy(ctx, req, res)
}

// deployRailpack mirrors deployDockerfile's shape exactly, substituting
// Railpack's own provider detection for a user-authored Dockerfile: no
// build.Path to resolve, since there is no Dockerfile to point at.
// This needs internal/build's separate BuildRailpack method (a different,
// Definition-based BuildKit solve path) rather than a variant
// build.Request fed through deployDockerfile's existing p.builder.Build
// call.
//
// This slice supports exactly two Railpack providers, node and golang:
// any other provider Railpack itself detects fails loudly here
// with the service name and the detected provider named explicitly, the
// same "fail loudly, not silently" pattern validateEnv already
// establishes for unsupported env resolution, rather than a generic
// build failure that leaves an operator guessing why.
func (p *Pipeline) deployRailpack(ctx context.Context, req Request, progress func(build.ProgressEvent)) (string, error) {
	if err := p.validateEnv(ctx, req.ServiceName, req.Service.Env); err != nil {
		return "", fmt.Errorf("deploy: service %q: %w", req.ServiceName, err)
	}

	tag := req.ImageRepo + ":" + req.CommitSHA

	buildRoot, err := resolveBuildRoot(req.SourceDir, req.Service.Build.BaseDirectory)
	if err != nil {
		return "", fmt.Errorf("deploy: service %q: %w", req.ServiceName, err)
	}

	if err := p.checkNextCache(ctx, buildRoot, req); err != nil {
		return "", err
	}
	if note := build.NextCacheSuggestion(buildRoot, req.Service.Replicas, req.Service.Next.UsesRedisCache()); note != "" && progress != nil {
		progress(build.ProgressEvent{Step: "next.js", Log: note, Stream: "stderr"})
	}
	buildEnv := staticBuildArgs(req.Service.Env, nil, StaticBuildEnvPrefixes())
	req.nextImageCacheMount = nextImageCacheTarget(req, build.DetectNext(buildRoot), build.NextRunsStandalone(buildRoot))
	if id := nextBuildID(buildRoot, deployIDFor(req), req.Service); id != "" {
		buildEnv[nextBuildIDEnvVar] = id
		req.nextBuildID = id
	}
	if id := nextDeploymentID(ctx, buildRoot, deployIDFor(req), req.Service.Env); id != "" {
		buildEnv[nextDeploymentIDEnvVar] = id
		req.nextDeploymentID = id
	}
	emitBrowserSecretWarnings(progress, req.Service.Env)
	emitBuildEnvKeys(progress, "railpack", buildEnv, len(req.Service.Env))
	railpackReq := build.RailpackRequest{
		SourceDir: buildRoot,
		Tag:       tag,
		Env:       buildEnv,
		CacheID:   railpackCacheID(ctx, req, tag),
		Provider:  req.RailpackProvider,
		Platforms: req.Platforms,
		PullBase:  req.pullBase(),
	}
	res, err := p.buildRailpack(ctx, req, railpackReq, progress)
	if err != nil {
		var unsupported *build.UnsupportedProviderError
		if errors.As(err, &unsupported) {
			return "", fmt.Errorf("deploy: service %q: railpack %s", req.ServiceName, unsupported.Detail())
		}
		return "", buildFailure(req.ServiceName, err)
	}

	return p.finishDeploy(ctx, req, res)
}

// buildRailpack vets the images an untrusted railpack.json names before the build reads them.
func (p *Pipeline) buildRailpack(ctx context.Context, req Request, rr build.RailpackRequest, progress func(build.ProgressEvent)) (*build.Result, error) {
	if req.CheckBaseImage != nil {
		images, err := build.RailpackImages(rr)
		if err != nil {
			return nil, err
		}
		if err := req.checkImages(ctx, images); err != nil {
			return nil, err
		}
	}
	return p.builder.BuildRailpack(ctx, rr, progress)
}

// finishDeploy is deployDockerfile and deployRailpack's shared tail: save
// the built image, identified by its local image ID, as desired state.
func (p *Pipeline) finishDeploy(ctx context.Context, req Request, res *build.Result) (string, error) {
	if err := p.vetBuild(ctx, req, res); err != nil {
		return "", err
	}
	desired, err := toDesiredService(req.ServiceName, res.Tag, req.Service)
	if err != nil {
		return "", fmt.Errorf("deploy: service %q: %w", req.ServiceName, err)
	}
	if err := checkVolumeOwners(ctx, p.store, desired); err != nil {
		return "", fmt.Errorf("deploy: service %q: %w", req.ServiceName, err)
	}
	if err := p.keepStored(ctx, req, &desired); err != nil {
		return "", fmt.Errorf("deploy: service %q: %w", req.ServiceName, err)
	}
	applyNextImageCache(&desired, req.ServiceName, req.nextImageCacheMount)
	if req.nextDeploymentID != "" {
		if desired.Env == nil {
			desired.Env = map[string]string{}
		}
		desired.Env[nextDeploymentIDEnvVar] = req.nextDeploymentID
	}
	var prevDesired *store.DesiredService
	if req.Service.Next.UsesRedisCache() {
		prevDesired = p.nextCachePrev(ctx, req.ServiceName)
	}
	applyNextCache(&desired, req, prevDesired)
	p.applyNextCacheCA(ctx, req, &desired)
	markGeneratedEnv(&desired, req, injectDefaultPort(&desired)...)
	p.keepVettedRefs(ctx, &desired)
	resolution := p.buildResolution(ctx, res.Tag, res.ExporterResponse)
	resolution.apply(&desired)
	if err := p.admitDeployPolicy(ctx, req, desired); err != nil {
		return "", fmt.Errorf("deploy: service %q: %w", req.ServiceName, err)
	}
	p.recordLocalBuild(ctx, req.ServiceName, res.Tag, resolution.Digest, res)

	prevID, prevImage := p.previousNextRelease(ctx, req)
	held, err := p.saveDesired(ctx, req, desired)
	if err != nil {
		return "", fmt.Errorf("deploy: service %q: save desired state: %w", req.ServiceName, err)
	}
	if !held {
		p.beginNextGrace(ctx, req, prevID, prevImage)
		p.recordBaseImages(ctx, req, res.Tag)
	}
	p.recordDigest(ctx, req, resolution)
	if !held {
		if err := p.saveLiveConfig(ctx, req); err != nil {
			return "", err
		}
	}

	// A metrics-store hiccup must never fail a deploy that already landed.
	if p.metrics != nil {
		if err := p.metrics.RecordBuildDuration(ctx, req.ServiceName, res.Duration, time.Now()); err != nil {
			p.logger.Warn("deploy: record build duration metric failed",
				slog.String("service", req.ServiceName), slog.String("error", err.Error()))
		}
	}

	return res.Tag, nil
}

// saveLiveConfig writes the per-app blocks that only apply once a release is live.
func (p *Pipeline) saveLiveConfig(ctx context.Context, req Request) error {
	for _, save := range []func(context.Context, Request) error{p.saveLoadBalancer, p.saveUpstreamOptions, p.saveSpendCap, p.saveAutoscale, p.saveCanaryPolicy, p.saveRolloutPolicy, p.saveJobs} {
		if err := save(ctx, req); err != nil {
			return err
		}
	}
	return nil
}

// deployImage handles build.Type == spec.BuildImage: no build, the
// registry reference is resolved to a digest and pinned as desired state.
func (p *Pipeline) deployImage(ctx context.Context, req Request) (string, error) {
	if err := p.validateEnv(ctx, req.ServiceName, req.Service.Env); err != nil {
		return "", fmt.Errorf("deploy: service %q: %w", req.ServiceName, err)
	}

	// A pull adds disk and memory load, so it waits out critical host pressure like a build.
	if err := build.AdmitImagePull(ctx, func(msg string) {
		if p.logger != nil {
			p.logger.Info("deploy: image pull deferred", "service", req.ServiceName, "reason", msg)
		}
	}); err != nil {
		return "", fmt.Errorf("deploy: service %q: image pull deferred by host pressure: %w", req.ServiceName, err)
	}

	desired, err := toDesiredService(req.ServiceName, req.Service.Build.Image, req.Service)
	if err != nil {
		return "", fmt.Errorf("deploy: service %q: %w", req.ServiceName, err)
	}
	if err := checkVolumeOwners(ctx, p.store, desired); err != nil {
		return "", fmt.Errorf("deploy: service %q: %w", req.ServiceName, err)
	}
	if req.Service.Build.RegistryCredential != "" {
		cred, err := p.store.GetRegistryCredentialByName(ctx, req.Service.Build.RegistryCredential)
		if err != nil {
			return "", fmt.Errorf("deploy: service %q: registry credential %q: %w", req.ServiceName, req.Service.Build.RegistryCredential, err)
		}
		desired.RegistryCredentialID = cred.ID
	}
	if err := p.keepStored(ctx, req, &desired); err != nil {
		return "", fmt.Errorf("deploy: service %q: %w", req.ServiceName, err)
	}
	if p.policies != nil {
		if err := p.policies.AdmitRunImage(ctx, req.ServiceName, desired.Image); err != nil {
			return "", fmt.Errorf("deploy: service %q: %w", req.ServiceName, err)
		}
	}
	// Judged as declared, before the tag becomes a digest. What needs the content waits for the second check.
	if err := p.admitDeployPolicy(context.WithValue(ctx, unresolvedImageKey{}, true), req, desired); err != nil {
		return "", fmt.Errorf("deploy: service %q: %w", req.ServiceName, err)
	}
	pullCredentialID, err := p.pullCredentialID(ctx, desired, p.requestProjectID(ctx, req, desired.Name))
	if err != nil {
		return "", fmt.Errorf("deploy: service %q: %w", req.ServiceName, err)
	}
	resolution, err := p.resolveImage(ctx, desired.Image, pullCredentialID, req.RequireFreshImage)
	if err != nil {
		return "", fmt.Errorf("deploy: service %q: %w", req.ServiceName, err)
	}
	resolution.apply(&desired)
	if err := p.checkImageSignature(ctx, req, resolution, pullCredentialID); err != nil {
		return "", err
	}
	// Private registries need a credential the scanner container does not get, so they are skipped.
	if h, ok := p.supplyChain.(ImageSupplyChainHook); ok && desired.RegistryCredentialID == "" {
		if err := p.gated(ctx, req, func() error {
			return h.AfterImage(ctx, req.ServiceName, req.AttemptID, desired.Image)
		}); err != nil {
			return "", err
		}
	}
	// Judged again now that the digest is known and its package list is stored.
	if err := p.admitDeployPolicy(ctx, req, desired); err != nil {
		return "", fmt.Errorf("deploy: service %q: %w", req.ServiceName, err)
	}
	if err := p.scanImageConfig(ctx, req, desired.Image); err != nil {
		return "", err
	}
	p.keepVettedRefs(ctx, &desired)
	p.applyStoredNextCache(ctx, req, &desired)
	held, err := p.saveDesired(ctx, req, desired)
	if err != nil {
		return "", fmt.Errorf("deploy: service %q: save desired state: %w", req.ServiceName, err)
	}
	p.recordDigest(ctx, req, resolution)
	if !held {
		if err := p.saveLiveConfig(ctx, req); err != nil {
			return "", err
		}
	}
	return desired.Image, nil
}

// validateEnv fails loudly rather than silently deploying a container
// missing values it needs.
func (p *Pipeline) validateEnv(ctx context.Context, serviceName string, env map[string]spec.EnvVar) error {
	for name, v := range env {
		if v.From != "" {
			dbName, field, err := parseFromRef(v.From)
			if err != nil {
				return fmt.Errorf("env var %q: %w", name, err)
			}
			if ext, ok := p.store.(externalDatabaseGetter); ok {
				rec, eerr := ext.GetExternalDatabase(ctx, dbName)
				if eerr == nil {
					if !extdb.SupportsField(rec.Engine, field) {
						return fmt.Errorf("env var %q: field %q is not supported for %s databases", name, field, rec.Engine)
					}
					continue
				}
				if !errors.Is(eerr, store.ErrExternalDatabaseNotFound) {
					return fmt.Errorf("env var %q: check external database %q exists: %w", name, dbName, eerr)
				}
			}
			desiredDB, err := p.store.GetDesiredDatabase(ctx, dbName)
			if errors.Is(err, store.ErrDatabaseNotFound) {
				return fmt.Errorf("env var %q references database %q, which does not exist", name, dbName)
			}
			if err != nil {
				return fmt.Errorf("env var %q: check database %q exists: %w", name, dbName, err)
			}
			if !database.SupportsField(desiredDB.Engine, field) {
				return fmt.Errorf("env var %q: field %q is not supported for %s databases", name, field, desiredDB.Engine)
			}
			continue
		}
		if v.Vault != nil {
			if p.vault == nil {
				return fmt.Errorf("env var %q is vault-backed but no vault checker is configured for this deploy pipeline", name)
			}
			configured, err := p.vault.VaultConfigured(ctx)
			if err != nil {
				return fmt.Errorf("env var %q: check vault configuration: %w", name, err)
			}
			if !configured {
				return fmt.Errorf("env var %q references a vault secret, but vault integration is not enabled on this control plane", name)
			}
			continue
		}
		if !v.Secret {
			continue
		}
		if p.secrets == nil {
			return fmt.Errorf("env var %q is a secret but no secret store is configured for this deploy pipeline", name)
		}
		exists, err := p.secrets.Exists(ctx, serviceName, name)
		if err != nil {
			return fmt.Errorf("env var %q: check secret value exists: %w", name, err)
		}
		if !exists && v.Required {
			return fmt.Errorf("env var %q is required but no secret value has been set for it yet", name)
		}
	}
	return nil
}

// buildFailure adds the build: prefix only when the builder error lacks one,
// so the journal never reads "build: build:".
func buildFailure(service string, err error) error {
	if strings.HasPrefix(err.Error(), "build:") {
		return fmt.Errorf("deploy: service %q: %w", service, err)
	}
	return fmt.Errorf("deploy: service %q: build: %w", service, err)
}

// id: 6cdc5f011ebe
