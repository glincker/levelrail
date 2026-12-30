package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"regexp"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/dbbranch"
	"github.com/glincker/levelrail/internal/dbschema"
	"github.com/glincker/levelrail/internal/dbviewer"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/scheduledtask"
	"github.com/glincker/levelrail/internal/secretmask"
	appspec "github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

const (
	rehearsalPoll           = 2 * time.Second
	rehearsalCleanupTimeout = 2 * time.Minute
	// rehearsalOutputBytes is how much of the end of the output is kept, where a failure states its cause.
	rehearsalOutputBytes = 64 << 10
)

// rehearsalIsolator makes a network without a gateway. A runtime without it cannot run a rehearsal.
type rehearsalIsolator interface {
	CheckHostIsolation(ctx context.Context) error
	EnsureIsolatedNetwork(ctx context.Context, name string, opts docker.IsolatedNetworkOptions) (string, bool, error)
}

type rehearsalJob struct {
	rt       *Router
	store    migrationRehearsalStore
	builder  debugCopyBuilder
	runtime  docker.Runtime
	isolator rehearsalIsolator
	row      store.MigrationRehearsal
	service  store.DesiredService
	copyID   string
	argv     []string
	skipEnv  []string
	timeout  time.Duration
	// total bounds everything before the cleanup, such as an image pull that hangs.
	total time.Duration
	// copyHost names a copy that is not a database branch, and body replaces execute for such a run.
	copyHost string
	body     func(context.Context) error

	containerID   string
	containerName string
	mask          *secretmask.Registry
}

// rehearsalError carries a reason that is safe to show. Other errors are logged and shown as a fixed text.
type rehearsalError struct{ reason string }

func (e *rehearsalError) Error() string { return e.reason }

func rehearsalRefusal(format string, args ...any) error {
	return &rehearsalError{reason: fmt.Sprintf(format, args...)}
}

func (j *rehearsalJob) run(ctx context.Context) {
	defer j.rt.cleanupRehearsal(ctx, j.runtime, j.builder, j.row)
	defer func() {
		// A panic here would end the control plane and leave the copy behind.
		if p := recover(); p != nil {
			j.rt.logger.Error("api: migration rehearsal panicked", slog.Any("panic", p), slog.String("name", j.row.AppName))
			j.finish(ctx, errors.New("panic"))
		}
	}()
	runCtx, cancel := context.WithTimeout(ctx, j.total)
	defer cancel()
	body := j.body
	if body == nil {
		body = j.execute
	}
	err := body(runCtx)
	if err != nil && errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		err = rehearsalRefusal("the rehearsal did not finish within %s", j.total)
	}
	// A cancelled run still saves its result.
	j.finish(context.WithoutCancel(ctx), err)
}

func (j *rehearsalJob) finish(ctx context.Context, err error) {
	if err != nil {
		var safe *rehearsalError
		j.row.Status, j.row.Reason = store.MigrationRehearsalError, "the rehearsal could not be completed; the control plane log has the cause"
		if errors.As(err, &safe) {
			j.row.Reason = safe.reason
		} else {
			j.rt.logger.Error("api: migration rehearsal failed", slog.String("error", err.Error()), slog.String("name", j.row.AppName), slog.String("id", j.row.ID))
		}
	}
	j.row.FinishedAt = store.MigrationRehearsalTime(time.Now())
	j.rt.auditRehearsal(ctx, nil, auditActionRehearsalFinish, j.row)
	if err := j.store.UpdateMigrationRehearsal(ctx, j.row); err != nil && !errors.Is(err, store.ErrMigrationRehearsalNotFound) {
		j.rt.logger.Error("api: migration rehearsal: save result failed", slog.String("error", err.Error()), slog.String("id", j.row.ID))
	}
}

