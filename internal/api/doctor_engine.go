package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/attention"
)

// Doctor groups, in display order.
const (
	doctorGroupRuntime  = "runtime"
	doctorGroupHost     = "host"
	doctorGroupNetwork  = "network"
	doctorGroupSecurity = "security"
	doctorGroupBackups  = "backups"
	doctorGroupNodes    = "nodes"
	doctorGroupHardware = "hardware"
)

// doctorParallelism bounds how many checks run at once.
const doctorParallelism = 8

// defaultDoctorCheckTimeout bounds one check; a slow one reports unknown instead of holding the page.
const defaultDoctorCheckTimeout = 10 * time.Second

// envDoctorCheckTimeout overrides defaultDoctorCheckTimeout.
const envDoctorCheckTimeout = "APP_DOCTOR_CHECK_TIMEOUT"

// doctorFixLookupTimeout bounds attaching typed fixes to a finished run.
const doctorFixLookupTimeout = 10 * time.Second

// doctorCheckDef is one registered check. A def may emit several results
// (one per node, port or registry host).
type doctorCheckDef struct {
	ID      string
	Group   string
	Timeout time.Duration
	Run     func(ctx context.Context) []doctorCheckResource
}

func (rt *Router) doctorDefs() []doctorCheckDef {
	httpPort, httpsPort := rt.doctorHTTPPort, rt.doctorHTTPSPort
	if httpPort == 0 {
		httpPort = defaultDoctorHTTPPort
	}
	if httpsPort == 0 {
		httpsPort = defaultDoctorHTTPSPort
	}
	one := func(id, group string, f func(ctx context.Context) doctorCheckResource) doctorCheckDef {
		return doctorCheckDef{ID: id, Group: group, Run: func(ctx context.Context) []doctorCheckResource {
			return []doctorCheckResource{f(ctx)}
		}}
	}
	many := func(id, group string, f func(ctx context.Context) []doctorCheckResource) doctorCheckDef {
		return doctorCheckDef{ID: id, Group: group, Run: f}
	}
	return []doctorCheckDef{
		one("docker", doctorGroupRuntime, rt.relabelEngine(rt.doctorCheckDocker)),
		one("docker_version", doctorGroupRuntime, rt.doctorCheckDockerVersion),
		many("runtime_cve", doctorGroupRuntime, rt.doctorCheckRuntimeCVE),
		one("docker_live_restore", doctorGroupRuntime, rt.doctorCheckLiveRestore),
		one("install_state", doctorGroupRuntime, rt.doctorCheckInstallState),
		one("env_dual_copy", doctorGroupRuntime, rt.doctorCheckEnvDualCopy),
		one("secret_refs", doctorGroupSecurity, rt.doctorCheckSecretRefs),
		one("cert_store", doctorGroupSecurity, rt.doctorCheckCertStore),
		many("update_available", doctorGroupRuntime, rt.doctorCheckUpdateAvailable),
		one("container_runtime", doctorGroupRuntime, rt.doctorCheckContainerRuntime),
		one("docker_guard", doctorGroupRuntime, rt.relabelEngine(rt.doctorCheckDockerGuard)),
		one("docker_privilege", doctorGroupRuntime, rt.relabelEngine(rt.doctorCheckDockerPrivilege)),
		one("container_hardening", doctorGroupRuntime, rt.doctorCheckHardeningNow),
		one("network_pool", doctorGroupRuntime, rt.doctorCheckNetworkPool),
		one("docker_orphans", doctorGroupRuntime, rt.doctorCheckOrphans),
		one("after_restore", doctorGroupRuntime, rt.doctorCheckAfterRestore),
		one("database_crash_loop", doctorGroupRuntime, rt.doctorCheckDatabaseCrashLoop),
		one("app_volume_owners", doctorGroupRuntime, rt.doctorCheckAppVolumeOwners),
		one("backup_retention", doctorGroupRuntime, rt.doctorCheckBackupRetention),
		one("container_log_rotation", doctorGroupRuntime, rt.doctorCheckLogRotation),
		one("docker_logrotate_conflict", doctorGroupRuntime, rt.doctorCheckLogrotateConflict),
		one("docker_log_readers", doctorGroupRuntime, rt.doctorCheckStaleLogReaders),
		one("dockerd_cpu", doctorGroupRuntime, rt.doctorCheckDockerdCPU),
		one("fd_headroom", doctorGroupRuntime, rt.doctorCheckFDHeadroom),
		many("host_readiness", doctorGroupHost, rt.doctorCheckHostReadiness),
		many(overcommitCheckID, doctorGroupHost, rt.doctorCheckOvercommit),

		one("disk_space", doctorGroupHost, func(context.Context) doctorCheckResource { return rt.doctorCheckDiskSpace() }),
		one("inodes", doctorGroupHost, rt.doctorCheckInodes),
		one("restore_points_disk", doctorGroupHost, rt.doctorCheckRestorePoints),
		one("docker_root_disk", doctorGroupHost, rt.doctorCheckDockerRootDisk),
		one("disk_hygiene", doctorGroupHost, rt.doctorCheckDiskHygiene),
		one("telemetry_budget", doctorGroupHost, rt.doctorCheckTelemetryBudget),
		one("outside_cleanup", doctorGroupHost, rt.doctorCheckOutsideCleanup),
		one("data_dir_writable", doctorGroupHost, func(context.Context) doctorCheckResource { return rt.doctorCheckDataDirWritable() }),
		one("ram", doctorGroupHost, func(context.Context) doctorCheckResource { return rt.doctorCheckRAM() }),
		one("host_pressure", doctorGroupHost, rt.doctorCheckHostPressure),
		one("host_swap", doctorGroupHost, rt.doctorCheckNoSwap),
		one("build_memory", doctorGroupHost, rt.doctorCheckBuildMemory),
		one("low_memory_host", doctorGroupHost, rt.doctorCheckLowMemory),
		one("old_platform", doctorGroupHost, rt.doctorCheckOldPlatform),
		one("build_driver", doctorGroupHost, rt.doctorCheckBuildDriver),
		one("build_runners_leftover", doctorGroupNodes, rt.doctorCheckBuildRunnersLeftover),
		one("personal_builder_owner", doctorGroupHost, rt.doctorCheckPersonalBuilders),
		one("build_queue", doctorGroupHost, rt.doctorCheckBuildQueue),
		one("build_placement", doctorGroupHost, rt.doctorCheckBuildPlacement),
		one("node_disk_budget", doctorGroupHost, rt.doctorCheckNodeDiskBudget),
		one("build_cache_budget", doctorGroupHost, rt.doctorCheckBuildCacheBudget),
		one("unit_protection", doctorGroupHost, func(ctx context.Context) doctorCheckResource { return rt.doctorCheckUnitProtection(ctx, time.Now()) }),
		one("hardware_health", doctorGroupHost, rt.doctorCheckHardware),
		one("cpu", doctorGroupHost, func(context.Context) doctorCheckResource { return rt.doctorCheckCPU() }),
		one("disk_io_latency", doctorGroupHost, func(context.Context) doctorCheckResource { return rt.doctorCheckDiskIOLatency() }),
		one("database", doctorGroupHost, rt.doctorCheckDatabase),
		one("database_alerts", doctorGroupHost, rt.doctorCheckDatabaseAlerts),
		one("database_audit_health", doctorGroupHost, func(context.Context) doctorCheckResource { return rt.doctorCheckDatabaseAudit() }),
		one("idle_footprint", doctorGroupHost, rt.doctorCheckIdleFootprint),

		one("port_http", doctorGroupNetwork, func(ctx context.Context) doctorCheckResource { return rt.doctorCheckPortCtx(ctx, httpPort) }),
		one("port_https", doctorGroupNetwork, func(ctx context.Context) doctorCheckResource { return rt.doctorCheckPortCtx(ctx, httpsPort) }),
		one("firewall", doctorGroupNetwork, func(ctx context.Context) doctorCheckResource { return doctorCheckFirewallCtx(ctx) }),
		many("network", doctorGroupNetwork, func(ctx context.Context) []doctorCheckResource {
			return rt.doctorRunNetworkChecks(ctx, httpPort, httpsPort)
		}),
		one("dns_resolver", doctorGroupNetwork, rt.doctorCheckResolver),
		one("dns_domains", doctorGroupNetwork, rt.doctorCheckDomainDNS),
		one("dashboard_https", doctorGroupNetwork, rt.doctorCheckDashboardHTTPS),
		one("ingress_peer", doctorGroupNetwork, func(context.Context) doctorCheckResource { return rt.doctorCheckIngressPeer() }),
		many("cloudflare_tunnel_origin", doctorGroupNetwork, rt.doctorCheckTunnelOrigin),
		many("ingress_reach", doctorGroupNetwork, func(context.Context) []doctorCheckResource { return doctorCheckIngressReach() }),
		many("registry", doctorGroupNetwork, rt.doctorCheckRegistryReachability),
		one("registry_mirror", doctorGroupNetwork, rt.doctorCheckMirrorReachability),
		many("dockerhub", doctorGroupNetwork, rt.doctorCheckDockerHub),
		many("cross_node_ingress", doctorGroupNetwork, rt.doctorCheckCrossNodeIngress),
		many("ingress_edge", doctorGroupNetwork, rt.doctorCheckIngressEdge),
		many("ingress_survives", doctorGroupNetwork, func(context.Context) []doctorCheckResource {
			return rt.doctorCheckIngressSurvives(time.Now())
		}),
		many("exposure", doctorGroupNetwork, rt.doctorCheckExposure),
		many("mesh_dns", doctorGroupNetwork, rt.doctorCheckMeshDNS),
		many("cloud", doctorGroupNetwork, rt.doctorCheckCloud),
		one("certificates", doctorGroupNetwork, rt.doctorCheckCertExpiry),
		one("certificate_budget", doctorGroupNetwork, rt.doctorCheckCertBudget),
		one("service_name_namespace", doctorGroupSecurity, rt.doctorCheckServiceNameNamespace),
		one("name_namespace_collision", doctorGroupSecurity, rt.doctorCheckNameNamespaceCollision),
		one("reachability", doctorGroupNetwork, rt.doctorCheckReachability),
		one("plugin_egress", doctorGroupSecurity, rt.doctorCheckPluginEgress),
		one("scanner_image", doctorGroupSecurity, rt.doctorCheckScannerImage),
		one("docker_registry_trust", doctorGroupSecurity, rt.doctorCheckDockerRegistryTrust),

		one("master_key_rotation", doctorGroupSecurity, rt.doctorCheckMasterKeyRotation),
		one("secret_binding", doctorGroupSecurity, rt.doctorCheckSecretBinding),
		one("stale_secrets", doctorGroupSecurity, rt.doctorCheckStaleSecrets),
		one("notification_channel_secrets", doctorGroupSecurity, rt.doctorCheckNotificationChannelSecrets),
		one("notification_channel_security_flags", doctorGroupSecurity, rt.doctorCheckNotificationChannelSecurityFlags),
		one("notify_reachable", doctorGroupSecurity, rt.doctorCheckNotifyReachable),
		one("secret_reveal_policy", doctorGroupSecurity, rt.doctorCheckSecretReveal),
		one("vault_legacy_paths", doctorGroupSecurity, rt.doctorCheckVaultLegacyPaths),
		one("legacy_tokens", doctorGroupSecurity, rt.doctorCheckLegacyTokens),
		one("git_connections", doctorGroupSecurity, rt.doctorCheckGitConnections),
		one("git_oauth_refresh", doctorGroupSecurity, rt.doctorCheckGitOAuthRefresh),
		one("token_hygiene", doctorGroupSecurity, rt.doctorCheckTokenHygiene),
		one("tokens_hygiene", doctorGroupSecurity, rt.doctorCheckTokensHygiene),
		one("approval_without_session", doctorGroupSecurity, rt.doctorCheckApprovalWithoutSession),
		one("data_dir_access", doctorGroupSecurity, rt.doctorCheckDataDirAccess),
		one("signature_pin", doctorGroupSecurity, func(context.Context) doctorCheckResource { return rt.doctorCheckReleaseSignature() }),
		many("addons", doctorGroupSecurity, rt.doctorCheckAddons),

		one("control_plane_backup", doctorGroupBackups, func(context.Context) doctorCheckResource { return rt.doctorCheckControlPlaneBackup() }),
		one("control_plane_dr", doctorGroupBackups, rt.doctorCheckControlPlaneDR),
		one("backup_freshness", doctorGroupBackups, rt.doctorCheckBackupFreshness),
		one("backup_drill", doctorGroupBackups, rt.doctorCheckBackupDrill),
		one("schedule_never_runs", doctorGroupBackups, rt.doctorCheckScheduleNeverRuns),

		many("nodes", doctorGroupNodes, rt.doctorCheckNodes),
		many("agent_version_skew", doctorGroupNodes, rt.doctorCheckAgentSkew),
		many("mesh", doctorGroupNodes, rt.doctorCheckMesh),

		many("gpus", doctorGroupHardware, rt.doctorCheckGPUs),
		many("gpu_placement", doctorGroupHardware, rt.doctorCheckGPUPlacement),
		many("nas_client_tools", doctorGroupHardware, rt.doctorCheckNASClientTools),
		many("kernel_modules", doctorGroupHardware, rt.doctorCheckKernelModules),
	}
}

