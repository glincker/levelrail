package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/dbaccess"
	"github.com/glincker/levelrail/internal/dbauthz"
	"github.com/glincker/levelrail/internal/dbbranch"
	"github.com/glincker/levelrail/internal/dbmask"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/iac"
	"github.com/glincker/levelrail/internal/quota"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	// refreshCopyRef starts the source_ref of a temporary copy. No request can set it, so it proves the copy is ours to drop.
	refreshCopyRef = "refresh:"
	// refreshSettleTimeout bounds finding out what a broken load left behind, and dropping the temporary copy.
	refreshSettleTimeout = 2 * time.Minute

	refreshLockSQL        = "SELECT pg_catalog.pg_advisory_xact_lock(7219430511);\n"
	refreshEndSessionsSQL = "SELECT pg_catalog.count(pg_catalog.pg_terminate_backend(pid)) FROM pg_catalog.pg_stat_activity WHERE datname = pg_catalog.current_database() AND backend_type = 'client backend' AND pid <> pg_catalog.pg_backend_pid();\n"
	refreshSchemaIDSQL    = "SELECT oid FROM pg_catalog.pg_namespace WHERE nspname = 'public';\n"
)

// errRefreshUnchecked marks a failed lookup. Unknown state never counts as allowed, so the refresh does not run.
var errRefreshUnchecked = errors.New("api: branch refresh could not be checked")

func refreshUnchecked(what string, err error) error {
	// ref: d8b4bedc96e4
	return fmt.Errorf("%w: %s: %w", errRefreshUnchecked, what, err)
}

// logRefreshStep logs a failed database step. Engine text can quote row values, so it is only written at debug level.
func (rt *Router) logRefreshStep(branch, step string, err error) {
	attrs := []any{slog.String("branch", branch), slog.String("step", step)}
	var exit *docker.ExecExitError
	if errors.As(err, &exit) {
		attrs = append(attrs, slog.Int("exit_code", exit.ExitCode))
	}
	rt.logger.Error("api: branch refresh: step failed", attrs...)
	rt.logger.Debug("api: branch refresh: step error", slog.String("branch", branch), slog.String("step", step), slog.String("error", err.Error()))
}

// refreshColumns lists the table columns of database, the parent or the temporary copy of branch.
func (rt *Router) refreshColumns(ctx context.Context, branch, database string) ([]string, error) {
	columns, err := dbmask.Columns(ctx, rt.databaseMasker, databaseContainerName(database))
	if err != nil {
		rt.logRefreshStep(branch, "read columns", err)
	}
	return columns, err
}

// refuseNewColumns stops a scheduled refresh when database has a column that was not there when the schedule was saved
// and that no masking rule covers, because nobody decided whether it may be copied unmasked.
func (rt *Router) refuseNewColumns(ctx context.Context, b store.DatabaseBranch, p refreshPlan, sched *store.DatabaseBranchRefresh, database string) error {
	if sched == nil || p.masking == nil {
		return nil
	}
	ms, ok := rt.databases.(maskingStore)
	if !ok {
		return refreshUnchecked("read masking rules", errors.New("store has no masking support"))
	}
	_, rows, err := ms.GetMaskingRuleset(ctx, p.masking.root, p.masking.version)
	if err != nil {
		return refreshUnchecked("read masking rules", err)
	}
	rules, err := dbmask.FromStored(rows)
	if err != nil {
		return refreshUnchecked("read masking rules", err)
	}
	columns, err := rt.refreshColumns(ctx, b.DatabaseName, database)
	if err != nil {
		return refreshFail("the columns of the new data could not be read, so the branch kept its old data")
	}
	if sched.NewColumns = dbmask.Uncovered(columns, sched.KnownColumns, rules); len(sched.NewColumns) > 0 {
		return refreshNever(branchRefreshWhyColumns)
	}
	return nil
}

// isRefreshCopy is true for the temporary database a refresh builds before it touches the branch.
func isRefreshCopy(b store.DatabaseBranch) bool {
	return b.Source == "live" && strings.HasPrefix(b.SourceRef, refreshCopyRef)
}