func (j *rehearsalJob) execute(ctx context.Context) error {
	if err := j.waitForCopy(ctx); err != nil {
		return err
	}
	j.row.Status = store.MigrationRehearsalRunning
	if err := j.store.UpdateMigrationRehearsal(ctx, j.row); err != nil {
		return fmt.Errorf("mark running: %w", err)
	}
	copyDB, err := j.runtime.InspectByName(ctx, databaseContainerName(j.row.BranchName))
	if err != nil {
		return fmt.Errorf("inspect copy: %w", err)
	}
	if copyDB == nil || !copyDB.Running {
		return rehearsalRefusal("the copy of the database is not running")
	}
	before, postgres := j.schema(ctx, copyDB.ID)
	if err := j.startContainer(ctx, copyDB); err != nil {
		return err
	}
	if err := j.migrate(ctx); err != nil {
		return err
	}
	// Something may have attached either container while the command ran, so its result is not trusted.
	if err := j.checkIsolation(ctx); err != nil {
		return err
	}
	j.addSchemaDiff(ctx, copyDB.ID, before, postgres)
	return nil
}

// addSchemaDiff records what changed in the copy, or says that it could not be read.
func (j *rehearsalJob) addSchemaDiff(ctx context.Context, containerID string, before *dbschema.Snapshot, postgres bool) {
	if !postgres {
		return
	}
	var after *dbschema.Snapshot
	if before != nil {
		after, _ = j.schema(ctx, containerID)
	}
	if after == nil {
		if j.row.Reason == "" {
			j.row.Reason = "the schema of the copy could not be read, so the schema changes are not known"
		}
		return
	}
	body, err := json.Marshal(dbschema.Diff(*before, *after))
	if err != nil {
		j.rt.logger.Warn("api: migration rehearsal: encode schema diff failed", slog.String("error", err.Error()), slog.String("id", j.row.ID))
		return
	}
	j.row.SchemaDiff = string(body)
}

// waitForCopy returns once the branch worker finished. A masked copy is ready only after its rules ran.
func (j *rehearsalJob) waitForCopy(ctx context.Context) error {
	bs, ok := j.rt.databases.(branchAPIStore)
	if !ok {
		return errors.New("store has no branch support")
	}
	ctx, cancel := context.WithTimeout(ctx, j.rt.runtimeSettings.Duration(ctx, runtimesettings.KeyBranchesCloneTimeout)+rehearsalCleanupTimeout)
	defer cancel()
	for {
		b, err := bs.GetDatabaseBranch(ctx, j.row.BranchName)
		switch {
		case errors.Is(err, store.ErrDatabaseBranchNotFound):
			return rehearsalRefusal("the copy of the database was deleted before the migration ran")
		case err != nil && ctx.Err() == nil:
			return fmt.Errorf("load copy state: %w", err)
		case err == nil && b.State == dbbranch.StateReady:
			return nil
		case err == nil && b.State == dbbranch.StateFailed:
			return rehearsalRefusal("the database could not be copied: %s", b.StateReason)
		}
		select {
		case <-ctx.Done():
			return rehearsalRefusal("copying the database took too long")
		case <-time.After(rehearsalPoll):
		}
	}
}

// schema reads the PostgreSQL catalog of the copy; postgres is false for engines without a schema report.
func (j *rehearsalJob) schema(ctx context.Context, containerID string) (snapshot *dbschema.Snapshot, postgres bool) {
	name := j.row.BranchName
	if name == "" {
		name = j.row.DatabaseName
	}
	d, err := j.rt.databases.GetDesiredDatabase(ctx, name)
	if err != nil || d.Engine != store.EnginePostgres {
		return nil, false
	}
	timeout := time.Duration(j.rt.runtimeSettings.Int(ctx, runtimesettings.KeyDatabasesSchemaDiffTimeoutSeconds)) * time.Second
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	limits := j.rt.databaseViewerLimits(ctx)
	limits.Timeout = timeout
	snap, err := dbschema.Read(ctx, dbviewer.Target{
		Exec: j.runtime, ContainerID: containerID, Dialect: dbviewer.DialectPostgres, Limits: limits,
		SuperuserReads: j.rt.runtimeSettings.ExplorerSuperuserReads(ctx),
	}, j.rt.runtimeSettings.Int(ctx, runtimesettings.KeyDatabasesSchemaDiffMaxObjects))
	if err != nil {
		j.rt.logger.Warn("api: migration rehearsal: read schema failed", slog.String("error", err.Error()), slog.String("id", j.row.ID))
		return nil, true
	}
	return &snap, true
}

