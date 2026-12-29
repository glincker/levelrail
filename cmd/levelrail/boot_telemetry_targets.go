package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/footprint"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

// Re-derived on every call from the store and runtime, so it never serves stale targets.
func telemetryTargets(db *store.DB, local docker.Runtime, registry *agent.Registry, meshCfg *meshSetup, logger *slog.Logger) func(context.Context) ([]telemetry.Target, error) {
	deps := dynamicSourceDeps{meshCfg: meshCfg}
	return func(ctx context.Context) ([]telemetry.Target, error) {
		services, err := db.ListDesiredServices(ctx)
		if err != nil {
			return nil, fmt.Errorf("list desired services: %w", err)
		}

		asleep, err := sleepingApps(ctx, db)
		if err != nil {
			return nil, err
		}

		var targets []telemetry.Target
		listings := map[string]*tickListing{}
		for _, svc := range services {
			if svc.Suspended || asleep[svc.Name] {
				continue
			}
			nodeID := runtimeNodeID(deps, svc.NodeID)
			nodeRuntime, err := resolveNodeTransport(local, registry, nodeID)
			if err != nil {
				// Skipping a disconnected node's services is deliberate: metrics resume on reconnect.
				logger.Warn("telemetry: service's node unreachable, skipping this tick",
					slog.String("service", svc.Name), slog.String("node_id", nodeID), slog.String("error", err.Error()))
				continue
			}
			listing := listingFor(listings, nodeID, nodeRuntime)
			containers, err := listing.withPrefix(ctx, svc.Name+"-")
			if err != nil {
				logger.Warn("telemetry: list containers failed, skipping this tick",
					slog.String("service", svc.Name), slog.String("node_id", nodeID), slog.String("error", err.Error()))
				continue
			}
			for _, c := range containers {
				// OwnsContainer anchors on the hash suffix so service web never claims web-api-*.
				if !c.Running || !application.OwnsContainer(svc.Name, c.Name) {
					continue
				}
				replica, _ := application.ReplicaIndex(svc.Name, c.Name)
				targets = append(targets, telemetry.Target{
					ResourceID:  "service:" + svc.Name,
					ContainerID: c.ID,
					NodeID:      nodeID,
					Replica:     replica,
					Replicas:    svc.Replicas,
				})
			}
		}

		dbTargets, err := databaseTelemetryTargets(ctx, db, local, registry, meshCfg, listings, logger)
		if err != nil {
			return nil, err
		}
		targets = append(targets, dbTargets...)
		return targets, nil
	}
}

// sleepingApps names the apps asleep when idle; they have no container to sample.
func sleepingApps(ctx context.Context, db *store.DB) (map[string]bool, error) {
	rows, err := db.ListAppSleep(ctx)
	if err != nil {
		return nil, fmt.Errorf("list app sleep: %w", err)
	}
	out := map[string]bool{}
	for _, r := range rows {
		if r.Sleeping {
			out[r.ServiceName] = true
		}
	}
	return out, nil
}

// Exact container lookup: a database's name has no image-hash suffix, so prefix matching would also hit db-foobar.
func databaseTelemetryTargets(ctx context.Context, db *store.DB, local docker.Runtime, registry *agent.Registry, meshCfg *meshSetup, listings map[string]*tickListing, logger *slog.Logger) ([]telemetry.Target, error) {
	deps := dynamicSourceDeps{meshCfg: meshCfg}
	databases, err := db.ListDesiredDatabases(ctx)
	if err != nil {
		return nil, fmt.Errorf("list desired databases: %w", err)
	}

	var targets []telemetry.Target
	for _, d := range databases {
		if d.Suspended {
			continue
		}
		nodeID := runtimeNodeID(deps, d.NodeID)
		nodeRuntime, err := resolveNodeTransport(local, registry, nodeID)
		if err != nil {
			logger.Warn("telemetry: database's node unreachable, skipping this tick",
				slog.String("database", d.Name), slog.String("node_id", nodeID), slog.String("error", err.Error()))
			continue
		}
		cs, err := listingFor(listings, nodeID, nodeRuntime).byName(ctx, "db-"+d.Name)
		if err != nil {
			logger.Warn("telemetry: inspect database container failed, skipping this tick",
				slog.String("database", d.Name), slog.String("node_id", nodeID), slog.String("error", err.Error()))
			continue
		}
		if cs == nil || !cs.Running {
			continue
		}
		targets = append(targets, telemetry.Target{
			ResourceID:  "database:" + d.Name,
			ContainerID: cs.ID,
			NodeID:      nodeID,
		})
	}
	return targets, nil
}