func tryHoldDatabase(name string) (release func(), ok bool) {
	return backup.TryMarkImport(backup.DatabaseBusyKey(name))
}

// refreshPlan is what a refresh works with, read fresh at every check.
type refreshPlan struct {
	branch    *store.DesiredDatabase
	parent    *store.DesiredDatabase
	parentRow store.DatabaseBranch
	// masking is nil only for a full branch of a tree without masking rules.
	masking *maskingPlan
}

func (p refreshPlan) ruleset() (id string, version int) {
	if p.masking == nil {
		return "", 0
	}
	return p.masking.rulesetID, p.masking.version
}

// branchRefreshPlan checks that a branch may be refreshed now. A refreshStop says why not; any other error is a failed lookup.
func (rt *Router) branchRefreshPlan(ctx context.Context, b store.DatabaseBranch) (refreshPlan, error) {
	var p refreshPlan
	bs, ok := rt.databases.(branchAPIStore)
	c, cloner := rt.branchCloner.(*routerBranchCloner)
	switch {
	case !ok || !cloner || c.dumper == nil || c.restorer == nil || rt.databaseMasker == nil:
		return p, refreshSkip("branch copies are not configured on this control plane")
	case !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyBranchesEnabled):
		return p, refreshSkip("database branches are turned off")
	case b.State == dbbranch.StatePromoted || b.ParentName == "" || b.DatabaseName == b.ParentName || b.DatabaseName == b.RootName:
		return p, refreshNever("it was promoted and is no longer a branch")
	case b.Mode != dbbranch.ModeFull && b.Mode != dbbranch.ModeAnonymized:
		return p, refreshNever("only full and anonymized branches hold a copy of the parent's current data")
	case b.PreviewEnvironmentID != "" || isRefreshCopy(b):
		return p, refreshNever("it belongs to a preview or to a running refresh")
	case b.Protected:
		return p, refreshSkip("the branch is protected")
	case b.State != dbbranch.StateReady:
		return p, refreshSkip("the branch is " + b.State + ", not ready")
	}
	var err error
	if p.branch, err = rt.refreshDatabase(ctx, b.DatabaseName, "branch"); err != nil {
		return p, err
	}
	if p.parent, err = rt.refreshDatabase(ctx, b.ParentName, "parent"); err != nil {
		return p, err
	}
	if p.parentRow, err = bs.GetDatabaseBranch(ctx, b.ParentName); err == nil {
		if !dbbranch.Reachable(p.parentRow.State) {
			return p, refreshSkip("the parent branch is not ready")
		}
	} else if !errors.Is(err, store.ErrDatabaseBranchNotFound) {
		return p, refreshUnchecked("load parent branch", err)
	}
	if err := rt.refuseProductionRefresh(ctx, b.DatabaseName); err != nil {
		return p, err
	}
	if p.masking, err = rt.maskingPlanFor(ctx, b.RootName); err != nil {
		return p, refreshUnchecked("read masking rules", err)
	}
	switch {
	case b.Mode == dbbranch.ModeAnonymized && p.masking == nil:
		return p, refreshSkip("the source database has no masking rules, so the data could not be masked")
	case b.Mode == dbbranch.ModeFull && p.masking != nil:
		return p, refreshSkip("the source database has masking rules and this branch is a full copy; create an anonymized branch instead")
	}
	return p, nil
}

func (rt *Router) refreshDatabase(ctx context.Context, name, what string) (*store.DesiredDatabase, error) {
	d, err := rt.databases.GetDesiredDatabase(ctx, name)
	if errors.Is(err, store.ErrDatabaseNotFound) {
		return nil, refreshSkip("the " + what + " database does not exist any more")
	}
	if err != nil {
		return nil, refreshUnchecked("load "+what, err)
	}
	upgrading, err := rt.majorUpgradeRunning(ctx, name)
	if err != nil {
		return nil, refreshUnchecked("check upgrade of "+what, err)
	}
	switch {
	case d.Engine != store.EnginePostgres:
		return nil, refreshNever("only Postgres branches can be refreshed in place")
	case d.NodeID != "" && d.NodeID != rt.localNodeID:
		return nil, refreshSkip("the " + what + " database is on a remote node")
	case d.Suspended:
		return nil, refreshSkip("the " + what + " database is stopped or asleep")
	case upgrading:
		return nil, refreshSkip("the " + what + " database is being upgraded")
	case backup.CheckNoImport(backup.DatabaseBusyKey(name)) != nil:
		return nil, refreshSkip("an import, restore, sleep or wake of the " + what + " database is in progress")
	}
	return d, nil
}