var rehearsalSuffix = regexp.MustCompile(`^[0-9a-f]{12}$`)

func rehearsalNetworkPrefix(builder debugCopyBuilder) string {
	return builder.DebugCopyPrefix() + "net-"
}

func rehearsalNetwork(builder debugCopyBuilder, id string) string {
	return rehearsalNetworkPrefix(builder) + strings.TrimPrefix(id, rehearsalIDPrefix)
}

func isRehearsalBranch(name string) bool {
	suffix, ok := strings.CutPrefix(name, rehearsalBranchPrefix)
	return ok && rehearsalSuffix.MatchString(suffix)
}

// startContainer starts the image idle, on a new network without a gateway that holds only the copy.
func (j *rehearsalJob) startContainer(ctx context.Context, copyDB *docker.ContainerState) error {
	spec, err := j.containerSpec(ctx)
	if err != nil {
		return err
	}
	network := rehearsalNetwork(j.builder, j.row.ID)
	_, created, err := j.isolator.EnsureIsolatedNetwork(ctx, network, docker.IsolatedNetworkOptions{Internal: true, Pooled: true, NoHostAccess: true})
	if err != nil {
		return fmt.Errorf("create isolated network: %w", err)
	}
	if !created {
		return fmt.Errorf("network %q already exists", network)
	}
	if err := j.connectCopy(ctx, network, copyDB.ID); err != nil {
		return fmt.Errorf("connect copy: %w", err)
	}
	// A superuser migration can run programs inside the copy, so the copy must be cut off as well.
	for _, n := range copyDB.Networks {
		if n.Name == network {
			continue
		}
		if err := j.runtime.NetworkDisconnect(ctx, n.Name, copyDB.ID, true); err != nil {
			return fmt.Errorf("detach copy from %q: %w", n.Name, err)
		}
	}
	// Both are needed: with NetworkMode empty Docker also joins the default bridge.
	spec.NetworkMode, spec.Network = network, &docker.NetworkAttachment{Name: network}

	j.rt.armDebugCopySweep()
	defer j.rt.armDebugCopySweep()
	id, err := j.runtime.Create(ctx, spec)
	if err != nil {
		j.rt.logger.Error("api: migration rehearsal: create failed", slog.String("error", err.Error()), slog.String("name", j.row.AppName))
		return rehearsalRefusal("the container could not be created; check that the image can be pulled on this server")
	}
	j.containerID, j.containerName = id, spec.Name
	if err := j.runtime.Start(ctx, id); err != nil {
		if missingShellError(err) {
			return rehearsalRefusal("%s", debugCopyNoShellMessage)
		}
		return fmt.Errorf("start container: %w", err)
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(debugCopySettle):
	}
	state, err := j.runtime.InspectByName(ctx, spec.Name)
	if err != nil {
		return fmt.Errorf("inspect container: %w", err)
	}
	if state == nil || !state.Running {
		return rehearsalRefusal("%s", debugCopyNoShellMessage)
	}
	return j.checkIsolation(ctx)
}

// checkIsolation refuses unless the container and the copy are both on the rehearsal network and no other.
func (j *rehearsalJob) checkIsolation(ctx context.Context) error {
	network := rehearsalNetwork(j.builder, j.row.ID)
	for _, c := range []struct{ name, what string }{
		{j.containerName, "the container"}, {j.copyContainer(), "the copy of the database"},
	} {
		state, err := j.runtime.InspectByName(ctx, c.name)
		if err != nil {
			return fmt.Errorf("inspect networks of %q: %w", c.name, err)
		}
		if state == nil || len(state.Networks) != 1 || state.Networks[0].Name != network {
			return rehearsalRefusal("%s is not isolated from other networks, so the rehearsal was stopped", c.what)
		}
	}
	return nil
}

func (j *rehearsalJob) copyContainer() string {
	if j.copyHost != "" {
		return j.copyHost
	}
	return databaseContainerName(j.row.BranchName)
}

