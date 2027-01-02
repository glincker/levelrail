package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/autoscale"
	"github.com/glincker/levelrail/internal/brand"
	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/changelog"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/deploylog"
	"github.com/glincker/levelrail/internal/dockerguard"
	"github.com/glincker/levelrail/internal/githubapp"
	"github.com/glincker/levelrail/internal/keyfile"
	"github.com/glincker/levelrail/internal/localmode"
	"github.com/glincker/levelrail/internal/pkgregistry"
	"github.com/glincker/levelrail/internal/reconcile"
	registryreconcile "github.com/glincker/levelrail/internal/reconcile/registry"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/staticroutes"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/supplychain"
	"github.com/glincker/levelrail/internal/telemetry"
	"github.com/glincker/levelrail/internal/webhook"
)

var brandFallbackLogged sync.Once

// A missing default ./brand.yaml falls back to the built-in brand so a bare binary still boots.
// An explicit APP_BRAND_FILE that is missing stays an actionable error. brand.Load itself stays strict.
func loadBrand() (*brand.Brand, error) {
	path := os.Getenv("APP_BRAND_FILE")
	explicit := path != ""
	if !explicit {
		path = defaultBrandFile
	}
	b, err := brand.Load(path)
	if err != nil && os.IsNotExist(errors.Unwrap(err)) && (!explicit || localmode.Enabled(os.Getenv)) {
		brandFallbackLogged.Do(func() {
			slog.Info("brand file not found, using the built-in default brand", slog.String("path", path))
		})
		return brand.LoadEmbedded()
	}
	if err != nil && os.IsNotExist(errors.Unwrap(err)) {
		return nil, fmt.Errorf("%w (APP_BRAND_FILE points at %q, which does not exist)", err, path)
	}
	return b, err
}

// A missing CHANGELOG.md is not fatal: the what's-new panel is simply empty.
func loadChangelog(logger *slog.Logger) []changelog.Entry {
	path := os.Getenv("APP_CHANGELOG_FILE")
	content, found, err := changelog.ReadFile(path, defaultChangelogFile)
	if err != nil {
		logger.Warn("read changelog file failed", slog.String("error", err.Error()))
		return nil
	}
	if !found {
		return nil
	}
	return changelog.Parse(content)
}

func loadGitHubAppManifestConfig() (githubapp.ManifestConfig, error) {
	path := os.Getenv("APP_GITHUB_APP_MANIFEST_FILE")
	if path == "" {
		path = defaultGitHubAppManifestFile
	}
	return githubapp.LoadManifestConfig(path)
}

// devFixturesFile resolves the path MaybeSeedDevFixturesFromFile reads,
// the same default-plus-env-override shape as loadBrand above.
func devFixturesFile() string {
	path := os.Getenv("APP_DEV_FIXTURES_FILE")
	if path == "" {
		path = defaultDevFixturesFile
	}
	return path
}

// loadSecretsManager builds a secrets.Manager from APP_MASTER_KEY, or a
// key persisted in (or first generated into) dataDir. masterKeyFilePath
// is "" for an env-sourced key, so rotation knows it cannot persist it.
func loadSecretsManager(db *store.DB, dataDir string, opts ...secrets.ManagerOption) (mgr *secrets.Manager, masterKeyFilePath string, err error) {
	ctx := context.Background()
	if serialized := os.Getenv("APP_MASTER_KEY"); serialized != "" {
		mk, err := loadEnvMasterKey(ctx, serialized)
		if err != nil {
			return nil, "", err
		}
		mgr = secrets.NewManager(db, mk, opts...)
		mgr.Preload(ctx)
		return mgr, "", nil
	}

	mk, keyPath, created, err := loadOrCreateMasterKey(dataDir)
	if err != nil {
		return nil, "", err
	}
	if created {
		noteMissingMasterKey(ctx, db, mk, keyPath)
	}
	mgr = secrets.NewManager(db, mk, opts...)
	promoted, err := mgr.RecoverPendingMasterKey(ctx, keyPath, func(raw string) (string, error) {
		return openMasterKeyMaterial(ctx, raw, os.Getenv)
	})
	if err != nil {
		return nil, "", fmt.Errorf("recover interrupted master key rotation: %w", err)
	}
	if promoted {
		slog.Info("master key rotation was interrupted; completed it from the staged key file")
	}
	mgr.Preload(ctx)
	return mgr, keyPath, nil
}

