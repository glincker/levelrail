package api

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"

	"github.com/glincker/levelrail/internal/agentaddr"
	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/fixit"
	"github.com/glincker/levelrail/internal/network"
	"github.com/glincker/levelrail/internal/serverready"
	"github.com/glincker/levelrail/internal/store"
)

// settingAgentAdvertiseHost overrides APP_AGENT_ADVERTISE_HOST without a restart.
const settingAgentAdvertiseHost = agentaddr.SettingHost

// FixitStore is the persistence the fix engine needs; *store.DB satisfies it.
type FixitStore interface {
	RecentFixitAttempts(ctx context.Context, fixID, subject string, limit int) ([]store.FixitAttempt, error)
	CountFixitAttemptsSince(ctx context.Context, fixID string, since time.Time) (int, error)
	RecordFixitAttempt(ctx context.Context, a store.FixitAttempt) error
	GetFixitSetting(ctx context.Context, key string) (string, bool, error)
	SetFixitSetting(ctx context.Context, key, value, actor string, now time.Time) error
}

type fixitState struct {
	store    FixitStore
	once     sync.Once
	engine   *fixit.Engine
	override atomic.Pointer[string]
	observed atomic.Pointer[edgeDetection]
	// addrMu serializes changes of the agent address and its history.
	addrMu sync.Mutex
	// logLimit lets one log limit rollout run at a time.
	logLimit sync.Mutex
	// overdue lets one late backup sweep run at a time.
	overdue sync.Mutex
	// env is injectable for tests; nil reads the real host.
	host func() fixit.HostEnv
}

// WithFixit enables the fix-it engine routes and the DB-backed advertise host.
func WithFixit(s FixitStore) Option {
	return func(rt *Router) { rt.fixit.store = s }
}

type fixitCtxKey struct{}

func withRequestHost(ctx context.Context, host string) context.Context {
	return context.WithValue(ctx, fixitCtxKey{}, host)
}

// advertiseHost is the address agents dial: the saved setting first, then the env value.
func (rt *Router) advertiseHost() string {
	if p := rt.fixit.override.Load(); p != nil {
		if *p != "" {
			return *p
		}
		return rt.doctorAgentAdvertiseHost
	}
	v := ""
	if rt.fixit.store != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if s, ok, err := rt.fixit.store.GetFixitSetting(ctx, settingAgentAdvertiseHost); err == nil && ok {
			v = s
		}
	}
	rt.fixit.override.Store(&v)
	if v != "" {
		return v
	}
	return rt.doctorAgentAdvertiseHost
}

type fixitAttemptStore struct{ s FixitStore }

func (a fixitAttemptStore) RecentAttempts(ctx context.Context, id, subject string, limit int) ([]fixit.Attempt, error) {
	rows, err := a.s.RecentFixitAttempts(ctx, id, subject, limit)
	if err != nil {
		return nil, err
	}
	out := make([]fixit.Attempt, 0, len(rows))
	for _, r := range rows {
		out = append(out, fixit.Attempt{FixID: r.FixID, Subject: r.Subject, At: r.At, Actor: r.Actor,
			Outcome: fixit.OutcomeStatus(r.Outcome), Detail: r.Detail, Fingerprint: r.Fingerprint})
	}
	return out, nil
}

func (a fixitAttemptStore) CountAttemptsSince(ctx context.Context, id string, since time.Time) (int, error) {
	return a.s.CountFixitAttemptsSince(ctx, id, since)
}

func (a fixitAttemptStore) RecordAttempt(ctx context.Context, at fixit.Attempt) error {
	return a.s.RecordFixitAttempt(ctx, store.FixitAttempt{FixID: at.FixID, Subject: at.Subject, At: at.At,
		Actor: at.Actor, Outcome: string(at.Outcome), Detail: at.Detail, Fingerprint: at.Fingerprint})
}

func (rt *Router) fixitEngine() *fixit.Engine {
	rt.fixit.once.Do(func() {
		maxPer := rt.runtimeSettings.Limit(context.Background(), runtimesettings.KeyFixitMaxPerHour)
		e := fixit.NewEngine(fixitAttemptStore{rt.fixit.store}, fixit.WithMaxPerHour(maxPer))
		for _, f := range rt.fixitFixes() {
			if err := e.Register(f); err != nil {
				rt.logger.Error("api: register fix failed", "error", err.Error())
			}
		}
		rt.fixit.engine = e
	})
	return rt.fixit.engine
}