func doctorCheckTimeout(def doctorCheckDef) time.Duration {
	if def.Timeout > 0 {
		return def.Timeout
	}
	return envDuration(envDoctorCheckTimeout, defaultDoctorCheckTimeout)
}

// runDoctorDef runs one check with its own deadline. A check that ignores
// ctx is abandoned at the deadline and reports unknown, so it can never
// block the page.
func runDoctorDef(ctx context.Context, def doctorCheckDef, log *slog.Logger) []doctorCheckResource {
	timeout := doctorCheckTimeout(def)
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	type outcome struct {
		res []doctorCheckResource
		err any
	}
	done := make(chan outcome, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				done <- outcome{err: r}
			}
		}()
		done <- outcome{res: def.Run(cctx)}
	}()
	var res []doctorCheckResource
	select {
	case o := <-done:
		if o.err != nil {
			log.Error("api: doctor check panicked", slog.String("check_id", def.ID), slog.Any("panic", o.err))
			res = []doctorCheckResource{{Code: def.ID, Name: def.ID, Status: doctorStatusUnknown, Message: "check crashed, see the control plane log"}}
		} else {
			res = o.res
		}
	case <-cctx.Done():
		log.Warn("api: doctor check timed out", slog.String("check_id", def.ID), slog.Duration("timeout", timeout))
		res = []doctorCheckResource{{Code: def.ID, Name: def.ID, Status: doctorStatusUnknown, Message: fmt.Sprintf("did not finish within %s", timeout)}}
	}
	for i := range res {
		res[i].CheckID = def.ID
		if res[i].Group == "" {
			res[i].Group = def.Group
		}
		if (res[i].Status == doctorStatusFail || res[i].Status == doctorStatusWarn) && (res[i].Class == "" || res[i].Status == doctorStatusFail) {
			res[i].Class = attention.DoctorClass(res[i].Code, res[i].Status)
			res[i].Tier, res[i].AttentionGroup = attention.Assess(attention.Signal{
				Kind: res[i].Code, Status: res[i].Status, Class: res[i].Class, Message: res[i].Message,
			})
		}
	}
	return res
}

