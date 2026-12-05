package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/dockerguard"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/reconcile/application"
	registryreconcile "github.com/glincker/levelrail/internal/reconcile/registry"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

const (
	defaultPreviousReleaseHold  = 3 * time.Minute
	defaultHeldReleaseInterval  = 30 * time.Second
	previousReleaseHoldEnv      = "APP_DEPLOY_PREVIOUS_RELEASE_HOLD"
	heldDeployReleaseIntervalEv = "APP_DEPLOY_HELD_RELEASE_INTERVAL"
	deployMaxConcurrentEnv      = "APP_DEPLOY_MAX_CONCURRENT"
	pinnedPortRetryEnv          = "APP_DEPLOY_PINNED_PORT_RETRY"
	defaultPinnedPortRetry      = 5 * time.Minute
	startWatchEnv               = "APP_DEPLOY_STARTUP_WATCH"
	defaultStartWatch           = 3 * time.Second
)

const implicitLoadBalancingEnv = "APP_INGRESS_IMPLICIT_LB"

// implicitLoadBalancing reports whether multi-replica apps without an
// explicit load balancer are balanced across every replica. On unless the
// env var is a false value.
func implicitLoadBalancing(logger *slog.Logger) bool {
	raw := os.Getenv(implicitLoadBalancingEnv)
	if raw == "" {
		return true
	}
	on, err := strconv.ParseBool(raw)
	if err != nil {
		logger.Warn("invalid boolean, using default", slog.String("env", implicitLoadBalancingEnv), slog.String("value", raw))
		return true
	}
	return on
}

// pinnedPortRetry is how long a failed pinned-host-port handoff waits
// before the next attempt, since each attempt stops the serving release.
func pinnedPortRetry(logger *slog.Logger) time.Duration {
	return envDurationOr(logger, pinnedPortRetryEnv, defaultPinnedPortRetry)
}

// deployMaxConcurrent is how many deploys may run at once across all apps;
// 0 (the default) means unlimited.
func deployMaxConcurrent(logger *slog.Logger) int {
	raw := os.Getenv(deployMaxConcurrentEnv)
	if raw == "" {
		return 0
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		logger.Warn("invalid deploy concurrency limit, using unlimited", slog.String("env", deployMaxConcurrentEnv), slog.String("value", raw))
		return 0
	}
	return runtimesettings.ClampLimit(runtimesettings.KeyDeployMaxConcurrent, n)
}

// envDurationOr parses name as a duration, falling back to def when unset
// or invalid. "0" is a valid value.
// envIntOr and envFloatOr read a non-negative number, falling back to def on an unset or bad value.
func envIntOr(name string, def int) int {
	if n, err := strconv.Atoi(os.Getenv(name)); err == nil && n >= 0 {
		return n
	}
	return def
}

func envFloatOr(name string, def float64) float64 {
	if f, err := strconv.ParseFloat(os.Getenv(name), 64); err == nil && f >= 0 {
		return f
	}
	return def
}