func (rt *Router) meshCheck(id string) func(context.Context) (fixit.CheckState, error) {
	return func(context.Context) (fixit.CheckState, error) {
		for _, c := range network.ReadinessChecks(rt.meshReadinessEnv(rt.mesh != nil)) {
			if c.ID == id {
				return fixit.CheckState{Failing: c.Status != network.CheckPass, Detail: c.Detail}, nil
			}
		}
		return fixit.CheckState{}, errors.New("check not found: " + id)
	}
}

func (rt *Router) fixitFixes() []fixit.Fix {
	hostFn := rt.fixit.host
	if hostFn == nil {
		reader := fixit.SystemHostReader()
		hostFn = func() fixit.HostEnv { return fixit.DetectHostEnv(reader) }
	}
	unit := "levelrail"
	if rt.brand != nil {
		unit = strings.ToLower(rt.brand.ShortName)
	}
	return append(append(append(append(rt.settingsFixes(), rt.certRenewFix()), rt.housekeepingFixes()...), rt.nextjsFixes()...), []fixit.Fix{
		fixit.PublicAddressFix(fixit.PublicAddressDeps{
			Check:      rt.meshCheck(network.CheckPublicAddress),
			Candidates: rt.addressCandidates,
			Save:       rt.changeAgentHost,
		}),
		fixit.WireGuardPrivilegeFix(fixit.WireGuardDeps{Check: rt.meshCheck(network.CheckWireGuard), Host: hostFn, FallbackUnit: unit}),
		fixit.UDPPortFix(fixit.UDPPortDeps{
			Check: rt.meshCheck(network.CheckUDPPort), Port: network.DefaultListenPort,
			Holder: func(ctx context.Context, port int) (fixit.PortHolder, bool) {
				l, ok := serverready.HostUDPHolder(ctx, port)
				return fixit.PortHolder{Process: l.Process, PID: l.PID, Container: l.Container}, ok
			},
		}),
		fixit.DiskFix(fixit.DiskDeps{
			Free:            rt.fixitDiskFree,
			Reclaimable:     rt.fixitDiskReclaimable,
			Prune:           rt.fixitPrune,
			WarnFreePercent: envFloat("APP_FIXIT_DISK_FREE_PERCENT", 10),
		}),
		fixit.NetworkPoolFix(fixit.NetworkPoolDeps{
			Usage: func(ctx context.Context) (bool, int, int, error) {
				_, _, pool, err := rt.networkInventory(ctx)
				return pool.Enabled, pool.InUse, pool.Capacity, err
			},
			Orphans:     rt.orphanNetworkNames,
			Prune:       rt.pruneOrphanNetworks,
			WarnPercent: networkPoolWarnPercent,
			PoolEnv:     docker.EnvNetworkPool,
		}),
		fixit.ControlPlaneBackupFix(fixit.BackupDeps{
			Check: func(context.Context) (fixit.CheckState, error) {
				c := rt.doctorCheckControlPlaneBackup()
				return fixit.CheckState{Failing: c.Status == doctorStatusWarn, Detail: c.Message}, nil
			},
			Create: rt.fixitCreateBackup,
		}),
		fixit.GuidedCheckFix(fixit.GuidedDeps{
			ID: "backup.drill.failing", CheckID: "backup_drill", Subject: "backup",
			Title: "Fix the failing restore drill",
			Why:   "A backup that cannot be restored is not a backup. The latest drill of at least one database or volume failed.",
			Risk:  fixit.RiskSafe,
			Check: rt.backupDrillFinding,
		}),
		rt.openWebPortsFix(),
		rt.databasePoolerFix(),
		rt.proxyInstallFix(),
		rt.logRotationFix(),
		rt.overdueBackupsFix(),
		rt.swapFix(hostFn),
		rt.sysctlFix(hostFn),
		timeSyncFix(hostFn),
		rt.buildQueueFix(),
		rt.dualCopyFix(),
	}...)
}