func loadEnvMasterKey(ctx context.Context, serialized string) (*secrets.MasterKey, error) {
	plain, err := openMasterKeyMaterial(ctx, serialized, os.Getenv)
	if err != nil {
		return nil, fmt.Errorf("open master key from APP_MASTER_KEY: %w", err)
	}
	mk, err := secrets.LoadMasterKey(plain)
	if err != nil {
		return nil, fmt.Errorf("load master key from APP_MASTER_KEY: %w", err)
	}
	return mk, nil
}

// noteMissingMasterKey flags a key generated while wrapped secrets already exist:
// boot goes on as before, but DR status and doctor keep warning until the original key is back.
func noteMissingMasterKey(ctx context.Context, db *store.DB, mk *secrets.MasterKey, keyPath string) {
	rows, err := db.WrappedDEKs(ctx)
	if err != nil {
		slog.Warn("could not check for stored secrets after creating a master key", slog.String("error", err.Error()))
		return
	}
	if len(rows) == 0 {
		return
	}
	slog.Error("MASTER KEY MISSING WHILE SECRETS EXIST: a new master key was created and every stored secret is unreadable under it; stop the control plane and restore master.key or APP_MASTER_KEY from the escrow bundle",
		slog.String("path", keyPath), slog.Int("stored_secret_keys", len(rows)))
	if err := db.RecordMasterKeyMissing(ctx, mk.Fingerprint(), time.Now()); err != nil {
		slog.Error("could not record the missing master key warning", slog.String("error", err.Error()))
	}
}

// loadOrGenerateMasterKey loads a previously persisted master key from
// dataDir, or generates and persists a fresh one if none exists yet.
func loadOrGenerateMasterKey(dataDir string) (mk *secrets.MasterKey, keyPath string, err error) {
	mk, keyPath, _, err = loadOrCreateMasterKey(dataDir)
	return mk, keyPath, err
}

// loadOrCreateMasterKey is loadOrGenerateMasterKey that also reports whether the key was just created.
func loadOrCreateMasterKey(dataDir string) (mk *secrets.MasterKey, keyPath string, created bool, err error) {
	keyPath, err = masterKeyPath(dataDir)
	if err != nil {
		return nil, "", false, err
	}
	serialized, readErr := os.ReadFile(keyPath) //nolint:gosec // operator-controlled data directory path, not user input
	switch {
	case readErr == nil:
		plain, err := openMasterKeyMaterial(context.Background(), string(serialized), os.Getenv)
		if err != nil {
			return nil, "", false, fmt.Errorf("open persisted master key: %w", err)
		}
		mk, err := secrets.LoadMasterKey(plain)
		if err != nil {
			return nil, "", false, fmt.Errorf("load persisted master key: %w", err)
		}
		return mk, keyPath, false, nil
	case !os.IsNotExist(readErr):
		// Never treat an I/O failure as 'no key yet': regenerating would orphan every secret already wrapped.
		return nil, "", false, fmt.Errorf("read persisted master key at %s: %w", keyPath, readErr)
	}

	mk, err = secrets.GenerateMasterKey()
	if err != nil {
		return nil, "", false, fmt.Errorf("generate master key: %w", err)
	}
	sealed, err := sealMasterKeyMaterial(context.Background(), mk.String(), os.Getenv)
	if err != nil {
		return nil, "", false, fmt.Errorf("wrap new master key: %w", err)
	}
	if err := keyfile.Write(keyPath, []byte(sealed)); err != nil {
		return nil, "", false, fmt.Errorf("persist master key: %w", err)
	}
	return mk, keyPath, true, nil
}

// masterKeyPath resolves where the master key file lives and checks its permissions.
func masterKeyPath(dataDir string) (string, error) {
	return masterKeyPathWith(dataDir, os.Getenv(envMasterKeyFile))
}

// masterKeyPathWith is masterKeyPath for a server whose environment this process does not share.
func masterKeyPathWith(dataDir, keyFile string) (string, error) {
	if err := os.MkdirAll(dataDir, 0o750); err != nil { //nolint:gosec // operator-controlled startup config, not user input
		return "", fmt.Errorf("create data dir for master key: %w", err)
	}
	keyPath := filepath.Join(dataDir, masterKeyFilename)
	if custom := strings.TrimSpace(keyFile); custom != "" {
		if !filepath.IsAbs(custom) {
			return "", fmt.Errorf("%s must be an absolute path, got %q", envMasterKeyFile, custom)
		}
		keyPath = custom
		if err := os.MkdirAll(filepath.Dir(keyPath), 0o700); err != nil { //nolint:gosec // operator-set absolute path from startup config
			return "", fmt.Errorf("create directory for %s: %w", envMasterKeyFile, err)
		}
		// Windows reports 0666 for every file; access there is governed by ACLs.
		if st, err := os.Stat(keyPath); err == nil && runtime.GOOS != "windows" && st.Mode().Perm()&0o077 != 0 { //nolint:gosec // operator-set absolute path from startup config
			return "", fmt.Errorf("%s %s has mode %o, want 0600: run chmod 600 on it", envMasterKeyFile, keyPath, st.Mode().Perm())
		}
		return keyPath, nil
	}
	if runtime.GOOS != "windows" {
		tightenDefaultKey(keyPath)
		warnOpenDataDir(dataDir)
	}
	return keyPath, nil
}

