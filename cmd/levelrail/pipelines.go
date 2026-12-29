package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/transport"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/brand"
	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/cleanup"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/frameworks"
	"github.com/glincker/levelrail/internal/gitsshkey"
	"github.com/glincker/levelrail/internal/oidc"
	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/release"
	"github.com/glincker/levelrail/internal/rollbackref"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/sourcecache"
	"github.com/glincker/levelrail/internal/store"
)

const gitSourceTokenKey = "deploy_token"

// defaultPipelineAlertQueue is how many fired alerts may wait to start pipelines.
const defaultPipelineAlertQueue = 64

func envInt(name string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(name)); err == nil && v > 0 {
		return v
	}
	return def
}

func envDuration(name string, def time.Duration) time.Duration {
	if v, err := time.ParseDuration(os.Getenv(name)); err == nil && v > 0 {
		return v
	}
	return def
}

func pipelineServiceLimits(ctx context.Context, rs *runtimesettings.Service) pipeline.ServiceLimits {
	mib := func(key string) int64 { return int64(rs.Limit(ctx, key)) << 20 }
	nano := func(key string) int64 { return int64(rs.Limit(ctx, key)) * 1e6 }
	return pipeline.ServiceLimits{
		MaxPerJob:      rs.Limit(ctx, runtimesettings.KeyPipelineServiceMaxPerJob),
		MemoryBytes:    mib(runtimesettings.KeyPipelineServiceMemory),
		MaxMemoryBytes: mib(runtimesettings.KeyPipelineServiceMaxMemory),
		NanoCPUs:       nano(runtimesettings.KeyPipelineServiceCPU),
		MaxNanoCPUs:    nano(runtimesettings.KeyPipelineServiceMaxCPU),
		PidsLimit:      int64(rs.Limit(ctx, runtimesettings.KeyPipelineServicePids)),
	}
}

// pipelineInstanceID returns "" on error, which only keeps leftovers of pruned runs in place.
func pipelineInstanceID(ctx context.Context, db *store.DB, logger *slog.Logger) string {
	id, err := db.GetOrCreateInstanceID(ctx)
	if err != nil {
		logger.Warn("pipeline: read instance id failed", slog.String("error", err.Error()))
	}
	return id
}