// runDoctorDefs runs defs concurrently and calls emit once per finished
// def, in completion order. emit is serialized.
func (rt *Router) runDoctorDefs(ctx context.Context, defs []doctorCheckDef, emit func(def doctorCheckDef, res []doctorCheckResource)) {
	sem := make(chan struct{}, doctorParallelism)
	var wg sync.WaitGroup
	var mu sync.Mutex
	for _, def := range defs {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			res := runDoctorDef(ctx, def, rt.logger)
			mu.Lock()
			defer mu.Unlock()
			emit(def, res)
		}()
	}
	wg.Wait()
}

// runDoctorChecks is the one report the API, the CLI and the dashboard share.
func (rt *Router) runDoctorChecks(ctx context.Context) systemDoctorResponse {
	defs := rt.doctorDefs()
	order := make(map[string]int, len(defs))
	for i, d := range defs {
		order[d.ID] = i
	}
	type batch struct {
		idx int
		res []doctorCheckResource
	}
	var batches []batch
	rt.runDoctorDefs(ctx, defs, func(d doctorCheckDef, res []doctorCheckResource) {
		batches = append(batches, batch{order[d.ID], res})
	})
	sort.Slice(batches, func(i, j int) bool { return batches[i].idx < batches[j].idx })
	checks := []doctorCheckResource{}
	for _, b := range batches {
		checks = append(checks, b.res...)
	}
	rt.attachDoctorFixes(ctx, checks)
	checks, hidden := splitMacVMChecks(checks)
	return systemDoctorResponse{OK: doctorAllOK(checks), Checks: checks, NotApplicable: hidden}
}