var chmodKey = os.Chmod

// tightenDefaultKey repairs a key file that others can read. A failed repair is logged, never fatal to boot.
func tightenDefaultKey(keyPath string) {
	st, err := os.Stat(keyPath) //nolint:gosec // operator-set data directory from startup config
	if err != nil || st.Mode().Perm()&0o077 == 0 {
		return
	}
	slog.Warn("master key was readable by others, tightening to 0600", "path", keyPath, "mode", fmt.Sprintf("%o", st.Mode().Perm()))
	if err := chmodKey(keyPath, 0o600); err != nil {
		slog.Error("could not tighten the master key, using it as it is", "path", keyPath, "error", err.Error())
	}
}

func warnOpenDataDir(dataDir string) {
	if st, err := os.Stat(dataDir); err == nil && st.Mode().Perm()&0o007 != 0 { //nolint:gosec // operator-set data directory from startup config
		slog.Warn("data directory is open to every local user", "fix", "chmod o-rwx "+dataDir)
	}
}

// Shared by the git webhook and the manual build trigger, so both use one BuildKit connection.
// Returns an error rather than a partially wired builder; the caller treats it as non-fatal.
func loadBuilder(ctx context.Context, logger *slog.Logger, db *store.DB, telemetryDB *telemetry.DB, secretsManager *secrets.Manager, agentRegistry *agent.Registry, hostReports *agent.HostReportStore, supplyChain *supplychain.Service, guard dockerguard.Booted, onClient func(*build.Client), onDriver func(build.Driver)) (*deploy.Pipeline, *build.Limiter, func() error, error) {
	rawDockerCli, err := rawDockerClient(guard.Host)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("new docker client for buildkit: %w", err)
	}

	engine, err := newLocalBuildEngine(ctx, logger, db, rawDockerCli)
	if err != nil {
		_ = rawDockerCli.Close()
		return nil, nil, nil, err
	}
	// The per app build cache endpoints need the same BuildKit connection the builds use.
	if onClient != nil && engine.client != nil {
		onClient(engine.client)
	}

	if onDriver != nil {
		onDriver(engine.driver)
	}

	closer := func() error {
		buildErr := engine.close()
		dockerErr := rawDockerCli.Close()
		if buildErr != nil {
			return buildErr
		}
		return dockerErr
	}

	// Static sites are copied here, not served from the checkout, which the webhook removes on return.
	dataDir := os.Getenv("APP_DATA_DIR")
	if dataDir == "" {
		dataDir = defaultDataDir
	}
	staticSitesDir := filepath.Join(dataDir, "static")

	deployOpts := []deploy.Option{
		deploy.WithBuildMetricsRecorder(telemetryDB),
		deploy.WithLogger(logger),
		deploy.WithStaticSiteStore(db),
		deploy.WithStaticRootDir(staticSitesDir),
		deploy.WithStaticRouteLimits(staticroutes.LimitsFromEnv(os.LookupEnv)),
		deploy.WithStaticExtractor(build.NewImageExtractor(rawDockerCli, build.StaticMaxBytesFromEnv(os.LookupEnv))),
		deploy.WithStaticBuildImage(os.Getenv(deploy.EnvStaticBuildImage)),
		deploy.WithStaticPublishRecorder(db),
		deploy.WithAppStore(db),
		deploy.WithPublishLocks(db),
		deploy.WithVaultConfigChecker(db),
		deploy.WithLoadBalancerStore(db),
		deploy.WithUpstreamOptionsStore(db),
		deploy.WithSpendCapStore(db),
		deploy.WithAutoscaleStore(db, autoscale.CeilingFromEnv(autoscale.OSEnv)),
		deploy.WithCanaryPolicyStore(db),
		deploy.WithRolloutPolicyStore(db),
		deploy.WithJobStore(db),
		deploy.WithStartAfterStore(db),
		deploy.WithOrderedStore(db),
		deploy.WithRegistryCredentialHostMatch(registryHostMatch(func() *runtimesettings.Service { return runtimesettings.New(db, os.LookupEnv) })),
		deploy.WithAttemptRecorder(db),
	}
	deployOpts = append(deployOpts, digestResolverOptions(logger, db, secretsManager, guard)...)
	deployOpts = append(deployOpts, supplyChainDeployOptions(supplyChain)...)
	deployOpts = append(deployOpts, secretScanDeployOptions(db, logger)...)
	deployOpts = append(deployOpts, envContractDeployOptions(db, logger)...)
	deployOpts = append(deployOpts, spendGuardDeployOptions(db, logger)...)
	deployOpts = append(deployOpts, imageSignatureDeployOptions(ctx, db, logger, secretsManager)...)
	if secretsManager != nil {
		deployOpts = append(deployOpts, deploy.WithSecretChecker(secretsManager), deploy.WithBuildSecretValues(secretsManager), deploy.WithBuildCache(newBuildCache(logger, db, secretsManager)),
			deploy.WithBuildSecretSource(&pkgregistry.Resolver{Store: db, Secrets: secretsManager}))
	}

	recordOpt, gateOpt := buildRecordWiring(ctx, logger, db, secretsManager)
	deployOpts = append(deployOpts, gateOpt...)
	memGuard := build.MemGuardFromEnv(os.LookupEnv)
	limitsSource := api.BuildLimitsSourceWithParallel(db, derivedBuildLimits(), buildMemoryCap(memGuard), buildCPUCap(buildCPUPercentSeed()), buildMaxParallel)
	var limiter *build.Limiter
	warmSettings := runtimesettings.New(db, os.LookupEnv)
	routerOpts := []build.RouterOption{buildWarmOption(warmSettings, agentRegistry, rawDockerCli), buildDemandOption()}
	if recordOpt != nil {
		routerOpts = append(routerOpts, recordOpt)
	}
	// An unknown id only means built images are never cleaned up; openDocker already warned.
	if instanceID, ierr := db.GetOrCreateInstanceID(ctx); ierr == nil {
		routerOpts = append(routerOpts, build.WithRouterInstance(instanceID))
	}
	router := engine.router(buildRunnerNodeSource(db, agentRegistry, hostReports), agent.NewBuildDispatcher(agentRegistry), build.WithRouterLogger(logger),
		build.WithRouterQuery(buildRunnerQuery(db)),
		build.WithRouterTransfer(newRegistryTransfer(logger).config(db, runtimesettings.New(db, os.LookupEnv), rawDockerCli, logger)),
		build.WithRouterLoad(func() []build.NodeLoad {
			if limiter == nil {
				return nil
			}
			return limiter.Load()
		}),
		build.WithRouterSlotLimit(func(ctx context.Context, app string) int { return limitsSource(ctx, app).MaxConcurrent }),
		func(r *build.Router) {
			for _, o := range routerOpts {
				o(r)
			}
		})
	runBaseWarm(ctx, router, warmSettings)
	fairSettings := runtimesettings.New(db, os.LookupEnv)
	limiter = build.NewLimiter(router, limitsSource,
		build.WithMemoryGuard(memGuard, hostMemoryMB),
		build.WithRunRecorder(api.BuildRunRecorder(db)), build.WithLimiterLogger(logger),
		build.WithDecider(router.Decide), build.WithImageSizer(router.ImageSize),
		build.WithFairShare(func(ctx context.Context, app string) string {
			if svc, err := db.GetDesiredService(ctx, app); err == nil && svc != nil {
				return svc.ProjectID
			}
			return ""
		}, func(c context.Context) bool { return fairSettings.Bool(c, runtimesettings.KeyBuildFairShare) }),
		build.WithCgroupProvisioner(build.NewCgroupProvisioner(os.Getenv(build.EnvBuildCgroupRoot))))
	return deploy.New(build.NewMultiPlatform(limiter, router, imageParts{db: db}), db, deployOpts...), limiter, closer, nil
}