// startPipelines builds the pipeline engine and scheduler, attaches them to
// the API router and git webhook path, and runs both until ctx is done.
func startPipelines(ctx context.Context, logger *slog.Logger, b *brand.Brand, db *store.DB, secretsManager *secrets.Manager, client *docker.Client,
	registry *agent.Registry, placer pipeline.Placer, builder *deploy.Pipeline, nudger *reconcile.Engine, dispatcher *alerting.DeployDispatcher, apiRouter *api.Router, agentDataDir string) *pipeline.Engine {
	acts := &pipelineActions{db: db, builder: builder, nudger: nudger, notifier: dispatcher, secrets: secretsManager, logger: logger, resolver: client, appToken: apiRouter.GitSourceCloneToken, settings: runtimesettings.New(db, nil), approvalSettings: apiRouter.RuntimeSettings(), pullRequestImageCheck: apiRouter.PullRequestImageCheck(), runImageCheck: apiRouter.AdmitRunImage, emitEvent: apiRouter.EmitEvent}
	instanceID := pipelineInstanceID(ctx, db, logger)
	cfg := pipeline.Config{
		Store:                db,
		ProjectEnv:           db,
		Actions:              acts,
		Ops:                  apiRouter,
		Source:               acts,
		EnvironmentProtected: pipelineEnvironmentProtected(db, apiRouter.RuntimeSettings()),
		Placer:               placer,
		QueueOrder:           pipelineQueueOrder(db),
		NodePool:             pipelinePoolCheck(db),
		ForkOnControlPlane: func(ctx context.Context) bool {
			return acts.settings.Bool(ctx, runtimesettings.KeyPipelineForkControlPlane)
		},
		IsLocalNode: func(nodeID string) bool {
			return nodeID == readLocalNodeID(agentDataDir)
		},
		CacheVolumeLimit: func(ctx context.Context) int64 {
			return int64(acts.settings.Int(ctx, runtimesettings.KeyPipelineCacheVolumeMaxMB)) << 20
		},
		RestrictedPidsLimit: func(ctx context.Context) int64 {
			return int64(acts.settings.Int(ctx, runtimesettings.KeyPipelineRestrictedPids))
		},
		TestReportLimits: func(ctx context.Context) pipeline.TestReportLimits {
			return pipeline.TestReportLimits{
				MaxBytes:    int64(acts.settings.Limit(ctx, runtimesettings.KeyPipelineReportMaxBytes)),
				MaxFiles:    acts.settings.Limit(ctx, runtimesettings.KeyPipelineReportMaxFiles),
				MaxCases:    acts.settings.Limit(ctx, runtimesettings.KeyPipelineReportMaxCases),
				MaxFailures: acts.settings.Limit(ctx, runtimesettings.KeyPipelineReportMaxFailures),
				History: store.PipelineTestHistoryLimits{
					MaxCases:     acts.settings.Limit(ctx, runtimesettings.KeyPipelineTestHistoryMaxCases),
					KeepRuns:     acts.settings.Limit(ctx, runtimesettings.KeyPipelineTestHistoryKeepRuns),
					MaxRows:      acts.settings.Limit(ctx, runtimesettings.KeyPipelineTestHistoryMaxRows),
					MaxTotalRows: acts.settings.Limit(ctx, runtimesettings.KeyPipelineTestHistoryMaxTotalRows),
				},
			}
		},
		Services:     client,
		NodeServices: pipelineNodeServices(registry, instanceID),
		ServiceNodes: connectedNodes(db, registry),
		ServiceHealthTimeout: func(ctx context.Context) time.Duration {
			return acts.settings.Duration(ctx, runtimesettings.KeyPipelineServiceHealthTimeout)
		},
		ServiceReapTimeout: func(ctx context.Context) time.Duration {
			return acts.settings.Duration(ctx, runtimesettings.KeyPipelineServiceReapTimeout)
		},
		MaxParallel: func(ctx context.Context) int {
			return acts.settings.Limit(ctx, runtimesettings.KeyPipelineMaxParallel)
		},
		MaxChainDepth: func(ctx context.Context) int {
			return acts.settings.Limit(ctx, runtimesettings.KeyPipelineMaxChainDepth)
		},
		AlertCooldown: func(ctx context.Context) time.Duration {
			return acts.settings.Duration(ctx, runtimesettings.KeyPipelineAlertCooldown)
		},
		ServiceLimits: func(ctx context.Context) pipeline.ServiceLimits {
			return pipelineServiceLimits(ctx, acts.settings)
		},
		InstanceID: instanceID,
		RunEnv:     apiRouter.PipelineRunEnv,
		Logger:     logger,
		NamePrefix: b.ShortName,
		Runtime: func(nodeID string) (pipeline.Runtime, error) {
			rt, err := resolveNodeTransport(client, registry, nodeID)
			if err != nil {
				return nil, fmt.Errorf("resolve node %q: %w", nodeID, err)
			}
			return archiveNode{Runtime: rt}, nil
		},
		GitImage:        os.Getenv("APP_PIPELINE_GIT_IMAGE"),
		MaxParallelJobs: envInt("APP_PIPELINE_MAX_PARALLEL_JOBS", 0),
		MaxLogLines:     envInt("APP_PIPELINE_MAX_LOG_LINES", 0),
		StepTimeout:     envDuration("APP_PIPELINE_STEP_TIMEOUT", 0),
		JobTimeout:      envDuration("APP_PIPELINE_JOB_TIMEOUT", 0),
		FinallyLimit: func(ctx context.Context) time.Duration {
			return acts.settings.Duration(ctx, runtimesettings.KeyPipelineFinallyTimeout)
		},
		ApprovalTimeout: envDuration("APP_PIPELINE_APPROVAL_TIMEOUT", 0),
		KeepRuns:        envInt("APP_PIPELINE_KEEP_RUNS", 0),
		MaxInputBytes:   envInt("APP_PIPELINE_INPUT_MAX_BYTES", 0),
		Reporter:        apiRouter.PipelineStatusReporter(),
		Progress:        apiRouter.PipelineProgress(),
		ReportTimeout:   envDuration("APP_GIT_STATUS_TIMEOUT", 0),
	}
	apiRouter.SetForgeDeployments(db)
	oidcRequestAddr := ""
	if secretsManager != nil {
		cfg.Secrets = secretsManager
		oidcRequestAddr = wireOIDC(ctx, &cfg, apiRouter, secretsManager, client, runtimesettings.New(db, nil), logger)
	}
	artifacts := newPipelineArtifactStore(logger)
	cfg.Artifacts = artifacts
	var stepCache *pipeline.DiskStepCache
	if stepCache = newPipelineStepCache(logger); stepCache != nil {
		cfg.StepCache = stepCache
		cfg.StepCacheLimits = pipelineStepCacheLimits(runtimesettings.New(db, nil))
	}
	engine := pipeline.New(cfg)
	apiRouter.SetPipelines(db, engine)
	apiRouter.SetPipelineCacheVolumes(engine)
	if stepCache != nil {
		apiRouter.SetPipelineStepCache(stepCache)
	}
	if artifacts != nil {
		apiRouter.SetPipelineArtifactFiles(artifacts)
		apiRouter.SetPipelineArtifactPreviewLimits(int64(envInt("APP_PIPELINE_ARTIFACT_PREVIEW_MAX_BYTES", 0)), envInt("APP_PIPELINE_ARTIFACT_PREVIEW_MAX_FILES", 0))
		apiRouter.SetArtifactRetention(db)
		cleanup.Default.Register(cleanup.PipelineArtifactTarget(artifactRetention{db: db, files: artifacts}, apiRouter.RuntimeSettings()))
	}
	apiRouter.SetPipelineWebhookLimits(int64(envInt("APP_PIPELINE_WEBHOOK_MAX_BODY", 0)), envInt("APP_PIPELINE_WEBHOOK_DELIVERIES_KEEP", 0))
	apiRouter.SetPipelineEvents(engine)
	apiRouter.SetPipelineSync(pipeline.NewSyncer(pipeline.SyncConfig{
		Store: db, Source: acts, Fetcher: pipeline.GitFetcher{}, BrandName: b.ShortName, Logger: logger,
	}), db)
	if oidcRequestAddr != "" {
		go serveOIDCTokenRequests(ctx, oidcRequestAddr, engine, logger)
	}

	go func() {
		if err := engine.Run(ctx, envDuration("APP_PIPELINE_TICK_INTERVAL", 2*time.Second), envDuration("APP_PIPELINE_IDLE_INTERVAL", time.Minute)); err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("pipeline engine stopped", slog.String("error", err.Error()))
		}
	}()
	scheduler := pipeline.NewScheduler(engine)
	go func() {
		if err := scheduler.Run(ctx, envDuration("APP_PIPELINE_SCHEDULER_INTERVAL", 30*time.Second)); err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("pipeline scheduler stopped", slog.String("error", err.Error()))
		}
	}()
	return engine
}