// refuseProductionRefresh keeps a refresh away from data production uses: the branch itself, or any app linked to it,
// sits in a production or protected environment.
func (rt *Router) refuseProductionRefresh(ctx context.Context, name string) error {
	db := rt.accessDB()
	if db == nil {
		return refreshUnchecked("load environments", errors.New("no environment store"))
	}
	production := func(ref *store.EnvironmentRef) bool {
		return ref != nil && productionLike(store.Environment{Name: ref.Name, Kind: ref.Kind, Protected: ref.Protected})
	}
	env, err := db.EnvironmentOfDatabase(ctx, name)
	if err != nil {
		return refreshUnchecked("load environment", err)
	}
	if production(env) {
		return refreshSkip("the branch is in a production or protected environment")
	}
	apps, err := rt.appsUsingDatabase(ctx, name)
	if err != nil {
		return refreshUnchecked("list linked apps", err)
	}
	for _, app := range apps {
		env, err := db.EnvironmentOfApp(ctx, app)
		if err != nil {
			return refreshUnchecked("load environment of a linked app", err)
		}
		if production(env) {
			return refreshSkip("an app in a production or protected environment uses the branch")
		}
	}
	return nil
}

// branchRefreshRefusal re-resolves who a refresh runs as, with the rights a reset by hand needs. A creatorRefusal is
// lasting; other errors are failed lookups.
func (rt *Router) branchRefreshRefusal(ctx context.Context, b store.DatabaseBranch, pt, pid string) error {
	if rt.auth == nil || rt.tokens == nil || rt.policies == nil {
		return refreshUnchecked("load accounts", errors.New("accounts are not configured"))
	}
	abilities, err := rt.scheduleCreatorAbilities(ctx, pt, pid)
	if errors.Is(err, store.ErrUserNotFound) || errors.Is(err, store.ErrAPITokenNotFound) {
		return creatorRefusal("the creator no longer exists")
	}
	var no creatorRefusal
	if errors.As(err, &no) {
		return no
	}
	if err != nil {
		return refreshUnchecked("load creator", err)
	}
	const denied = creatorRefusal("the creator may no longer copy the parent into this branch")
	resolver := &dbauthz.Resolver{Engine: &dbPolicyEngine{rt: rt}}
	caller := dbauthz.Caller{PrincipalType: pt, PrincipalID: pid, Abilities: abilities}
	for _, c := range []struct {
		action dbauthz.Action
		name   string
	}{{dbauthz.ActionAdmin, b.DatabaseName}, {dbauthz.ActionWrite, b.RootName}, {dbauthz.ActionAdmin, b.ParentName}} {
		allowed, _, err := resolveImplied(ctx, resolver, caller, dbauthz.ResourcePrefix+c.name, c.action)
		if err != nil {
			return refreshUnchecked("resolve creator access", err)
		}
		if !allowed {
			return denied
		}
	}
	// A Deny on the root holds even when the branch itself grants the action, as in loadPathBranch.
	d, err := resolver.Resolve(ctx, caller, dbauthz.ResourcePrefix+b.RootName, dbauthz.ActionAdmin)
	if err != nil {
		return refreshUnchecked("resolve creator access", err)
	}
	if d.PolicyDecision == dbauthz.PolicyDenied {
		return denied
	}
	return nil
}