func doctorAllOK(checks []doctorCheckResource) bool {
	for _, c := range checks {
		if c.Status == doctorStatusFail {
			return false
		}
	}
	return true
}

// attachDoctorFixes stamps FixID and FixKind on every failing check that has a typed fix.
func (rt *Router) attachDoctorFixes(ctx context.Context, checks []doctorCheckResource) {
	if rt.fixit.store == nil {
		return
	}
	fctx, cancel := context.WithTimeout(ctx, doctorFixLookupTimeout)
	defer cancel()
	views, err := rt.fixitEngine().List(fctx, "", false)
	if err != nil {
		rt.logger.Warn("api: doctor could not look up fixes", slog.String("error", err.Error()))
		return
	}
	for i := range checks {
		if checks[i].Status != doctorStatusFail && checks[i].Status != doctorStatusWarn {
			continue
		}
		for _, v := range views {
			if v.ServesCode(checks[i].Code) && v.Failing {
				checks[i].FixID, checks[i].FixKind = v.ID, string(v.Kind)
				break
			}
		}
	}
}

func doctorStreamResource(*http.Request) string { return "" }

type doctorDefResource struct {
	ID    string `json:"id"`
	Group string `json:"group"`
}

// handleListDoctorChecks lists the registered checks without running them.
func (rt *Router) handleListDoctorChecks(w http.ResponseWriter, _ *http.Request) {
	defs := rt.doctorDefs()
	out := make([]doctorDefResource, len(defs))
	for i, d := range defs {
		out[i] = doctorDefResource{ID: d.ID, Group: d.Group}
	}
	writeJSON(w, http.StatusOK, map[string]any{"checks": out})
}