// startPipelinesOnAlert hands each newly firing rule to the pipeline engine.
// The project is only trusted when the target app exists.
func startPipelinesOnAlert(db *store.DB, engine *pipeline.Engine, logger *slog.Logger) func(context.Context, alerting.Rule) {
	return func(ctx context.Context, r alerting.Rule) {
		fired := pipeline.FiredAlert{RuleID: r.ID, Rule: r.Name, Severity: r.Severity,
			Platform: r.ResourceID == alerting.DefaultRuleResource || strings.HasPrefix(r.ResourceID, "node:")}
		if r.LastValue != nil {
			fired.Value = strconv.FormatFloat(*r.LastValue, 'f', -1, 64)
		}
		if r.FiringSince != nil {
			fired.FiredAt = r.FiringSince.UTC().Format(time.RFC3339)
		}
		app := r.App()
		if host, ok := strings.CutPrefix(app, "domain:"); ok {
			owner, _, err := db.DomainAppOwnerOf(ctx, host)
			if err != nil {
				logger.Warn("alert domain owner lookup failed", slog.String("rule_id", r.ID), slog.String("error", err.Error()))
			}
			app = owner
		}
		if app != "" && !alerting.IsDatabaseKind(r.Kind) && !alerting.IsDatabaseHealthKind(r.Kind) {
			svc, err := db.GetDesiredService(ctx, app)
			switch {
			case err != nil:
				logger.Debug("alert target is not an app", slog.String("rule_id", r.ID), slog.String("error", err.Error()))
			case svc != nil:
				fired.App, fired.ProjectID = app, svc.ProjectID
			}
		}
		engine.AlertFired(ctx, fired)
	}
}

// pipelineActions adapts the existing build, deploy, and alerting code to the
// pipeline engine's Actions and Source interfaces.
type pipelineActions struct {
	db       *store.DB
	builder  *deploy.Pipeline
	nudger   deploy.ReconcileNudger
	notifier *alerting.DeployDispatcher
	secrets  *secrets.Manager
	logger   *slog.Logger
	resolver docker.ImageResolver
	// appToken resolves a clone credential from the connected GitHub App
	// when the app has no stored deploy token, so a private repo connected
	// through the app syncs and builds without a separate PAT.
	appToken func(ctx context.Context, app, repoURL string) string
	settings *runtimesettings.Service // nil serves env then default
	// approvalSettings is the API router's service, so a changed approval list applies at once.
	approvalSettings *runtimesettings.Service
	// pullRequestImageCheck vets the base images of pull request builds. Nil refuses those builds.
	pullRequestImageCheck func(ctx context.Context, image string) error
	// runImageCheck refuses a deploy step image this server built for another app. Nil refuses the step.
	runImageCheck func(ctx context.Context, app, image string) error
	// emitEvent feeds event webhooks. Nil sends nothing.
	emitEvent func(eventType string, data map[string]any)
}

// releaseAuditor writes the audit row and also sends the move to event webhooks.
func (a *pipelineActions) releaseAuditor() release.Auditor {
	audit := release.AuditorFor(a.db, a.logger)
	return func(ctx context.Context, actor, action, detail string) {
		audit(ctx, actor, action, detail)
		if a.emitEvent != nil {
			a.emitEvent(action, map[string]any{"actor_type": "system", "actor_name": actor, "detail": detail})
		}
	}
}