func (rt *Router) backupDrillFinding(ctx context.Context) (fixit.Finding, error) {
	failed, err := rt.latestFailedDrills(ctx)
	if err != nil {
		return fixit.Finding{}, err
	}
	if len(failed) == 0 {
		return fixit.Finding{Detail: "the latest restore drill of every resource passed"}, nil
	}
	exists, err := rt.targetExists(ctx)
	if err != nil {
		return fixit.Finding{}, err
	}
	sum := backup.SummarizeDrillFailures(failed, exists)
	reason := backup.ClassifyDrillFailure(failed[0].Error).Guidance
	if len(sum.Real) > 0 {
		reason = backup.ClassifyDrillFailure(sum.Real[0].Error).Guidance
	}
	return fixit.Finding{Failing: true, Detail: sum.Detail(), Reason: reason}, nil
}

func (rt *Router) fixitCreateBackup(ctx context.Context) (string, error) {
	if rt.cpBackups == nil {
		return "", fixit.ErrCannotFixHere
	}
	info, err := rt.cpBackups.Create(ctx)
	if err != nil {
		return "", err
	}
	return info.Name, nil
}

func (rt *Router) addressCandidates(ctx context.Context) []fixit.Option {
	var out []fixit.Option
	seen := map[string]bool{}
	add := func(v, label string) {
		if v != "" && !seen[v] && fixit.ValidAdvertiseHost(v) == nil {
			seen[v] = true
			out = append(out, fixit.Option{Value: v, Label: label})
		}
	}
	if h, _ := ctx.Value(fixitCtxKey{}).(string); h != "" {
		host := h
		if sh, _, err := net.SplitHostPort(h); err == nil {
			host = sh
		}
		add(host, host+" (the address you opened this page with)")
	}
	addrs, _ := net.InterfaceAddrs()
	var private []string
	for _, a := range addrs {
		p, err := netip.ParsePrefix(a.String())
		if err != nil || !p.Addr().IsGlobalUnicast() || p.Addr().Is6() {
			continue
		}
		if p.Addr().IsPrivate() {
			private = append(private, p.Addr().String())
			continue
		}
		add(p.Addr().String(), p.Addr().String()+" (public interface address)")
	}
	for _, ip := range private {
		add(ip, ip+" (private network address)")
	}
	return out
}

func (rt *Router) fixitDiskFree(context.Context) (int64, int64, error) {
	return statfsBytes(rt.dataDir)
}

func (rt *Router) fixitReclaimable(ctx context.Context) (fixit.DiskReclaim, error) {
	var r fixit.DiskReclaim
	if rt.janitor != nil {
		var err error
		if r.Items, err = rt.janitorReclaimPlan(ctx); err != nil {
			return r, err
		}
		r.Planned = true
	} else if rt.dockerDiskUsage != nil {
		u, err := rt.dockerDiskUsage.DiskUsage(ctx)
		if err != nil {
			return r, err
		}
		r.ContainersBytes, r.ImagesBytes = u.ContainersReclaimableBytes, u.ImagesReclaimableBytes
		r.BuildCacheBytes = u.BuildCacheReclaimableBytes
		// Mirrors fixitPrune: containers and volumes are only removed by the janitor and its policy.
		r.ContainersBytes = 0
	}
	if names, err := rt.orphanNetworkNames(ctx); err == nil {
		r.OrphanNetworks = names
	}
	return r, nil
}

// fixitDiskReclaimable drops the networks fixitPrune leaves alone without a janitor.
func (rt *Router) fixitDiskReclaimable(ctx context.Context) (fixit.DiskReclaim, error) {
	r, err := rt.fixitReclaimable(ctx)
	if rt.janitor == nil {
		r.OrphanNetworks = nil
	}
	return r, err
}

// imageCachePruner is the part of a Docker client that cannot lose app data.
type imageCachePruner interface {
	PruneDanglingImagesKeeping(ctx context.Context, protected []string) (docker.PruneImagesResult, error)
	PruneBuildCache(ctx context.Context) (docker.PruneBuildCacheResult, error)
}

var _ imageCachePruner = (*docker.Client)(nil)