// handleRunDoctorCheck re-runs one check, the Re-check button's backend.
func (rt *Router) handleRunDoctorCheck(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	for _, d := range rt.doctorDefs() {
		if d.ID != id {
			continue
		}
		filter, err := rt.doctorFilterFor(r)
		if err != nil {
			rt.internalError(w, "api: doctor check: filter", err)
			return
		}
		res := runDoctorDef(r.Context(), d, rt.logger)
		rt.attachDoctorFixes(r.Context(), res)
		res, hidden := splitMacVMChecks(filter.keep(res))
		writeJSON(w, http.StatusOK, map[string]any{"id": d.ID, "checks": res, "not_applicable": hidden})
		return
	}
	writeError(w, http.StatusNotFound, "unknown doctor check")
}

// doctorStreamEvent is one SSE message: a finished check, or the closing summary.
type doctorStreamEvent struct {
	Type   string                `json:"type"`
	ID     string                `json:"id,omitempty"`
	Checks []doctorCheckResource `json:"checks,omitempty"`
	OK     *bool                 `json:"ok,omitempty"`
	Total  int                   `json:"total,omitempty"`
	// NotApplicable mirrors systemDoctorResponse for a finished check.
	NotApplicable []doctorCheckResource `json:"not_applicable,omitempty"`
}

// handleStreamDoctor streams each check as it finishes so the page paints
// early. Fixes are attached in a final "fixes" event after the slow checks.
func (rt *Router) handleStreamDoctor(w http.ResponseWriter, r *http.Request) {
	flusher, ok := startSSE(w)
	if !ok {
		return
	}
	send := func(ev doctorStreamEvent) {
		writeSSEJSON(w, ev)
		flusher.Flush()
	}
	if rt.demo != nil {
		demo := demoDoctorReport()
		send(doctorStreamEvent{Type: "check", ID: "demo", Checks: demo.Checks})
		send(doctorStreamEvent{Type: "done", OK: &demo.OK})
		return
	}
	filter, ferr := rt.doctorFilterFor(r)
	if ferr != nil {
		rt.logger.Error("api: doctor stream: filter", slog.String("error", ferr.Error()))
		okAll := false
		send(doctorStreamEvent{Type: "done", OK: &okAll})
		return
	}
	defs := rt.doctorDefs()
	// Total counts registered checks, which name nothing; hidden results are
	// dropped from each event below.
	send(doctorStreamEvent{Type: "start", Total: len(defs)})
	var all []doctorCheckResource
	// The overall flag names nothing, so it covers hidden checks too, as in GET.
	okAll := true
	rt.runDoctorDefs(r.Context(), defs, func(d doctorCheckDef, res []doctorCheckResource) {
		kept, hidden := splitMacVMChecks(res)
		okAll = okAll && doctorAllOK(kept)
		kept, hidden = filter.keep(kept), filter.keep(hidden)
		all = append(all, kept...)
		send(doctorStreamEvent{Type: "check", ID: d.ID, Checks: kept, NotApplicable: hidden})
	})
	rt.attachDoctorFixes(r.Context(), all)
	fixed := make([]doctorCheckResource, 0)
	for _, c := range all {
		if c.FixID != "" {
			fixed = append(fixed, c)
		}
	}
	send(doctorStreamEvent{Type: "fixes", Checks: fixed})
	send(doctorStreamEvent{Type: "done", OK: &okAll})
}

func writeSSEJSON(w http.ResponseWriter, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		slog.Default().Error("api: marshal doctor event failed", slog.String("error", err.Error()))
		return
	}
	_, _ = fmt.Fprintf(w, "data: %s\n\n", data)
}