func (j *rehearsalJob) connectCopy(ctx context.Context, network, copyContainer string) error {
	if zone := j.rt.meshZone; zone != "" {
		if a, ok := j.runtime.(docker.NetworkAliasRuntime); ok {
			return a.NetworkConnectAliased(ctx, network, copyContainer, []string{databaseContainerName(j.row.BranchName), application.DatabaseHost(j.row.BranchName, zone)})
		}
	}
	return j.runtime.NetworkConnect(ctx, network, copyContainer)
}

func (j *rehearsalJob) containerSpec(ctx context.Context) (docker.ContainerSpec, error) {
	ttl := j.timeout + rehearsalCleanupTimeout
	var limits docker.Resources
	if r := j.service.Resources; r == nil || r.MemoryBytes == 0 {
		limits.MemoryBytes = int64(j.rt.runtimeSettings.Int(ctx, runtimesettings.KeyDebugCopyMemoryLimitMB)) << 20
	}
	if r := j.service.Resources; r == nil || r.NanoCPUs == 0 {
		limits.NanoCPUs = int64(j.rt.runtimeSettings.Int(ctx, runtimesettings.KeyDebugCopyCPULimitMillis)) * 1_000_000
	}
	spec, err := j.builder.DebugCopySpec(ctx, j.runtime, scheduledtask.DebugCopyRequest{
		ID: j.copyID, Service: j.service, TTLSeconds: int(ttl.Seconds()), ExpiresAt: time.Now().Add(ttl).Unix(), Limits: limits, Isolated: true,
	})
	if err != nil {
		return docker.ContainerSpec{}, fmt.Errorf("build container: %w", err)
	}
	spec.Labels[scheduledtask.RehearsalLabel] = j.row.ID

	id, err := j.identity(ctx)
	if err != nil {
		return docker.ContainerSpec{}, err
	}
	spec.Env = maps.Clone(spec.Env)
	env := checkedRehearsalEnv(&spec, j.skipEnv)
	if refusal := checkRehearsalEnv(env, j.service, id, j.skipEnv); refusal != "" {
		return docker.ContainerSpec{}, rehearsalRefusal("%s", refusal)
	}
	j.mask = rehearsalMasker(env, j.service)
	j.row.Command = j.mask.Mask(j.row.Command)
	return spec, nil
}

func (j *rehearsalJob) identity(ctx context.Context) (rehearsalIdentity, error) {
	id := rehearsalIdentity{
		liveHosts: []string{databaseContainerName(j.row.DatabaseName)},
		copyHosts: []string{databaseContainerName(j.row.BranchName)},
		copyName:  j.row.BranchName,
	}
	if zone := j.rt.meshZone; zone != "" {
		id.liveHosts = append(id.liveHosts, application.DatabaseHost(j.row.DatabaseName, zone))
		id.copyHosts = append(id.copyHosts, application.DatabaseHost(j.row.BranchName, zone))
	}
	if j.rt.secrets == nil {
		return id, nil
	}
	pw, ok := j.rt.boundDatabaseValue(ctx, store.DatabaseEnvRef{Database: j.row.DatabaseName, Field: "password"}, true)
	if !ok {
		return id, errors.New("the password of the live database could not be read to check the variables against it")
	}
	id.livePassword = pw
	return id, nil
}