func envDurationOr(logger *slog.Logger, name string, def time.Duration) time.Duration {
	raw := os.Getenv(name)
	if raw == "" {
		return def
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d < 0 {
		logger.Warn("invalid duration, using default", slog.String("env", name), slog.String("value", raw), slog.String("default", def.String()))
		return def
	}
	return d
}

// previousReleaseHold is how long the application controller keeps the
// previous release running after a cutover; 0 disables the hold.
func previousReleaseHold(logger *slog.Logger) time.Duration {
	return envDurationOr(logger, previousReleaseHoldEnv, defaultPreviousReleaseHold)
}

// startupWatch is how long a release with nothing to probe must keep
// running before it takes traffic; 0 disables the watch.
func startupWatch(logger *slog.Logger) time.Duration {
	return envDurationOr(logger, startWatchEnv, defaultStartWatch)
}

// startHeldDeployReleaser replays deploys held by freeze windows once the
// window ends.
func startHeldDeployReleaser(ctx context.Context, logger *slog.Logger, db *store.DB, rt *api.Router) {
	interval := envDurationOr(logger, heldDeployReleaseIntervalEv, defaultHeldReleaseInterval)
	if interval <= 0 {
		interval = defaultHeldReleaseInterval
	}
	r := deploy.Releaser{Store: db, Freeze: db, Handlers: rt.ReleaseHandlers(), Logger: logger}
	go r.Run(ctx, interval)
	go runDeployQueueDrain(ctx, rt, interval)
	go rt.RunGitHostWatch(ctx)
	go rt.RunGitPoller(ctx)
	go rt.RunSleepSchedules(ctx)
	go rt.RunUploadCleanup(ctx)
	go rt.RunImagePrune(ctx)
	go rt.RunMailQueue(ctx)
}

// runDeployQueueDrain restarts queued deploys a restart or a missed finish
// left waiting.
func runDeployQueueDrain(ctx context.Context, rt *api.Router, interval time.Duration) {
	loop := footprint.Track("deploy queue drain", interval)
	defer loop.Active()()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		start := time.Now()
		rt.ReapDeploys(ctx, start)
		rt.DrainDeployQueue(ctx)
		loop.Observe(start, nil)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// digestResolverOptions gives the build pipeline a docker client to resolve
// image tags to digests and read built image IDs. A client failure only
// disables resolution: deploys still work, unpinned.
func digestResolverOptions(logger *slog.Logger, db *store.DB, secretsManager *secrets.Manager, guard dockerguard.Booted) []deploy.Option {
	client, err := docker.NewClient(guardClientOptions(guard)...)
	if err != nil {
		logger.Warn("digest resolution disabled: docker client unavailable", slog.String("error", err.Error()))
		return nil
	}
	opts := []deploy.Option{deploy.WithImageResolver(client), deploy.WithImageInspector(client)}
	if secretsManager != nil {
		opts = append(opts, deploy.WithRegistryAuthSource(registryAuthSource{db: db, secrets: secretsManager, tokens: builtinRegistryTokens, active: registryreconcile.TokenAuthActive}))
	}
	return opts
}

type registryAuthSource struct {
	db      *store.DB
	secrets *secrets.Manager
	// tokens and active are read per call because the registry mode can change while running.
	tokens func() *build.RegistryTokenService
	active func() bool
}

// builtinRegistryTokens returns the shared bearer minting service, nil when registry transfer is off.
func builtinRegistryTokens() *build.RegistryTokenService {
	if rtx := sharedRegistryTransfer(); rtx != nil {
		return rtx.tokens
	}
	return nil
}

func (s registryAuthSource) RegistryAuth(ctx context.Context, credentialID, image string) (*docker.RegistryAuth, error) {
	if s.tokens != nil && s.active != nil && s.active() {
		// The htpasswd login is rejected in token mode, so the built-in host gets a pull-only bearer.
		tok, ok, err := s.tokens().MintPullForImage(image)
		if err != nil {
			return nil, fmt.Errorf("mint registry pull token: %w", err)
		}
		if ok {
			return &docker.RegistryAuth{Bearer: tok}, nil
		}
	}
	cred, err := s.db.GetRegistryCredential(ctx, credentialID)
	if err != nil {
		return nil, fmt.Errorf("get registry credential: %w", err)
	}
	password, err := s.secrets.Resolve(ctx, store.RegistryCredentialSecretsKey(credentialID), "password")
	if err != nil {
		return nil, fmt.Errorf("resolve registry credential password: %w", err)
	}
	return &docker.RegistryAuth{Username: cred.Username, Password: password}, nil
}

const (
	restartBackoffBaseEnv  = "APP_RESTART_BACKOFF_BASE"
	restartBackoffMaxEnv   = "APP_RESTART_BACKOFF_MAX"
	restartBackoffResetEnv = "APP_RESTART_BACKOFF_RESET"
	restartQuarantineEnv   = "APP_RESTART_QUARANTINE_AFTER"
	restartJitterEnv       = "APP_RESTART_BACKOFF_JITTER"
	restartDockerWindowEnv = "APP_RESTART_QUARANTINE_WINDOW"

	defaultRestartBackoffBase  = 5 * time.Second
	defaultRestartBackoffMax   = 2 * time.Minute
	defaultRestartBackoffReset = 10 * time.Minute
	defaultRestartQuarantine   = 8
	defaultRestartJitter       = 0.2
	defaultRestartDockerWindow = 10 * time.Minute
)

// newRestartBackoff builds the shared crash restart backoff from env;
// APP_RESTART_BACKOFF_BASE=0 turns backoff off.
func newRestartBackoff(logger *slog.Logger) *application.RestartBackoff {
	b := application.NewRestartBackoff(
		envDurationOr(logger, restartBackoffBaseEnv, defaultRestartBackoffBase),
		envDurationOr(logger, restartBackoffMaxEnv, defaultRestartBackoffMax),
		envDurationOr(logger, restartBackoffResetEnv, defaultRestartBackoffReset),
	)
	b.SetBreaker(envIntOr(restartQuarantineEnv, defaultRestartQuarantine), envFloatOr(restartJitterEnv, defaultRestartJitter))
	b.SetDockerWindow(envDurationOr(logger, restartDockerWindowEnv, defaultRestartDockerWindow))
	return b
}