func (a *pipelineActions) RepoInfo(ctx context.Context, app string) (string, string, error) {
	gs, err := a.db.GetGitSource(ctx, app)
	if errors.Is(err, store.ErrGitSourceNotFound) {
		return "", "", pipeline.ErrNoRepo
	}
	if err != nil {
		return "", "", fmt.Errorf("load git source: %w", err)
	}
	token := ""
	if a.secrets != nil {
		key := store.GitSourceSecretsKey(app)
		if ok, err := a.secrets.Exists(ctx, key, gitSourceTokenKey); err == nil && ok {
			if token, err = a.secrets.Resolve(ctx, key, gitSourceTokenKey); err != nil {
				return "", "", fmt.Errorf("resolve deploy token: %w", err)
			}
		}
	}
	if token == "" && a.appToken != nil {
		token = a.appToken(ctx, app, gs.RepoURL)
	}
	return gs.RepoURL, token, nil
}

func (a *pipelineActions) Build(ctx context.Context, req pipeline.BuildRequest, log func(string)) (string, error) {
	if a.builder == nil {
		return "", errors.New("the builder is not configured on this control plane")
	}
	var check func(context.Context, string) error
	if req.PullRequest {
		if check = a.pullRequestImageCheck; check == nil {
			return "", errors.New("pull request builds need the base image check, which is not configured")
		}
	}
	url, token, err := a.RepoInfo(ctx, req.App)
	if err != nil {
		return "", fmt.Errorf("build needs a connected repository: %w", err)
	}
	auth, err := a.cloneAuth(ctx, req.App, url, token)
	if err != nil {
		return "", err
	}
	log("cloning " + url)
	dir, cleanup, err := cloneForBuild(ctx, url, auth, req.Ref, req.SHA, log)
	if err != nil {
		return "", err
	}
	defer cleanup()
	// Before BuildOnly, so its base image check reads the Dockerfile that is really built.
	if req.AddFiles != nil {
		if err := req.AddFiles(ctx, dir); err != nil {
			return "", err
		}
		// The copied files can bring links of their own.
		if err := dropBuildLinks(dir, log); err != nil {
			return "", err
		}
	}
	tag, err := a.builder.BuildOnly(ctx, deploy.BuildOnlyRequest{
		App: req.App, Type: req.Type, SourceDir: dir, BaseDirectory: req.Context, Dockerfile: req.Dockerfile, Tag: req.Image + ":" + req.Tag,
		CheckBaseImage: check, PullBase: req.PullRequest,
	}, func(ev build.ProgressEvent) {
		if ev.Log != "" {
			log(strings.TrimRight(ev.Log, "\n"))
		}
	})
	if err != nil {
		return "", err
	}
	return tag, nil
}

// RepoAuth returns the app's ssh deploy key for an ssh URL and nil otherwise,
// so pipeline fetches never use the control plane's own ssh identity.
func (a *pipelineActions) RepoAuth(ctx context.Context, app, repoURL string) (transport.AuthMethod, error) {
	if !gitsshkey.IsSSHURL(repoURL) {
		return nil, nil
	}
	if a.secrets == nil {
		return nil, sourcecache.ErrSSHAuthRequired
	}
	auth, err := gitsshkey.DeployKeyAuth(ctx, a.secrets, store.GitSourceSecretsKey(app))
	if errors.Is(err, gitsshkey.ErrAuthRequired) {
		return nil, sourcecache.ErrSSHAuthRequired
	}
	return auth, err
}

func (a *pipelineActions) cloneAuth(ctx context.Context, app, repoURL, token string) (transport.AuthMethod, error) {
	auth, err := a.RepoAuth(ctx, app, repoURL)
	if err != nil || auth != nil {
		return auth, err
	}
	return sourcecache.RemoteAuth(ctx, repoURL, token)
}

func dropBuildLinks(dir string, log func(string)) error {
	dropped, err := frameworks.DropEscapingSymlinks(dir)
	if err != nil {
		return fmt.Errorf("prepare build source: %w", err)
	}
	if note := frameworks.DroppedLinksNote(dropped); note != "" {
		log(note)
	}
	return nil
}