// Samples land centrally rather than per node, a narrower scope than the design's ideal.
type multiNodeStatsSource struct {
	local    docker.Runtime
	registry *agent.Registry
}

func (s *multiNodeStatsSource) Stats(ctx context.Context, nodeID, containerID string) (docker.ContainerStats, error) {
	nodeRuntime, err := resolveNodeTransport(s.local, s.registry, nodeID)
	if err != nil {
		return docker.ContainerStats{}, err
	}
	inspector, ok := nodeRuntime.(docker.StatsInspector)
	if !ok {
		return docker.ContainerStats{}, fmt.Errorf("telemetry: node %q's runtime cannot report container stats", nodeID)
	}
	return inspector.Stats(ctx, containerID)
}

// Deliberately duplicates telemetryTargets: streaming and polling collectors use distinct target types.
func logTargets(db *store.DB, runtime docker.Runtime, registry *agent.Registry, meshCfg *meshSetup, logger *slog.Logger) func(context.Context) ([]telemetry.LogTarget, error) {
	deps := dynamicSourceDeps{meshCfg: meshCfg}
	return func(ctx context.Context) ([]telemetry.LogTarget, error) {
		services, err := db.ListDesiredServices(ctx)
		if err != nil {
			return nil, fmt.Errorf("list desired services: %w", err)
		}

		var targets []telemetry.LogTarget
		listings := map[string]*tickListing{}
		for _, svc := range services {
			nodeID := runtimeNodeID(deps, svc.NodeID)
			nodeRuntime, err := resolveNodeTransport(runtime, registry, nodeID)
			if err != nil {
				// An offline node keeps its already-streaming targets out of this tick only; collection resumes on reconnect.
				logger.Warn("telemetry: service's node unreachable, skipping log targets this tick",
					slog.String("service", svc.Name), slog.String("node_id", nodeID), slog.String("error", err.Error()))
				continue
			}
			containers, err := appLogContainers(ctx, listingFor(listings, nodeID, nodeRuntime), svc.Name)
			if err != nil {
				if nodeID == "" {
					return nil, fmt.Errorf("list containers for %s: %w", svc.Name, err)
				}
				logger.Warn("telemetry: list containers failed, skipping log targets this tick",
					slog.String("service", svc.Name), slog.String("node_id", nodeID), slog.String("error", err.Error()))
				continue
			}
			for _, c := range containers {
				targets = append(targets, telemetry.LogTarget{
					ResourceID:  "service:" + svc.Name,
					ContainerID: c.ID,
					NodeID:      nodeID,
					Stopped:     !c.Running,
				})
			}
		}

		dbTargets, err := databaseLogTargets(ctx, db, runtime, registry, deps, listings, logger)
		if err != nil {
			return nil, err
		}
		targets = append(targets, dbTargets...)
		return targets, nil
	}
}

// appLogContainers lists the app's web and worker containers. Metrics leave
// workers out, they would skew the web average autoscaling reads.
func appLogContainers(ctx context.Context, listing *tickListing, app string) ([]docker.ContainerState, error) {
	all, err := listing.withPrefix(ctx, app)
	if err != nil {
		return nil, err
	}
	var out []docker.ContainerState
	for _, c := range all {
		if _, worker := application.WorkerProcess(app, c.Name); worker || application.OwnsContainer(app, c.Name) {
			out = append(out, c)
		}
	}
	return out, nil
}