// fixitPrune runs the janitor, whose policy holds the volume opt-in. Without
// one it removes only unused images and build cache.
func (rt *Router) fixitPrune(ctx context.Context) (int64, error) {
	if rt.janitor != nil {
		freed, err := rt.janitorDiskFix(ctx)
		_, _ = rt.pruneOrphanNetworks(ctx)
		if why := rt.orphanReaper.Held(); err == nil && freed == 0 && why != "" {
			return 0, errors.New(why)
		}
		return freed, err
	}
	p, ok := rt.dockerPruner.(imageCachePruner)
	if !ok {
		return 0, fixit.ErrCannotFixHere
	}
	protected, err := rt.stoppedAppImages(ctx)
	if err != nil {
		return 0, err
	}
	var images docker.PruneImagesResult
	var imagesErr error
	if why := rt.orphanReaper.AskNow(ctx).Held; why != "" {
		imagesErr = errors.New("images kept: " + why)
	} else {
		images, imagesErr = p.PruneDanglingImagesKeeping(ctx, protected)
	}
	cache, cacheErr := p.PruneBuildCache(ctx)
	freed := int64(images.ReclaimedBytes + cache.ReclaimedBytes) //nolint:gosec // byte counts fit int64
	return freed, errors.Join(imagesErr, cacheErr)
}

// fixitPruneOrphans also removes empty orphan networks, which the orphans check counts.
func (rt *Router) fixitPruneOrphans(ctx context.Context) (int64, error) {
	freed, err := rt.fixitPrune(ctx)
	if err == nil && rt.janitor == nil {
		_, _ = rt.pruneOrphanNetworks(ctx)
	}
	return freed, err
}

func (rt *Router) orphanNetworkNames(ctx context.Context) ([]string, error) {
	_, views, _, err := rt.networkInventory(ctx)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, v := range views {
		if v.Removable {
			out = append(out, v.Name)
		}
	}
	return out, nil
}

func (rt *Router) pruneOrphanNetworks(ctx context.Context) ([]string, error) {
	admin, views, _, err := rt.networkInventory(ctx)
	if err != nil {
		return nil, err
	}
	var removed []string
	if rt.orphanReaper.Held() != "" {
		return removed, nil
	}
	for _, v := range views {
		if !v.Removable {
			continue
		}
		if ok, err := admin.RemoveNetworkIfEmpty(ctx, v.Name); err == nil && ok {
			removed = append(removed, v.Name)
		}
	}
	return removed, nil
}

func (rt *Router) fixitReady(w http.ResponseWriter) bool {
	if rt.fixit.store == nil {
		writeError(w, http.StatusNotImplemented, "the fix-it engine is not configured on this control plane")
		return false
	}
	return true
}

func (rt *Router) handleListFixes(w http.ResponseWriter, r *http.Request) {
	if !rt.fixitReady(w) {
		return
	}
	ctx := rt.withDualCopyViewer(rt.withOverdueViewer(rt.withAccessRequest(withRequestHost(r.Context(), r.Host), r), r), r)
	views, err := rt.fixitEngine().List(ctx, r.URL.Query().Get("subject"), r.URL.Query().Get("all") == "1")
	if err != nil {
		rt.internalError(w, "api: list fixes failed", err)
		return
	}
	for i := range views {
		rt.redactOverdueAttempts(r, &views[i])
	}
	writeJSON(w, http.StatusOK, map[string]any{"fixes": views})
}

func (rt *Router) handlePreviewFix(w http.ResponseWriter, r *http.Request) {
	if !rt.fixitReady(w) {
		return
	}
	v, err := rt.fixitEngine().Preview(rt.withDualCopyViewer(rt.withOverdueViewer(rt.withAccessRequest(withRequestHost(r.Context(), r.Host), r), r), r), r.PathValue("id"))
	if errors.Is(err, fixit.ErrUnknownFix) {
		writeError(w, http.StatusNotFound, "unknown fix")
		return
	}
	if err != nil {
		rt.internalError(w, "api: preview fix failed", err)
		return
	}
	rt.redactOverdueAttempts(r, &v)
	writeJSON(w, http.StatusOK, v)
}

type applyFixRequest struct {
	Params map[string]string `json:"params"`
	// Confirm must be true to run a fix that deletes data.
	Confirm bool `json:"confirm"`
}