func cloneForBuild(ctx context.Context, url string, auth transport.AuthMethod, ref, sha string, log func(string)) (string, func(), error) {
	if auth == nil && gitsshkey.IsSSHURL(url) {
		return "", nil, sourcecache.ErrSSHAuthRequired
	}
	dir, err := os.MkdirTemp("", "pipeline-build-*")
	if err != nil {
		return "", nil, fmt.Errorf("create build dir: %w", err)
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	opts := &git.CloneOptions{URL: url, Auth: auth}
	if sha == "" && strings.HasPrefix(ref, "refs/heads/") {
		opts.ReferenceName = plumbing.ReferenceName(ref)
		opts.SingleBranch = true
		opts.Depth = 1
	}
	repo, err := git.PlainCloneContext(ctx, dir, false, opts)
	if err != nil {
		cleanup()
		return "", nil, fmt.Errorf("clone %q: %w", url, err)
	}
	if sha != "" {
		wt, err := repo.Worktree()
		if err == nil {
			err = wt.Checkout(&git.CheckoutOptions{Hash: plumbing.NewHash(sha)})
		}
		if err != nil {
			cleanup()
			return "", nil, fmt.Errorf("checkout %s: %w", sha, err)
		}
	}
	if err := dropBuildLinks(dir, log); err != nil {
		cleanup()
		return "", nil, err
	}
	return dir, cleanup, nil
}

func (a *pipelineActions) protectedCheck(ctx context.Context, svc *store.DesiredService) error {
	if why := deploy.AppLockReason(ctx, a.db, svc.Name); why != "" {
		return fmt.Errorf("cannot deploy to %q: %s", svc.Name, why)
	}
	if svc.EnvironmentID == "" {
		return nil
	}
	env, err := a.db.GetEnvironment(ctx, svc.EnvironmentID)
	if errors.Is(err, store.ErrEnvironmentNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("load environment: %w", err)
	}
	held, err := api.DeployNeedsApproval(ctx, a.approvalSettings, env)
	if err != nil {
		return err
	}
	if held && !env.Protected {
		return fmt.Errorf("deploys to service %q in environment %q need approval; pipelines cannot deploy there", svc.Name, env.Name)
	}
	if held {
		return fmt.Errorf("service %q is in protected environment %q; pipelines cannot deploy to protected environments", svc.Name, env.Name)
	}
	return nil
}

// gated runs the protected-environment and freeze checks push repeats and
// reports a freeze, so a binding is never retargeted for a deploy that is
// refused or held.
func (a *pipelineActions) gated(ctx context.Context, service string) (bool, error) {
	svc, err := a.db.GetDesiredService(ctx, service)
	if err != nil {
		return false, fmt.Errorf("load service %q: %w", service, err)
	}
	if err := a.protectedCheck(ctx, svc); err != nil {
		return false, err
	}
	status, err := deploy.CheckFreeze(ctx, a.db, service, time.Now())
	if err != nil {
		return false, err
	}
	return status.Frozen, nil
}

func (a *pipelineActions) push(ctx context.Context, service, image, strategy string, log func(string), prep ...func(store.DesiredService) store.DesiredService) (store.DesiredService, error) {
	svc, err := a.db.GetDesiredService(ctx, service)
	if err != nil {
		return store.DesiredService{}, fmt.Errorf("load service %q: %w", service, err)
	}
	if svc.BuildOnly() {
		return store.DesiredService{}, fmt.Errorf("deploy to %q: %w", service, store.ErrBuildOnly)
	}
	if err := a.protectedCheck(ctx, svc); err != nil {
		return store.DesiredService{}, err
	}
	if strategy != "" {
		switch strategy {
		case "rolling", "recreate", "blue-green":
			svc.Strategy = strategy
		default:
			return store.DesiredService{}, fmt.Errorf("unknown strategy %q", strategy)
		}
	}
	status, err := deploy.CheckFreeze(ctx, a.db, service, time.Now())
	if err != nil {
		return store.DesiredService{}, err
	}
	if status.Frozen {
		id, err := deploy.HoldDeploy(ctx, a.db, service, image, store.DeployAttemptSourceImage, deploy.HeldRequest{Kind: deploy.HeldKindImage, Image: image}, status)
		if err != nil {
			return store.DesiredService{}, err
		}
		log(fmt.Sprintf("%s is frozen, deploy %s held until the window ends", service, id))
		return store.DesiredService{}, &deploy.FrozenError{Status: status}
	}
	log(fmt.Sprintf("deploying %s to %s", service, image))
	for _, p := range prep {
		*svc = p(*svc)
	}
	return deploy.ImageTrigger{
		Store: a.db, Nudger: a.nudger, Resolver: a.resolver, Ordered: a.db, Sequencer: a.db,
		Logger: a.logger, Source: store.DeployAttemptSourceImage, Automatic: true, Locks: a.db,
	}.Deploy(ctx, *svc, image)
}

func (a *pipelineActions) Deploy(ctx context.Context, req pipeline.DeployRequest, log func(string)) error {
	if a.runImageCheck == nil {
		return errors.New("deploy steps need the image check, which is not configured")
	}
	if err := a.runImageCheck(ctx, req.Service, req.Image); err != nil {
		return fmt.Errorf("deploy to %q: %w", req.Service, err)
	}
	updated, err := a.push(ctx, req.Service, req.Image, req.Strategy, log)
	if err != nil {
		return err
	}
	return a.waitReady(ctx, req.Service, updated.Image, req.Wait, log)
}

func (a *pipelineActions) waitReady(ctx context.Context, service, image string, wait time.Duration, log func(string)) error {
	deadline := time.Now().Add(wait)
	consecutive := 0
	last := "no status yet"
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(3 * time.Second):
		}
		conds, err := a.db.GetConditions(ctx, "application/"+service)
		if err != nil {
			return fmt.Errorf("read status: %w", err)
		}
		ready := len(conds) > 0
		for _, c := range conds {
			if c.Status == reconcile.ConditionFalse {
				ready = false
				last = c.Type + ": " + c.Reason
			}
		}
		svc, err := a.db.GetDesiredService(ctx, service)
		if err != nil || svc.Image != image {
			return fmt.Errorf("desired image changed while waiting (superseded by another deploy)")
		}
		if ready {
			consecutive++
		} else {
			consecutive = 0
		}
		if consecutive >= 2 {
			log(service + " is ready")
			return nil
		}
	}
	return fmt.Errorf("timed out after %s waiting for %s to become ready (last: %s)", wait, service, last)
}