// migrate runs the command and records its result. Only a command that could not be run is an error.
func (j *rehearsalJob) migrate(ctx context.Context) error {
	limitCtx, cancel := context.WithTimeout(ctx, j.timeout)
	defer cancel()
	execCtx, stop := context.WithCancelCause(limitCtx)
	defer stop(nil)
	go j.watchIsolation(execCtx, stop)
	started := time.Now()
	rc, err := j.runtime.Exec(execCtx, j.containerID, j.argv)
	if err != nil {
		return fmt.Errorf("start command: %w", err)
	}
	defer func() { _ = rc.Close() }()
	out := &tailWriter{limit: execMaxOutputBytes}
	_, copyErr := io.Copy(out, rc)
	j.row.DurationMS = time.Since(started).Milliseconds()

	text, exit := out.String(), 0
	if cause := context.Cause(execCtx); cause != nil && execCtx.Err() != nil && limitCtx.Err() == nil {
		j.row.Output = j.masked(text)
		return cause
	}
	var execErr *docker.ExecExitError
	switch {
	case copyErr == nil:
		j.row.Status = store.MigrationRehearsalPassed
	case errors.As(copyErr, &execErr):
		text += "\n" + execErr.Stderr
		exit = execErr.ExitCode
		j.row.Status, j.row.Reason = store.MigrationRehearsalFailed, fmt.Sprintf("the migration command exited with code %d", exit)
	case errors.Is(execCtx.Err(), context.DeadlineExceeded):
		j.row.Status, j.row.Reason = store.MigrationRehearsalFailed, fmt.Sprintf("the migration command did not finish within %s", j.timeout)
		j.row.Output = j.masked(text)
		return nil
	default:
		return fmt.Errorf("read command output: %w", copyErr)
	}
	j.row.ExitCode, j.row.Output = &exit, j.masked(text)
	return nil
}

// watchIsolation stops the command as soon as something, such as linking an app to the copy, attaches
// another network. Removing the container in the cleanup then ends the process itself.
func (j *rehearsalJob) watchIsolation(ctx context.Context, stop context.CancelCauseFunc) {
	tick := time.NewTicker(rehearsalPoll)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if err := j.checkIsolation(ctx); err != nil {
				stop(err)
				return
			}
		}
	}
}

// masked hides secrets before the text is cut, so a cut never leaves half of one behind.
func (j *rehearsalJob) masked(s string) string {
	s = strings.TrimSpace(secretmask.Mask(j.mask.Mask(s)))
	if len(s) > rehearsalOutputBytes {
		s = "..." + strings.ToValidUTF8(s[len(s)-rehearsalOutputBytes:], "")
	}
	return s
}

// tailWriter keeps the last limit bytes written to it.
type tailWriter struct {
	buf   []byte
	limit int
}

func (t *tailWriter) Write(p []byte) (int, error) {
	t.buf = append(t.buf, p...)
	if len(t.buf) > 2*t.limit {
		t.buf = append([]byte(nil), t.buf[len(t.buf)-t.limit:]...)
	}
	return len(p), nil
}

func (t *tailWriter) String() string {
	b := t.buf
	if len(b) > t.limit {
		b = b[len(b)-t.limit:]
		// The first line may start inside a secret, which masking would then miss.
		if i := strings.IndexByte(string(b), '\n'); i >= 0 {
			b = b[i+1:]
		}
	}
	return string(b)
}

// cleanupRehearsal removes the container, the copy and the network. Each step is safe to repeat, and the
// copy also has a lifetime, so a step that fails here is finished by the sweep or the expiry job.
func (rt *Router) cleanupRehearsal(ctx context.Context, runtime docker.Runtime, builder debugCopyBuilder, row store.MigrationRehearsal) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), rehearsalCleanupTimeout)
	defer cancel()
	warn := func(step string, err error) {
		rt.logger.Warn("api: migration rehearsal: cleanup step failed", slog.String("step", step), slog.String("error", err.Error()), slog.String("id", row.ID))
	}
	copies, err := runtime.ListByPrefix(ctx, builder.DebugCopyPrefix())
	if err != nil {
		warn("list containers", err)
	}
	for i := range copies {
		if copies[i].Labels[scheduledtask.RehearsalLabel] == row.ID {
			rt.removeDebugCopy(ctx, runtime, copies[i].ID)
		}
	}
	if err := rt.dropRehearsalCopy(ctx, row.BranchName); err != nil {
		warn("delete copy", err)
	}
	if err := runtime.RemoveNetwork(ctx, rehearsalNetwork(builder, row.ID)); err != nil {
		warn("remove network", err)
		rt.armDebugCopySweep()
	}
}