const fixConfirmMessage = `this fix can delete stopped containers, anonymous volumes or orphaned Docker data, send "confirm": true to run it`

func (rt *Router) handleApplyFix(w http.ResponseWriter, r *http.Request) {
	if !rt.fixitReady(w) {
		return
	}
	var req applyFixRequest
	if r.ContentLength != 0 {
		if !decodeReqLimit(w, r, &req, 1<<16) {
			return
		}
	}
	actorType, actorID, actor, _ := rt.currentActor(r)
	ctx := withFixitActor(rt.withAccessRequest(withRequestHost(r.Context(), r.Host), r), actorType, actorID, actor)
	// Checked before the engine so a stale review is refused and not recorded as a failed attempt.
	if r.PathValue("id") == accessFixID {
		_, s, serr := rt.accessSuggestionFor(ctx)
		if serr == nil && len(s.Changes) > 0 {
			serr = matchAccessSuggestion(s, req.Params[accessSuggestionParam])
		}
		if serr != nil {
			rt.writeAccessError(w, "api: apply fix failed", serr)
			return
		}
	}
	if r.PathValue("id") == fixit.LogLimitFixID {
		if !rt.fixit.logLimit.TryLock() {
			writeError(w, http.StatusConflict, "this fix is already running")
			return
		}
		defer rt.fixit.logLimit.Unlock()
		// A closed client must not stop a rollout halfway or lose its record; the fix bounds itself.
		ctx = context.WithoutCancel(ctx)
		if rt.refuseLogLimitRequest(ctx, w, req.Params) {
			return
		}
	}
	var overdueSummary string
	if r.PathValue("id") == fixit.OverdueBackupsFixID {
		if !rt.fixit.overdue.TryLock() {
			writeError(w, http.StatusConflict, "this fix is already running")
			return
		}
		defer rt.fixit.overdue.Unlock()
		// A closed client must not abort a backup halfway or lose the record.
		ctx = context.WithValue(rt.withOverdueViewer(context.WithoutCancel(ctx), r), overdueReportKey{}, &overdueSummary)
	}
	if r.PathValue("id") == fixit.DualCopyFixID {
		// A closed client must not stop the removals halfway.
		ctx = rt.withDualCopyViewer(context.WithoutCancel(ctx), r)
	}
	apply := rt.fixitEngine().Apply
	if req.Confirm {
		apply = rt.fixitEngine().ApplyConfirmed
	}
	res, err := apply(ctx, r.PathValue("id"), actor, req.Params)
	if errors.Is(err, fixit.ErrConfirmRequired) {
		writeError(w, http.StatusBadRequest, fixConfirmMessage)
		return
	}
	if errors.Is(err, fixit.ErrUnknownFix) {
		writeError(w, http.StatusNotFound, "unknown fix")
		return
	}
	if err != nil {
		rt.internalError(w, "api: apply fix failed", err)
		return
	}
	if overdueSummary != "" && res.Outcome == fixit.OutcomeFixed {
		res.Detail = overdueSummary
	}
	writeJSON(w, http.StatusOK, res)
}

func timeSyncFix(hostFn func() fixit.HostEnv) fixit.Fix {
	return fixit.TimeSyncFix(fixit.TimeSyncDeps{
		Host: hostFn,
		GOOS: runtime.GOOS,
		Exec: func(ctx context.Context, argv ...string) ([]byte, error) {
			return runHostCommand(ctx, dashboardURLProbeTimeout, argv...)
		},
	})
}

// runHostCommand returns stdout, and puts stderr in the error so the operator sees why it failed.
func runHostCommand(ctx context.Context, limit time.Duration, argv ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	out, err := exec.CommandContext(ctx, argv[0], argv[1:]...).Output() // #nosec G204 -- fixed argv, no shell
	var exit *exec.ExitError
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return out, fmt.Errorf("%s did not finish within %s: %w", argv[0], limit, ctx.Err())
	case errors.As(err, &exit) && len(exit.Stderr) > 0:
		return out, fmt.Errorf("%w: %s", err, strings.TrimSpace(string(exit.Stderr)))
	}
	return out, err
}