func (a *pipelineActions) Promote(ctx context.Context, from, to string, log func(string)) (string, error) {
	src, err := a.db.GetDesiredService(ctx, from)
	if err != nil {
		return "", fmt.Errorf("load source service %q: %w", from, err)
	}
	if err := a.promoteSoakGate(ctx, from); err != nil {
		return "", err
	}
	image, undo, err := a.bindingPromote(ctx, src, to)
	if err != nil {
		return "", err
	}
	if _, err := a.push(ctx, to, image, "", log); err != nil {
		undo()
		return "", err
	}
	return image, nil
}

// promoteSoakGate applies the same minimum healthy time as the API promote;
// a pipeline step has no override.
func (a *pipelineActions) promoteSoakGate(ctx context.Context, from string) error {
	required := api.PromoteSoakRequired(ctx, a.settings)
	if required < time.Second {
		return nil
	}
	s, err := api.EvaluatePromoteSoak(ctx, a.db, from, required, time.Now())
	if err != nil {
		return fmt.Errorf("check promotion soak: %w", err)
	}
	if s.RemainingSeconds > 0 {
		return errors.New(s.Message(from))
	}
	return nil
}

// bindingPromote swaps the tag for the source's digest pinned release ref and
// retargets the target binding, only when bindings are authoritative; off and
// shadow return src.Image untouched.
func (a *pipelineActions) bindingPromote(ctx context.Context, src *store.DesiredService, to string) (string, func(), error) {
	noop := func() {}
	if !release.ModeFromEnv().Authoritative() {
		return src.Image, noop, nil
	}
	rel := release.PromotionRelease(ctx, a.db, src.Name, a.logger)
	if rel == nil {
		return src.Image, noop, nil
	}
	frozen, err := a.gated(ctx, to)
	if err != nil {
		return "", noop, err
	}
	if frozen {
		// A held deploy keeps the tag; the binding moves only for a deploy that runs.
		return src.Image, noop, nil
	}
	target, err := a.db.GetDesiredService(ctx, to)
	if err != nil {
		return "", noop, fmt.Errorf("load service %q: %w", to, err)
	}
	undo, err := release.Retarget(ctx, a.db, a.releaseAuditor(), a.logger, *target, rel.ID, release.ReasonPromote, "pipeline", "")
	if err != nil {
		return "", noop, err
	}
	return rel.ImageRef, undo, nil
}

func (a *pipelineActions) Rollback(ctx context.Context, service string, log func(string)) (string, error) {
	svc, err := a.db.GetDesiredService(ctx, service)
	if err != nil {
		return "", fmt.Errorf("load service %q: %w", service, err)
	}
	attempts, err := a.db.ListDeployAttempts(ctx, service)
	if err != nil {
		return "", fmt.Errorf("list deploy history: %w", err)
	}
	image, ok := deploy.PreviousKnownGoodImage(attempts, svc.Image)
	if !ok {
		return "", fmt.Errorf("no previous successful deploy of %q to roll back to", service)
	}
	var attempt store.DeployAttempt
	// Verify the digest like the API rollback does, so a moved or collected tag fails here.
	for _, t := range attempts {
		if t.Status != store.DeployAttemptStatusSucceeded || t.Image != image {
			continue
		}
		pin, _ := a.db.GetRollbackPin(ctx, service, t.ID)
		inspector, _ := a.resolver.(docker.ImageInspector)
		ref, status, msg := rollbackref.Resolve(ctx, inspector, a.logger, t, pin)
		if status != 0 {
			return "", fmt.Errorf("rollback %s: %s", service, msg)
		}
		image = ref
		attempt = t
		break
	}
	undo := func() {}
	if release.ModeFromEnv().Authoritative() {
		id := release.RollbackReleaseID(ctx, a.db, attempt)
		frozen, gerr := a.gated(ctx, service)
		if gerr != nil {
			return "", gerr
		}
		if id != "" && !frozen {
			var err error
			if undo, err = release.Retarget(ctx, a.db, a.releaseAuditor(), a.logger, *svc, id, release.ReasonRollback, "pipeline", ""); err != nil {
				return "", err
			}
		}
	}
	withProcesses := func(s store.DesiredService) store.DesiredService {
		return deploy.RollbackProcesses(s, attempts, attempt.ID, image)
	}
	if _, err := a.push(ctx, service, image, "", log, withProcesses); err != nil {
		undo()
		return "", err
	}
	return image, nil
}