// sweepRehearsalNetworks removes networks of runs that ended and returns how many are left. Networks are
// listed before the runs: a run has its row before its network, so a new one is never taken for a leftover.
func (rt *Router) sweepRehearsalNetworks(ctx context.Context, builder debugCopyBuilder, runtime docker.Runtime) (int, error) {
	rs, ok := rt.databases.(migrationRehearsalStore)
	if !ok {
		return 0, nil
	}
	ctx, cancel := context.WithTimeout(ctx, rehearsalCleanupTimeout)
	defer cancel()
	prefix := rehearsalNetworkPrefix(builder)
	networks, err := runtime.ListNetworksByPrefix(ctx, prefix)
	if err != nil {
		return 0, fmt.Errorf("list rehearsal networks: %w", err)
	}
	if len(networks) == 0 {
		return 0, nil
	}
	instance, err := rt.debugCopyInstance(ctx)
	if err != nil {
		return 0, err
	}
	rows, err := rs.ListUnfinishedMigrationRehearsals(ctx)
	if err != nil {
		return 0, fmt.Errorf("list unfinished rehearsals: %w", err)
	}
	active := make(map[string]bool, len(rows))
	for i := range rows {
		active[rehearsalNetwork(builder, rows[i].ID)] = true
	}
	left := 0
	for _, n := range networks {
		label := n.Labels[appspec.InstanceLabelKey]
		if !rehearsalSuffix.MatchString(strings.TrimPrefix(n.Name, prefix)) || (label != "" && instance != "" && label != instance) {
			continue
		}
		if active[n.Name] {
			left++
			continue
		}
		if err := runtime.RemoveNetwork(ctx, n.Name); err != nil {
			left++
			rt.logger.Warn("api: migration rehearsal: remove leftover network failed", slog.String("network", n.Name), slog.String("error", err.Error()))
		}
	}
	return left, nil
}

// dropRehearsalCopy deletes the branch unless its worker still fills it; that one is left to its lifetime.
func (rt *Router) dropRehearsalCopy(ctx context.Context, name string) error {
	bs, ok := rt.databases.(branchAPIStore)
	if !ok || !isRehearsalBranch(name) {
		return nil
	}
	b, err := bs.GetDatabaseBranch(ctx, name)
	if errors.Is(err, store.ErrDatabaseBranchNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	switch b.State {
	case dbbranch.StateReady, dbbranch.StateFailed:
		if err := dbbranch.Move(ctx, bs, b.ID, b.State, dbbranch.StateDeleting, "rehearsal finished", time.Now().UTC().Format(time.RFC3339)); err != nil {
			return err
		}
	case dbbranch.StateDeleting:
	default:
		return nil
	}
	if err := rt.TeardownBranchDatabase(ctx, name); err != nil {
		return err
	}
	rt.auditBranch(ctx, nil, AuditActionDatabaseBranchDelete, map[string]any{"parent": b.ParentName, "branch": name, "mode": b.Mode, "reason": "rehearsal finished"})
	return nil
}

// RecoverMigrationRehearsals closes runs a stopped control plane left open and removes what they used.
func (rt *Router) RecoverMigrationRehearsals(ctx context.Context) {
	rs, ok := rt.databases.(migrationRehearsalStore)
	builder, okBuilder := rt.scheduledTaskRunner.(debugCopyBuilder)
	if !ok || !okBuilder || rt.execRuntime == nil {
		return
	}
	rows, err := rs.ListUnfinishedMigrationRehearsals(ctx)
	if err != nil {
		rt.logger.Warn("api: migration rehearsal: recovery failed", slog.String("error", err.Error()))
		return
	}
	for _, m := range rows {
		// A run holds its app's slot before its row exists, so a held slot means this process owns the row.
		if rehearsalSlots.holds(m.AppName) {
			continue
		}
		m.Status, m.Reason = store.MigrationRehearsalError, "the control plane restarted during the rehearsal"
		m.FinishedAt = store.MigrationRehearsalTime(time.Now())
		if err := rs.UpdateMigrationRehearsal(ctx, m); err != nil {
			rt.logger.Warn("api: migration rehearsal: close run failed", slog.String("error", err.Error()), slog.String("id", m.ID))
		}
		rt.auditRehearsal(ctx, nil, auditActionRehearsalFinish, m)
		if runtime, err := rt.execRuntime(""); err == nil {
			rt.cleanupRehearsal(ctx, runtime, builder, m)
		}
	}
}