func (rt *Router) refreshStackLocked(ctx context.Context, name string) error {
	db := rt.stackLockDB()
	if db == nil {
		return nil
	}
	stack, _, locked, err := lockedBy(ctx, db, []lockTarget{{kind: iac.KindDatabase, name: name}})
	if err != nil {
		return refreshUnchecked("check stack lock", err)
	}
	if locked {
		return refreshSkip("managed by stack " + stack.Name + " (drift policy lock)")
	}
	return nil
}

// refreshBranch builds a complete new copy beside the branch, masked with the newest rules, and only then replaces the
// branch's data in one transaction. Until that commits the branch keeps serving its old data.
func (rt *Router) refreshBranch(ctx context.Context, st BranchRefreshStore, b store.DatabaseBranch, run store.DatabaseBranchRefreshRun, sched *store.DatabaseBranchRefresh, copyName string) (rulesetVersion int, err error) {
	if err := rt.branchRefreshRefusal(ctx, b, run.PrincipalType, run.PrincipalID); err != nil {
		return 0, err
	}
	plan, err := rt.branchRefreshPlan(ctx, b)
	if err != nil {
		return 0, err
	}
	if err := rt.refreshStackLocked(ctx, b.DatabaseName); err != nil {
		return 0, err
	}
	rulesetID, version := plan.ruleset()
	ctx, cancel := context.WithTimeout(ctx, rt.refreshTotalTimeout(ctx))
	defer cancel()
	if err := rt.refuseNewColumns(ctx, b, plan, sched, b.ParentName); err != nil {
		return version, err
	}
	defer func() {
		// Dropped before the run is saved, so the next check cannot meet a copy that still has an owner.
		dropCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), refreshSettleTimeout)
		defer cancel()
		if derr := rt.dropRefreshCopy(dropCtx, copyName); derr != nil {
			rt.logger.Warn("api: branch refresh: drop temporary copy failed", slog.String("copy", copyName), slog.String("error", derr.Error()))
		}
	}()
	row, err := rt.createRefreshCopy(ctx, b, plan, copyName)
	if err != nil {
		return version, err
	}
	runErr := rt.branchCloner.Run(ctx, row, plan.parent.Engine)
	done, err := st.GetDatabaseBranchByID(context.WithoutCancel(ctx), row.ID)
	switch {
	case runErr != nil:
		rt.logRefreshStep(b.DatabaseName, "make copy", runErr)
		reason := "the new copy could not be made, so the branch kept its old data"
		if err == nil && done.StateReason != "" {
			reason += " (" + done.StateReason + ")"
		}
		return version, refreshFail(reason)
	case err != nil:
		return version, fmt.Errorf("load refresh copy: %w", err)
	case done.State != dbbranch.StateReady || done.Mode != b.Mode || done.RulesetID != rulesetID || done.RulesetVersion != version:
		return version, refreshFail("the new copy was not finished as planned, so the branch kept its old data")
	}
	// The copy is what gets loaded, and the parent may have gained a column since it was checked.
	if err := rt.refuseNewColumns(ctx, b, plan, sched, done.DatabaseName); err != nil {
		return version, err
	}
	if err := rt.swapRefreshedData(ctx, b, done, run); err != nil {
		return version, err
	}
	viewerOverviews.invalidate(b.DatabaseName)
	if err := st.MarkDatabaseBranchRefreshed(context.WithoutCancel(ctx), b.ID, done, time.Now().UTC().Format(time.RFC3339)); err != nil {
		rt.logger.Warn("api: branch refresh: update branch row failed", slog.String("branch", b.DatabaseName), slog.String("error", err.Error()))
	}
	return version, nil
}

// refreshTotalTimeout covers making the copy, loading it and the checks around them.
func (rt *Router) refreshTotalTimeout(ctx context.Context) time.Duration {
	return 3 * rt.runtimeSettings.Duration(ctx, runtimesettings.KeyBranchesCloneTimeout)
}