// Leaves OIDC unconfigured without a reachable issuer: a token minted with none would mislead operators.
// The runtime token endpoint is likewise unavailable then, so jobs fail clearly instead of getting a dead URL.
func wireOIDC(ctx context.Context, cfg *pipeline.Config, apiRouter *api.Router, secretsManager *secrets.Manager, client *docker.Client, settings *runtimesettings.Service, logger *slog.Logger) string {
	issuerURL := oidcIssuerURL()
	if issuerURL == "" {
		return ""
	}
	mgr, err := oidc.NewManager(oidc.Config{
		KeyStore:       secretsManager,
		IssuerURL:      issuerURL,
		TTL:            envDuration("APP_OIDC_TOKEN_TTL", 0),
		KeyRetireGrace: envDuration("APP_OIDC_KEY_RETIRE_GRACE", 0),
		MaxTTL:         envDuration("APP_OIDC_MAX_TOKEN_TTL", 0),
	})
	if err != nil {
		logger.Warn("pipeline: oidc not configured", slog.String("error", err.Error()))
		return ""
	}
	cfg.OIDCIssuer = func(ctx context.Context, req pipeline.OIDCTokenRequest) (string, error) {
		return mgr.IssueToken(ctx, oidc.TokenRequest{
			Audience: req.Audience, Subject: req.Subject, Repo: req.Repo, Ref: req.Ref, PipelineID: req.PipelineID,
		})
	}
	workloadIdentityIssuer.Set(mgr)
	apiRouter.SetOIDCManager(mgr, issuerURL, oidcJWKSRateLimit())
	apiRouter.SetOIDCRotator(mgr)

	bctx, bcancel := context.WithTimeout(ctx, bootDockerCallTimeout)
	gateway, err := client.BridgeGatewayIP(bctx)
	bcancel()
	if err != nil {
		logger.Warn("pipeline: oidc runtime token request endpoint not configured, jobs listing oidc.audiences will fail clearly instead of getting an unreachable URL",
			slog.String("error", err.Error()))
		return ""
	}
	addr := net.JoinHostPort(gateway, strconv.Itoa(oidcTokenRequestPort(ctx, settings)))
	cfg.OIDCRequestURL = "http://" + addr + "/oidc/token" // NOSONAR: addr is the Docker bridge gateway IP, reachable only from job containers on that internal network, never a real network HTTPS gap
	return addr
}

// Listens on the Docker bridge gateway only, so job containers can reach it and nothing else.
const defaultOIDCTokenRequestPort = 9095

// The port is the pipelines.oidc_listen_port setting; the older APP_OIDC_TOKEN_REQUEST_PORT still seeds it.
func oidcTokenRequestPort(ctx context.Context, settings *runtimesettings.Service) int {
	port := settings.Int(ctx, runtimesettings.KeyPipelinesOIDCListenPort)
	if port == defaultOIDCTokenRequestPort {
		if v, err := strconv.Atoi(os.Getenv("APP_OIDC_TOKEN_REQUEST_PORT")); err == nil && v > 0 && v <= 65535 {
			return v
		}
	}
	return port
}

// The job's bearer token scopes its audiences; the gateway address only keeps the endpoint off external interfaces.
func serveOIDCTokenRequests(ctx context.Context, addr string, engine *pipeline.Engine, logger *slog.Logger) {
	mux := http.NewServeMux()
	mux.Handle("/oidc/token", engine.OIDCTokenRequestHandler())
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	ln, err := listenWhenAssigned(ctx, addr, envDurationOrDefault(logger, envOIDCListenRetry, defaultOIDCListenRetry), localInterfacePrefixes, logger)
	if errors.Is(err, syscall.EADDRINUSE) {
		// A second control plane on the same host shares the bridge gateway; this one runs without job OIDC token requests.
		logger.Warn("pipeline: oidc listener port already in use, job OIDC token requests are off for this instance; set another port with the pipelines.oidc_listen_port setting", slog.String("addr", addr), slog.String("setting", runtimesettings.KeyPipelinesOIDCListenPort))
		return
	}
	if err != nil {
		logger.Error("pipeline: oidc token request server stopped", slog.String("error", err.Error()))
		return
	}
	if ln == nil {
		return
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Error("pipeline: oidc token request server stopped", slog.String("error", err.Error()))
	}
}

// Returns 0 when unset or invalid so api applies its default.
func oidcJWKSRateLimit() int {
	if v, err := strconv.Atoi(os.Getenv("APP_OIDC_JWKS_RATE_LIMIT_PER_MINUTE")); err == nil && v > 0 {
		return v
	}
	return 0
}