// Requires every input, so any missing one returns an error rather than a partially wired handler.
func loadWebhookHandler(logger *slog.Logger, b *brand.Brand, db *store.DB, recorder *deploylog.Recorder, notifier *alerting.DeployDispatcher, pipeline *deploy.Pipeline, nudger *reconcile.Engine) (http.Handler, error) {
	if pipeline == nil {
		return nil, fmt.Errorf("no builder available (see the earlier \"builder not configured\" warning)")
	}

	repoURL := os.Getenv("APP_GIT_REPO_URL")
	webhookSecret := os.Getenv("APP_WEBHOOK_SECRET")
	imageRepo := os.Getenv("APP_IMAGE_REPO")
	if repoURL == "" || webhookSecret == "" || imageRepo == "" {
		return nil, fmt.Errorf("APP_GIT_REPO_URL, APP_WEBHOOK_SECRET, and APP_IMAGE_REPO must all be set")
	}

	specDir := os.Getenv("APP_SPEC_DIR")
	if specDir == "" {
		specDir = "."
	}
	specPath, err := spec.DiscoverPath(specDir, strings.ToLower(b.BinaryName))
	if err != nil {
		return nil, fmt.Errorf("discover app spec: %w", err)
	}
	// Operator-controlled path, not request input, so the gosec file-path warning does not apply.
	data, err := os.ReadFile(specPath) //nolint:gosec // operator-controlled startup config, not user input
	if err != nil {
		return nil, fmt.Errorf("read app spec %s: %w", specPath, err)
	}
	parsed, err := spec.Parse(data)
	if err != nil {
		return nil, fmt.Errorf("parse app spec %s: %w", specPath, err)
	}

	serviceName := os.Getenv("APP_SERVICE_NAME")
	if serviceName == "" {
		if len(parsed.Services) != 1 {
			return nil, fmt.Errorf("APP_SERVICE_NAME must be set: app spec %s declares %d services, not exactly 1", specPath, len(parsed.Services))
		}
		for name := range parsed.Services {
			serviceName = name
		}
	}
	svc, ok := parsed.Services[serviceName]
	if !ok {
		return nil, fmt.Errorf("service %q not found in app spec %s", serviceName, specPath)
	}

	cfg := webhook.Config{
		Secret:      []byte(webhookSecret),
		RepoURL:     repoURL,
		Branch:      os.Getenv("APP_GIT_BRANCH"),
		ServiceName: serviceName,
		Service:     svc,
		ImageRepo:   imageRepo,
	}
	return webhook.New(cfg, pipeline, db, recorder, notifier, nudger, logger), nil
}