// dropRefreshCopy deletes a temporary copy, and nothing else: a name without our own branch row is left alone.
func (rt *Router) dropRefreshCopy(ctx context.Context, name string) error {
	bs, ok := rt.databases.(branchAPIStore)
	if !ok {
		return nil
	}
	b, err := bs.GetDatabaseBranch(ctx, name)
	if errors.Is(err, store.ErrDatabaseBranchNotFound) || (err == nil && !isRefreshCopy(b)) {
		return nil
	}
	if err != nil {
		return err
	}
	return rt.TeardownBranchDatabase(ctx, name)
}

// createRefreshCopy adds the empty temporary database, inside the same quotas and disk checks as any branch.
func (rt *Router) createRefreshCopy(ctx context.Context, b store.DatabaseBranch, p refreshPlan, name string) (store.DatabaseBranch, error) {
	var none store.DatabaseBranch
	bs, ok := rt.databases.(branchAPIStore)
	if !ok {
		return none, errors.New("store has no branch support")
	}
	parentBytes := p.parentRow.SizeBytes
	if sz, ok := rt.branchCloner.(branchSizer); ok {
		n, err := sz.ParentSize(ctx, p.parent.Engine, b.ParentName)
		if err != nil {
			return none, refreshFail("could not measure the parent database, so no copy was made")
		}
		parentBytes = n
	}
	all, err := bs.ListAllDatabaseBranches(ctx)
	if err != nil {
		return none, fmt.Errorf("list branches: %w", err)
	}
	limits := rt.branchLimits(ctx)
	if err := dbbranch.CheckQuota(limits, dbbranch.Request{Parent: p.parentRow, ParentIsRoot: p.parentRow.ID == "", RootName: b.RootName, ParentBytes: parentBytes, SlowPath: true}, all, rt.diskGuard); err != nil {
		return none, refreshFail("there is no room for the temporary copy: " + err.Error())
	}
	id, err := newBranchID()
	if err != nil {
		return none, err
	}
	if err := rt.insertRefreshDatabase(ctx, p, name); err != nil {
		return none, err
	}
	rulesetID, version := p.ruleset()
	now := time.Now().UTC()
	stamp := now.Format(time.RFC3339)
	row := store.DatabaseBranch{
		ID: id, DatabaseName: name, ParentName: b.ParentName, RootName: b.RootName, Mode: b.Mode, Source: "live", SourceRef: refreshCopyRef + b.ID,
		RulesetID: rulesetID, RulesetVersion: version, ClonePath: "dump", State: dbbranch.StateRequested,
		// The expiry job collects the copy if this process does not live to drop it.
		ExpiresAt: dbbranch.ExpiryFor(now, rt.refreshTotalTimeout(ctx)+refreshSettleTimeout), BranchedAt: stamp,
		CreatedBy: "branch-refresh", CreatedAt: stamp, UpdatedAt: stamp,
	}
	if err := bs.CreateDatabaseBranchWithinQuota(ctx, row, store.BranchQuota{MaxPerRoot: limits.MaxPerRoot, MaxTotal: limits.MaxTotal, MaxTotalBytes: limits.MaxTotalBytes, ParentBytes: parentBytes}); err != nil {
		rt.discardBranchDatabase(ctx, name, "")
		if errors.Is(err, store.ErrDatabaseBranchQuota) {
			return none, refreshFail("the branch quota leaves no room for the temporary copy")
		}
		return none, fmt.Errorf("save refresh copy: %w", err)
	}
	rt.nudgeReconciler()
	return row, nil
}

// insertRefreshDatabase gives the copy the parent's version and the branch's size, project and environment, so whoever
// cannot see the branch cannot see the copy.
func (rt *Router) insertRefreshDatabase(ctx context.Context, p refreshPlan, name string) error {
	if err := rt.refuseExistingDatabaseVolume(ctx, name); err != nil {
		return err
	}
	if taken, err := rt.nameTakenByOtherKind(ctx, name, store.NameKindDatabase, true); err != nil || taken {
		return errors.Join(errors.New("name of the refresh copy is not free"), err)
	}
	reserve := serviceReservation(p.branch.Resources, 1)
	release, denial, err := rt.admitQuota(ctx, p.branch.ProjectID, store.ResourceOwner{}, quota.Amounts{Databases: 1, MemoryBytes: reserve.MemoryBytes, NanoCPUs: reserve.NanoCPUs})
	if err != nil {
		return fmt.Errorf("check quota: %w", err)
	}
	if denial != nil {
		return refreshFail("the project quota leaves no room for the temporary copy")
	}
	defer release()
	if err := rt.insertDesiredDatabase(ctx, store.DesiredDatabase{Name: name, Engine: p.parent.Engine, Version: p.parent.Version, Resources: copyResources(p.branch.Resources)}); err != nil {
		return fmt.Errorf("create refresh copy: %w", err)
	}
	if err := rt.placeRefreshDatabase(ctx, p.branch, name); err != nil {
		rt.discardBranchDatabase(ctx, name, "")
		return err
	}
	return nil
}