// Order: APP_OIDC_ISSUER_URL, then APP_DASHBOARD_URL, then the public host over HTTPS. Empty means no issuer.
func oidcIssuerURL() string {
	if v := strings.TrimRight(strings.TrimSpace(os.Getenv("APP_OIDC_ISSUER_URL")), "/"); v != "" {
		return v
	}
	if v := strings.TrimRight(strings.TrimSpace(os.Getenv("APP_DASHBOARD_URL")), "/"); v != "" {
		return v
	}
	if host := publicHost(); host != "" {
		return "https://" + host
	}
	return ""
}

func (a *pipelineActions) Notify(ctx context.Context, app string, succeeded bool, message string) error {
	if a.notifier == nil {
		return errors.New("notifications are not configured on this control plane")
	}
	ev := alerting.DeployOutcome{AppName: app, Image: "pipeline: " + message, Succeeded: succeeded}
	if !succeeded {
		ev.Error = message
	}
	a.notifier.Dispatch(ctx, "service:"+app, ev)
	return nil
}

const (
	defaultPipelineArtifactMaxBytes    = 256 << 20
	defaultPipelineArtifactMaxRunBytes = 1 << 30
	defaultPipelineArtifactMaxUnpacked = 1 << 30
	defaultPipelineArtifactMaxEntries  = 100000
	defaultPipelineArtifactRetention   = 7 * 24 * time.Hour
	pipelineArtifactSubdir             = "pipeline-artifacts"
)

// newPipelineArtifactStore opens the on-disk artifact store. A failure is
// logged and returns nil: jobs that declare artifacts then fail with a
// clear error, while every other pipeline keeps working.
func newPipelineArtifactStore(logger *slog.Logger) *pipeline.ArtifactStore {
	dir := os.Getenv("APP_PIPELINE_ARTIFACT_DIR")
	if dir == "" {
		dir = filepath.Join(dataDirFromEnv(), pipelineArtifactSubdir)
	}
	s, err := pipeline.NewArtifactStore(dir, pipeline.ArtifactLimits{
		MaxBytes:         int64(envInt("APP_PIPELINE_ARTIFACT_MAX_BYTES", defaultPipelineArtifactMaxBytes)),
		MaxRunBytes:      int64(envInt("APP_PIPELINE_ARTIFACT_MAX_RUN_BYTES", defaultPipelineArtifactMaxRunBytes)),
		MaxUnpackedBytes: int64(envInt("APP_PIPELINE_ARTIFACT_MAX_UNPACKED_BYTES", defaultPipelineArtifactMaxUnpacked)),
		MaxEntries:       envInt("APP_PIPELINE_ARTIFACT_MAX_ENTRIES", defaultPipelineArtifactMaxEntries),
		Retention:        envDuration("APP_PIPELINE_ARTIFACT_RETENTION", defaultPipelineArtifactRetention),
	})
	if err != nil {
		logger.Error("pipeline artifact storage unavailable", slog.String("dir", dir), slog.String("error", err.Error()))
		return nil
	}
	return s
}

// archiveNode gives a node runtime the tar copy methods pipeline.Runtime
// requires; a runtime without them fails the artifact step with a clear error.
type archiveNode struct{ docker.Runtime }

func (n archiveNode) CopyFromContainer(ctx context.Context, containerID, path string, maxBytes int64) (io.ReadCloser, docker.PathStat, error) {
	ar, ok := n.Runtime.(docker.ArchiveRuntime)
	if !ok {
		return nil, docker.PathStat{}, docker.ErrArchiveUnsupported
	}
	return ar.CopyFromContainer(ctx, containerID, path, maxBytes)
}

func (n archiveNode) CopyToContainer(ctx context.Context, containerID, dir string, content io.Reader, maxBytes int64) error {
	ar, ok := n.Runtime.(docker.ArchiveRuntime)
	if !ok {
		return docker.ErrArchiveUnsupported
	}
	return ar.CopyToContainer(ctx, containerID, dir, content, maxBytes)
}

// ListVolumesByPrefix and RemoveVolume pass through so the job cache cap and
// the volume cleanup see the node's docker client, not just the Runtime subset.
func (n archiveNode) ListVolumesByPrefix(ctx context.Context, prefix string) ([]docker.NamedVolume, error) {
	l, ok := n.Runtime.(pipeline.CacheVolumeRuntime)
	if !ok {
		return nil, pipeline.ErrCacheVolumesUnsupported
	}
	return l.ListVolumesByPrefix(ctx, prefix)
}

func (n archiveNode) RemoveVolume(ctx context.Context, name string) error {
	r, ok := n.Runtime.(pipeline.VolumeRemover)
	if !ok {
		return pipeline.ErrCacheVolumesUnsupported
	}
	return r.RemoveVolume(ctx, name)
}