// databaseLogTargets is logTargets' database-kind counterpart, with the same exact-name match.
func databaseLogTargets(ctx context.Context, db *store.DB, runtime docker.Runtime, registry *agent.Registry, deps dynamicSourceDeps, listings map[string]*tickListing, logger *slog.Logger) ([]telemetry.LogTarget, error) {
	databases, err := db.ListDesiredDatabases(ctx)
	if err != nil {
		return nil, fmt.Errorf("list desired databases: %w", err)
	}

	var targets []telemetry.LogTarget
	for _, d := range databases {
		nodeID := runtimeNodeID(deps, d.NodeID)
		nodeRuntime, err := resolveNodeTransport(runtime, registry, nodeID)
		if err != nil {
			logger.Warn("telemetry: database's node unreachable, skipping log target this tick",
				slog.String("database", d.Name), slog.String("node_id", nodeID), slog.String("error", err.Error()))
			continue
		}
		cs, err := listingFor(listings, nodeID, nodeRuntime).byName(ctx, "db-"+d.Name)
		if err != nil {
			if nodeID == "" {
				return nil, fmt.Errorf("inspect container for database %s: %w", d.Name, err)
			}
			logger.Warn("telemetry: inspect database container failed, skipping log target this tick",
				slog.String("database", d.Name), slog.String("node_id", nodeID), slog.String("error", err.Error()))
			continue
		}
		if cs == nil {
			continue
		}
		targets = append(targets, telemetry.LogTarget{
			ResourceID:  "database:" + d.Name,
			ContainerID: cs.ID,
			NodeID:      nodeID,
			Stopped:     !cs.Running,
		})
	}
	return targets, nil
}

// multiNodeLogSource hands the log collector the transport of a remote node.
type multiNodeLogSource struct {
	local    docker.Runtime
	registry *agent.Registry
}

func (s *multiNodeLogSource) LogSourceFor(nodeID string) (telemetry.LogSource, error) {
	rt, err := resolveNodeTransport(s.local, s.registry, nodeID)
	if err != nil {
		return nil, err
	}
	src, ok := rt.(telemetry.LogSource)
	if !ok {
		return nil, fmt.Errorf("node %q's runtime cannot stream container logs", nodeID)
	}
	return src, nil
}

// drainSecretResolver is the one secrets read the drain forwarder needs.
type drainSecretResolver interface {
	Resolve(ctx context.Context, serviceName, envKey string) (string, error)
}

// Only enabled drains are returned; DrainForwarder spawns a goroutine only for these.
func drainTargets(db *store.DB, secretResolver drainSecretResolver) func(context.Context) ([]telemetry.DrainConfig, error) {
	settings := runtimesettings.New(db, nil)
	return func(ctx context.Context) ([]telemetry.DrainConfig, error) {
		services, err := db.ListDesiredServices(ctx)
		if err != nil {
			return nil, fmt.Errorf("list desired services: %w", err)
		}

		var configs []telemetry.DrainConfig
		for _, svc := range services {
			if svc.LogDrain == nil || !svc.LogDrain.Enabled {
				continue
			}
			configs = append(configs, drainConfigFor(ctx, svc, secretResolver, settings))
		}
		return configs, nil
	}
}

func drainConfigFor(ctx context.Context, svc store.DesiredService, secretResolver drainSecretResolver, settings *runtimesettings.Service) telemetry.DrainConfig {
	cfg := telemetry.DrainConfig{
		ResourceID:  "service:" + svc.Name,
		Incarnation: svc.Incarnation,
		Type:        telemetry.DrainSinkType(svc.LogDrain.Type),
		Target:      svc.LogDrain.Target,
		Enabled:     true,
	}
	if svc.LogDrain.Type == store.LogDrainSplunk || svc.LogDrain.Type == store.LogDrainElasticsearch {
		cfg.Index = svc.LogDrain.Index
		if svc.LogDrain.Type == store.LogDrainElasticsearch {
			cfg.Username = svc.LogDrain.Username
			cfg.RetryAttempts = settings.Limit(ctx, runtimesettings.KeyLogDrainRetryAttempts)
			cfg.RetryBackoff = settings.Duration(ctx, runtimesettings.KeyLogDrainRetryBackoff)
		}
		if secretResolver != nil {
			token, err := secretResolver.Resolve(ctx, store.LogDrainSecretService(svc.Name), store.LogDrainSecretKey)
			if err != nil {
				slog.Warn("log drain token unavailable, nothing is sent", slog.String("app", svc.Name))
				cfg.CredentialUnavailable = true
			}
			cfg.Token = token
		}
	} else if name := svc.LogDrain.HeaderName; name != "" && secretResolver != nil {
		value, err := secretResolver.Resolve(ctx, store.LogDrainSecretService(svc.Name), store.LogDrainSecretKey)
		if err != nil {
			// Never send logs without the credential the receiver expects.
			slog.Warn("log drain header unavailable, nothing is sent", slog.String("app", svc.Name))
			cfg.CredentialUnavailable = true
		}
		cfg.HeaderName, cfg.HeaderValue = name, value
	}
	return cfg
}