func (rt *Router) placeRefreshDatabase(ctx context.Context, branch *store.DesiredDatabase, name string) error {
	if branch.ProjectID != "" {
		if err := rt.databases.UpdateDatabaseProject(ctx, name, branch.ProjectID); err != nil {
			return fmt.Errorf("assign project to refresh copy: %w", err)
		}
	}
	env, err := rt.environmentForResource(ctx, resourcePrefixDatabase, branch.Name)
	if err != nil {
		return fmt.Errorf("load environment of branch: %w", err)
	}
	if env == nil {
		return nil
	}
	if err := rt.setDatabaseEnvironment(ctx, name, env.ID); err != nil {
		return fmt.Errorf("assign environment to refresh copy: %w", err)
	}
	return nil
}

// swapRefreshedData loads the finished copy into the branch. Everything is checked again, because making the copy can
// take hours in which the branch, the rules or the creator's access may have changed.
func (rt *Router) swapRefreshedData(ctx context.Context, b, done store.DatabaseBranch, run store.DatabaseBranchRefreshRun) error {
	c, ok := rt.branchCloner.(*routerBranchCloner)
	bs, bok := rt.databases.(branchAPIStore)
	if !ok || !bok {
		return errors.New("branch copies are not configured")
	}
	dir := os.TempDir()
	if err := backup.CheckDirSpace(dir, done.SizeBytes); err != nil {
		return refreshFail("there is not enough free disk to move the new copy, so the branch kept its old data")
	}
	if err := rt.diskGuard.RefuseBranch(done.SizeBytes, rt.branchLimits(ctx).Headroom, true); err != nil {
		return refreshFail("there is not enough free disk to load the new copy, so the branch kept its old data")
	}
	f, err := os.CreateTemp(dir, "branch-refresh-*.dump")
	if err != nil {
		return fmt.Errorf("create work file: %w", err)
	}
	defer func() { _ = f.Close() }()
	// Only the open handle is used, so the data is gone from disk even when this process is killed.
	if err := os.Remove(f.Name()); err != nil {
		return fmt.Errorf("unlink work file: %w", err)
	}
	if err := rt.dumpMasked(ctx, c, f, done.DatabaseName, store.EnginePostgres); err != nil {
		rt.logRefreshStep(b.DatabaseName, "dump copy", err)
		return refreshFail("the new copy could not be read, so the branch kept its old data")
	}

	cur, err := bs.GetDatabaseBranch(ctx, b.DatabaseName)
	if err != nil || cur.ID != b.ID || cur.ParentName != b.ParentName || cur.RootName != b.RootName || cur.Mode != b.Mode {
		return refreshSkip("the branch changed while the new copy was made")
	}
	plan, err := rt.branchRefreshPlan(ctx, cur)
	if err != nil {
		return err
	}
	if id, version := plan.ruleset(); id != done.RulesetID || version != done.RulesetVersion {
		return refreshSkip("the masking rules changed while the new copy was made; the next refresh uses them")
	}
	if err := rt.branchRefreshRefusal(ctx, cur, run.PrincipalType, run.PrincipalID); err != nil {
		return err
	}
	if err := rt.refreshStackLocked(ctx, b.DatabaseName); err != nil {
		return err
	}
	grants, err := rt.refreshGrants(ctx, b.DatabaseName)
	if err != nil {
		return err
	}
	release, free := tryHoldDatabase(b.DatabaseName)
	if !free {
		return refreshSkip("an import, restore, sleep or wake of the branch database is in progress")
	}
	defer release()
	// Protecting, promoting, resetting, linking an app and moving to another environment take the same hold, so these
	// reads stay true until the load ends.
	if last, err := bs.GetDatabaseBranch(ctx, b.DatabaseName); err != nil || last.ID != b.ID || last.State != dbbranch.StateReady || last.Protected {
		return refreshSkip("the branch changed while the new copy was made")
	}
	if err := rt.refuseProductionRefresh(ctx, b.DatabaseName); err != nil {
		return err
	}
	return rt.loadRefreshedData(ctx, c, b, f, grants)
}