// The built-in registry is used as the cache automatically unless APP_BUILD_CACHE_REGISTRY is set.
// Changing either takes a restart, since these are read once at startup.
func buildCacheOptions(ctx context.Context, db *store.DB, logger *slog.Logger) []build.Option {
	var opts []build.Option
	if dir := os.Getenv("APP_BUILD_CACHE_DIR"); dir != "" {
		opts = append(opts, build.WithCacheDir(dir))
	}
	if ref := os.Getenv("APP_BUILD_CACHE_REGISTRY"); ref != "" {
		opts = append(opts, build.WithCacheRegistry(ref))
		if os.Getenv("APP_BUILD_CACHE_REGISTRY_INSECURE") == "true" {
			opts = append(opts, build.WithCacheRegistryInsecure())
		}
		return opts
	}

	settings, err := db.GetRegistrySettings(ctx)
	if err != nil {
		logger.Warn("build cache: get registry settings failed, continuing without a cache backend", slog.String("error", err.Error()))
		return opts
	}
	if settings.Enabled && settings.Host != "" {
		opts = append(opts, build.WithCacheRegistry(settings.Host+"/buildcache"), build.WithCacheRegistryInsecure())
	}
	return opts
}

// Fixed loopback port: registryreconcile.HostPort is fixed, so there is nothing to inspect.
func registryDialAddr() string {
	return fmt.Sprintf("127.0.0.1:%d", registryreconcile.HostPort)
}

// Checked per build, so marking a node build-capable takes effect without a restart.
func buildNodeSource(db *store.DB, agentRegistry *agent.Registry) build.NodeSource {
	return func(ctx context.Context) ([]build.NodeInfo, error) {
		nodes, err := db.ListNodes(ctx)
		if err != nil {
			return nil, fmt.Errorf("list nodes: %w", err)
		}

		infos := make([]build.NodeInfo, 0, len(nodes))
		for _, n := range nodes {
			online := false
			if _, err := agentRegistry.Get(n.ID); err == nil {
				online = true
			}
			infos = append(infos, build.NodeInfo{
				ID:                    n.ID,
				AcceptsBuildWorkloads: n.AcceptsBuildWorkloads,
				Online:                online,
			})
		}
		return infos, nil
	}
}

func fallbackTimeoutsFrom(rs *runtimesettings.Service) func(context.Context) build.FallbackTimeouts {
	return func(ctx context.Context) build.FallbackTimeouts {
		p, r, i, y := rs.BuildkitFallbackTimeouts(ctx)
		return build.FallbackTimeouts{Probe: p, Ready: r, Info: i, Retry: y}
	}
}