// drainConfigOf reads one app's saved drain, for a resend that must follow it.
func drainConfigOf(db *store.DB, secretResolver drainSecretResolver) telemetry.DrainLookup {
	settings := runtimesettings.New(db, nil)
	return func(ctx context.Context, app string) (telemetry.DrainConfig, bool, error) {
		svc, err := db.GetDesiredService(ctx, app)
		if errors.Is(err, store.ErrServiceNotFound) {
			return telemetry.DrainConfig{}, false, nil
		}
		if err != nil {
			return telemetry.DrainConfig{}, false, fmt.Errorf("get app %q: %w", app, err)
		}
		if svc.LogDrain == nil || !svc.LogDrain.Enabled {
			return telemetry.DrainConfig{}, false, nil
		}
		return drainConfigFor(ctx, *svc, secretResolver, settings), true, nil
	}
}

const (
	envDeployLogOrphanGrace     = "APP_DEPLOY_LOG_ORPHAN_GRACE"
	defaultDeployLogOrphanGrace = 24 * time.Hour
)

type attemptIDStore interface {
	ExistingDeployAttemptIDs(ctx context.Context, ids []string) (map[string]bool, error)
}

// Mirrors runMetricsRetentionSweep; retention is env-configurable, the interval is not.
func runLogsRetentionSweep(ctx context.Context, db *telemetry.DB, attempts attemptIDStore, retention func() time.Duration, logger *slog.Logger) {
	orphanGrace := envDurationOrDefault(logger, envDeployLogOrphanGrace, defaultDeployLogOrphanGrace)
	sweep := func(ctx context.Context) error {
		cutoff := time.Now().Add(-retention())
		deleted, err := db.RetainLogs(ctx, cutoff)
		if err != nil {
			logger.Error("logs retention sweep failed", slog.String("error", err.Error()))
			return nil
		}
		if deleted > 0 {
			logger.Info("logs retention sweep", slog.Int64("deleted", deleted), slog.Time("cutoff", cutoff))
		}
		if trims, berr := db.EnforceLogBudgets(ctx, telemetry.DefaultLogBudgetBytes()); berr != nil {
			logger.Error("log budget sweep failed", slog.String("error", berr.Error()))
		} else {
			for _, t := range trims {
				logger.Info("log budget trim", slog.String("resource", t.ResourceID), slog.Int64("lines", t.Lines), slog.Int64("bytes", t.Bytes))
			}
		}
		// Traces age out on the same window as logs.
		if n, serr := db.RetainSpans(ctx, cutoff); serr != nil {
			logger.Error("trace retention sweep failed", slog.String("error", serr.Error()))
		} else if n > 0 {
			logger.Info("trace retention sweep", slog.Int64("deleted", n), slog.Time("cutoff", cutoff))
		}
		if n, eerr := db.RetainErrors(ctx, cutoff); eerr != nil {
			logger.Error("error tracking retention sweep failed", slog.String("error", eerr.Error()))
		} else if n > 0 {
			logger.Info("error tracking retention sweep", slog.Int64("deleted", n), slog.Time("cutoff", cutoff))
		}
		if orphanGrace > 0 {
			if n, derr := db.PruneOrphanDeployLogs(ctx, time.Now().Add(-orphanGrace), attempts.ExistingDeployAttemptIDs); derr != nil {
				logger.Error("orphaned deploy log sweep failed", slog.String("error", derr.Error()))
			} else if n > 0 {
				logger.Info("orphaned deploy log sweep", slog.Int64("deleted", n))
			}
		}
		return nil
	}
	footprint.Schedule(ctx, "logs retention sweep", logsRetentionSweepInterval, nil, sweep)
}

// drainResolver avoids a typed nil manager becoming a non-nil interface.
func drainResolver(m *secrets.Manager) drainSecretResolver {
	if m == nil {
		return nil
	}
	return m
}