// loadRefreshedData replaces the branch's data in one transaction and never guesses: after an error it looks at the
// branch to learn whether the transaction was committed.
func (rt *Router) loadRefreshedData(ctx context.Context, c *routerBranchCloner, b store.DatabaseBranch, dump io.Reader, grants string) error {
	container := databaseContainerName(b.DatabaseName)
	loadCtx, cancel := context.WithTimeout(ctx, rt.runtimeSettings.Duration(ctx, runtimesettings.KeyBranchesCloneTimeout))
	defer cancel()
	before, err := rt.refreshSchemaID(loadCtx, container, refreshSchemaIDSQL)
	if err != nil {
		return refreshFail("the branch database could not be read, so it kept its old data")
	}
	// An open transaction of a client would block the replacement for as long as it lasts.
	if _, err := rt.databaseMasker.SQL(loadCtx, container, refreshEndSessionsSQL); err != nil {
		return refreshFail("the connections to the branch could not be closed, so it kept its old data")
	}
	body := io.MultiReader(strings.NewReader(refreshLockSQL), dump, strings.NewReader("\n"+grants))
	loadErr := c.restorer.Restore(backup.WithFullReplace(loadCtx, b.ParentName), store.EnginePostgres, container, body)
	if loadErr == nil {
		return nil
	}
	rt.logRefreshStep(b.DatabaseName, "load copy", loadErr)
	settle, stop := context.WithTimeout(context.WithoutCancel(ctx), refreshSettleTimeout)
	defer stop()
	// Ending the load's session and taking its lock waits until its transaction is over, one way or the other.
	after, err := rt.refreshSchemaID(settle, container, refreshEndSessionsSQL+refreshLockSQL+refreshSchemaIDSQL)
	switch {
	case err != nil:
		return &refreshStop{status: store.BranchRefreshUnknown, reason: "the branch did not confirm the load; it holds either its old data or the complete new copy"}
	case after != before:
		return nil
	}
	return refreshFail("the new data could not be loaded and was rolled back, so the branch kept its old data")
}

// refreshSchemaID reads the id of the public schema, which every load replaces.
func (rt *Router) refreshSchemaID(ctx context.Context, container, script string) (string, error) {
	out, err := rt.databaseMasker.SQL(ctx, container, script)
	if err != nil {
		return "", err
	}
	fields := strings.Fields(out)
	if len(fields) == 0 {
		return "", errors.New("api: the public schema was not found")
	}
	return fields[len(fields)-1], nil
}

// refreshGrants gives the branch's managed users their access again, since replacing the schema drops every grant.
func (rt *Router) refreshGrants(ctx context.Context, name string) (string, error) {
	if rt.dbAccess == nil {
		return "", nil
	}
	users, err := rt.dbAccess.ListDatabaseAccessUsers(ctx, name, "")
	if err != nil {
		return "", fmt.Errorf("list users of branch: %w", err)
	}
	var out strings.Builder
	for _, u := range users {
		if u.State != store.DatabaseAccessStateActive {
			continue
		}
		sql, err := dbaccess.RegrantSQL(u.Role, name, dbaccess.Preset(u.Preset))
		if err != nil {
			return "", fmt.Errorf("grant access to user of branch: %w", err)
		}
		out.WriteString(sql)
	}
	return out.String(), nil
}
