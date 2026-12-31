package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/dbauthz"
	"github.com/glincker/levelrail/internal/dbschema"
	"github.com/glincker/levelrail/internal/store"
)

// Codes for why a database is unknown. None of these carries a table or column name.
const (
	rollbackWhyNoHistory   = "no_history"
	rollbackWhyExternal    = "external"
	rollbackWhyGone        = "gone"
	rollbackWhyUnsupported = "unsupported"
	rollbackWhyStopped     = "stopped"
	rollbackWhyBusy        = "busy"
	rollbackWhyReadFailed  = "read_failed"
	rollbackWhyNeverRead   = "never_checked"
	rollbackWhyStale       = "stale"
	rollbackWhyTooOld      = "too_old"
	rollbackWhyUnlinked    = "unlinked"
	// rollbackWhyNoAccess is all a caller who may not read the database is told.
	rollbackWhyNoAccess = "no_access"
)

type rollbackDataResource struct {
	Verdict   string                 `json:"verdict"`
	Databases []rollbackDataDatabase `json:"databases"`
}

type rollbackDataDatabase struct {
	// Name is empty for an unlinked database the release record does not name, and for one the caller may not read.
	Name    string `json:"name"`
	Engine  string `json:"engine,omitempty"`
	Verdict string `json:"verdict"`
	// Why says what is missing when the verdict is unknown.
	Why string `json:"why,omitempty"`
	// EnvKeys names the variables of an unlinked database the release record does not name.
	EnvKeys       []string             `json:"env_keys,omitempty"`
	Reasons       []rollbackDataReason `json:"reasons"`
	CheckedAt     string               `json:"checked_at,omitempty"`
	Recovery      rollbackDataRecovery `json:"recovery"`
	DetailsHidden bool                 `json:"details_hidden"`
}

type rollbackDataReason struct {
	Object   string `json:"object"`
	Table    string `json:"table,omitempty"`
	Name     string `json:"name"`
	Change   string `json:"change"`
	At       string `json:"at"`
	DeployID string `json:"deploy_id,omitempty"`
}

type rollbackDataRecovery struct {
	Snapshot    *rollbackDataSnapshot `json:"snapshot"`
	PointInTime *rollbackDataPoint    `json:"point_in_time"`
}

type rollbackDataSnapshot struct {
	DeployID  string `json:"deploy_id"`
	TakenAt   string `json:"taken_at"`
	SizeBytes int64  `json:"size_bytes"`
}

type rollbackDataPoint struct {
	SuggestedAt string `json:"suggested_at"`
}

// rollbackDataContext is what every database of one app is judged against.
type rollbackDataContext struct {
	app string
	// since is when the release being rolled back to finished.
	since time.Time
	// later are the app's deploys started after since, oldest first.
	later     []store.DeployAttempt
	services  []store.DesiredService
	activity  map[string]time.Time
	snapshots []store.PredeploySnapshot
}

// handleRollbackData says from the stored history whether an older release still works with each linked database.
func (rt *Router) handleRollbackData(w http.ResponseWriter, r *http.Request) {
	// ref: 3bca98f47267
	rt.writeRollbackData(w, r, false)
}

// handleRefreshRollbackData reads the schemas first, which runs commands in the database containers and stores the result.
func (rt *Router) handleRefreshRollbackData(w http.ResponseWriter, r *http.Request) {
	rt.writeRollbackData(w, r, true)
}

func (rt *Router) writeRollbackData(w http.ResponseWriter, r *http.Request, refresh bool) {
	ctx := r.Context()
	name, deployID := r.PathValue("name"), r.PathValue("deployId")
	svc, err := rt.apps.GetDesiredService(ctx, name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: rollback data: load app failed", err, slog.String("name", name))
		return
	}
	attempts, err := rt.deployAttempts.ListDeployAttempts(ctx, name)
	if err != nil {
		rt.internalError(w, "api: rollback data: list deploys failed", err, slog.String("name", name))
		return
	}
	i := slices.IndexFunc(attempts, func(a store.DeployAttempt) bool { return a.ID == deployID })
	if i < 0 {
		writeError(w, http.StatusNotFound, "deploy not found")
		return
	}
	target := attempts[i]

	var linked []string
	for _, ref := range svc.DatabaseEnv {
		linked = append(linked, ref.Database)
	}
	if svc.DatabaseAttachment != nil {
		linked = append(linked, svc.DatabaseAttachment.DatabaseName)
	}
	slices.Sort(linked)
	linked = slices.Compact(linked)

	rc := rollbackDataContext{app: name, since: target.StartedAt}
	if target.FinishedAt != nil {
		rc.since = *target.FinishedAt
	}
	for _, a := range attempts {
		if a.StartedAt.After(rc.since) {
			rc.later = append(rc.later, a)
		}
	}
	slices.SortFunc(rc.later, func(a, b store.DeployAttempt) int { return a.StartedAt.Compare(b.StartedAt) })
	if rt.predeploySnapshots != nil {
		if rc.snapshots, err = rt.predeploySnapshots.ListPredeploySnapshots(ctx, name); err != nil {
			rt.internalError(w, "api: rollback data: list snapshots failed", err, slog.String("name", name))
			return
		}
	}

	st, _ := rt.databases.(SchemaHistoryStore)
	managed := map[string]store.DesiredDatabase{}
	if st != nil {
		databases, err := st.ListDesiredDatabases(ctx)
		if err != nil {
			rt.internalError(w, "api: rollback data: list databases failed", err, slog.String("name", name))
			return
		}
		for _, d := range databases {
			managed[d.Name] = d
		}
		if rc.services, err = st.ListDesiredServices(ctx); err != nil {
			rt.internalError(w, "api: rollback data: list apps failed", err, slog.String("name", name))
			return
		}
		if rc.activity, err = st.LatestDeployActivity(ctx); err != nil {
			rt.internalError(w, "api: rollback data: load deploy activity failed", err, slog.String("name", name))
			return
		}
	}

	// The name, verdict and recovery points describe the database as much as its tables do.
	readable := func(database string) bool {
		return rt.stillAuthorizedForDatabase(ctx, r, dbauthz.ActionRead, dbauthz.ResourcePrefix+database)
	}
	noAccess := rollbackDataDatabase{
		Verdict: dbschema.VerdictUnknown, Why: rollbackWhyNoAccess, Reasons: []rollbackDataReason{}, DetailsHidden: true,
	}
	out := rollbackDataResource{Verdict: dbschema.VerdictNone, Databases: []rollbackDataDatabase{}}
	for _, database := range linked {
		if !readable(database) {
			out.Databases = append(out.Databases, noAccess)
			continue
		}
		row := rollbackDataDatabase{Name: database, Verdict: dbschema.VerdictUnknown, Reasons: []rollbackDataReason{}}
		d, ok := managed[database]
		switch {
		case st == nil:
			row.Why = rollbackWhyNoHistory
		case !ok:
			row.Why = rt.rollbackWhyUnmanaged(ctx, database)
		default:
			row.Engine = d.Engine
			rt.judgeDatabaseRollback(ctx, st, d, rc, refresh, &row)
		}
		out.Databases = append(out.Databases, row)
	}
	for _, row := range unlinkedDatabases(svc, target, rc, linked) {
		if row.Name != "" && !readable(row.Name) {
			row = noAccess
		}
		out.Databases = append(out.Databases, row)
	}
	for _, row := range out.Databases {
		out.Verdict = dbschema.Worst(out.Verdict, row.Verdict)
	}
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) rollbackWhyUnmanaged(ctx context.Context, database string) string {
	ext, ok := rt.databases.(interface {
		GetExternalDatabase(ctx context.Context, name string) (*store.ExternalDatabase, error)
	})
	if ok {
		if _, err := ext.GetExternalDatabase(ctx, database); err == nil {
			return rollbackWhyExternal
		}
	}
	return rollbackWhyGone
}

// unlinkedDatabases lists what the release used and the app no longer links, always as unknown.
func unlinkedDatabases(svc *store.DesiredService, target store.DeployAttempt, rc rollbackDataContext, linked []string) []rollbackDataDatabase {
	unknown := func(name, why string) rollbackDataDatabase {
		return rollbackDataDatabase{Name: name, Verdict: dbschema.VerdictUnknown, Why: why, Reasons: []rollbackDataReason{}}
	}
	var out []rollbackDataDatabase
	seen := map[string]bool{}
	for _, p := range rc.snapshots {
		if p.PriorDeployID != target.ID || p.Engine == snapshotEngineVolume || seen[p.DatabaseName] || slices.Contains(linked, p.DatabaseName) {
			continue
		}
		seen[p.DatabaseName] = true
		out = append(out, unknown(p.DatabaseName, rollbackWhyUnlinked))
	}
	if len(out) > 0 {
		return out
	}
	var keys []string
	for _, e := range target.Snapshot.Env {
		if _, ok := svc.DatabaseEnv[e.Key]; e.Kind == store.DeployAttemptEnvKindDatabase && !ok {
			keys = append(keys, e.Key)
		}
	}
	if len(keys) > 0 {
		row := unknown("", rollbackWhyUnlinked)
		row.EnvKeys = keys
		out = append(out, row)
	}
	return out
}

// judgeDatabaseRollback fills row for a managed database of the app.
func (rt *Router) judgeDatabaseRollback(ctx context.Context, st SchemaHistoryStore, d store.DesiredDatabase, rc rollbackDataContext, refresh bool, row *rollbackDataDatabase) {
	row.Recovery = rollbackRecovery(d, rc)
	if _, ok := schemaHistoryDialect(d.Engine); !ok {
		row.Why = rollbackWhyUnsupported
		return
	}
	var apps []string
	var newest time.Time
	for _, s := range rc.services {
		uses := s.DatabaseAttachment != nil && s.DatabaseAttachment.DatabaseName == d.Name
		for _, ref := range s.DatabaseEnv {
			uses = uses || ref.Database == d.Name
		}
		if !uses {
			continue
		}
		apps = append(apps, s.Name)
		if at := rc.activity[s.Name]; at.After(newest) {
			newest = at
		}
	}
	readWhy := ""
	if refresh && !d.Suspended && rt.execRuntime != nil && rollbackCheckDue(ctx, st, d.Name, newest) {
		err := rt.readSchema(ctx, st, d, apps, rc.activity)
		switch {
		case errors.Is(err, errSchemaNotRunning):
			readWhy = rollbackWhyStopped
		case errors.Is(err, errSchemaReadBusy):
			readWhy = rollbackWhyBusy
		case err != nil:
			rt.logger.Warn("api: rollback data: schema read failed", slog.String("database", d.Name), slog.String("error", err.Error()))
			readWhy = rollbackWhyReadFailed
		}
	}
	facts, checked, err := rt.rollbackFacts(ctx, st, d.Name, rc)
	if err != nil {
		rt.logger.Warn("api: rollback data: load history failed", slog.String("database", d.Name), slog.String("error", err.Error()))
		row.Why = rollbackWhyReadFailed
		return
	}
	if !checked.IsZero() {
		row.CheckedAt = checked.UTC().Format(time.RFC3339)
	}
	switch {
	case d.Suspended:
		facts.Why = rollbackWhyStopped
	case readWhy != "":
		facts.Why = readWhy
	case checked.IsZero():
		facts.Why = rollbackWhyNeverRead
	// Stored times have whole seconds, so the same second proves nothing.
	case !checked.After(newest) || !checked.After(rc.since):
		facts.Why = rollbackWhyStale
	}
	verdict, breaks := dbschema.Judge(facts)
	row.Verdict = verdict
	if verdict == dbschema.VerdictUnknown {
		row.Why = facts.Why
	}
	for _, b := range breaks {
		row.Reasons = append(row.Reasons, rollbackReason(b, rc.later))
	}
}

// rollbackCheckDue limits how often a caller can make the database be read. A check older than
// the newest deploy proves nothing, so it never holds a new one back.
func rollbackCheckDue(ctx context.Context, st SchemaHistoryStore, database string, newest time.Time) bool {
	_, checked, err := st.GetDatabaseSchemaState(ctx, database)
	if err != nil || !checked.After(newest) {
		return true
	}
	return time.Since(checked) >= time.Duration(envInt("APP_ROLLBACK_CHECK_MIN_SECONDS", 30))*time.Second
}

// rollbackFacts collects the changes recorded since the release. Facts.Why is set when the
// history cannot show that it covers the whole time since then.
func (rt *Router) rollbackFacts(ctx context.Context, st SchemaHistoryStore, database string, rc rollbackDataContext) (dbschema.Facts, time.Time, error) {
	var facts dbschema.Facts
	raw, checked, err := st.GetDatabaseSchemaState(ctx, database)
	if err != nil {
		return facts, checked, err
	}
	rows, err := st.ListDatabaseSchemaChanges(ctx, database, schemaHistoryList)
	if err != nil {
		return facts, checked, err
	}
	var next time.Time
	if len(rc.later) > 0 {
		next = rc.later[0].StartedAt
	}
	changes, covered, err := dbschema.SinceRelease(schemaHistoryRows(rows), rc.app, rc.since, next)
	if err != nil {
		return facts, checked, err
	}
	facts.Changes = changes
	var snapshot dbschema.Snapshot
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &snapshot); err != nil {
			return facts, checked, fmt.Errorf("decode snapshot: %w", err)
		}
	}
	// A cut off read reports no removals, so it cannot vouch for anything either.
	if !covered || snapshot.Truncated {
		facts.Why = rollbackWhyTooOld
	}
	return facts, checked, nil
}

func schemaHistoryRows(rows []store.DatabaseSchemaChange) []dbschema.HistoryRow {
	history := make([]dbschema.HistoryRow, 0, len(rows))
	for _, row := range rows {
		history = append(history, dbschema.HistoryRow{At: row.At, Changes: row.Changes, Deploys: row.Deploys})
	}
	return history
}

func init() {
	alerting.JudgeSchemaChanges = func(rows []store.DatabaseSchemaChange, app string, since, next time.Time) (int, error) {
		recorded, _, err := dbschema.SinceRelease(schemaHistoryRows(rows), app, since, next)
		if err != nil {
			return 0, err
		}
		_, breaks := dbschema.Judge(dbschema.Facts{Changes: recorded})
		return len(breaks), nil
	}
}

func rollbackReason(b dbschema.Break, later []store.DeployAttempt) rollbackDataReason {
	qualified := func(name string) string {
		if b.Change.Schema == "" || b.Change.Schema == "public" || b.Change.Object == dbschema.ObjectSchema {
			return name
		}
		return b.Change.Schema + "." + name
	}
	out := rollbackDataReason{Object: b.Change.Object, Name: b.Change.Name, Change: b.Why, At: b.At.UTC().Format(time.RFC3339)}
	if b.Change.Table != "" {
		out.Table = qualified(b.Change.Table)
	} else {
		out.Name = qualified(b.Change.Name)
	}
	for _, a := range later {
		if a.StartedAt.After(b.At) {
			break
		}
		out.DeployID = a.ID
	}
	return out
}

// rollbackRecovery finds the snapshot taken before the first deploy after the release, and
// the moment just before that deploy when point in time restore covers it.
func rollbackRecovery(d store.DesiredDatabase, rc rollbackDataContext) rollbackDataRecovery {
	var out rollbackDataRecovery
	if len(rc.later) == 0 {
		return out
	}
	for _, p := range rc.snapshots {
		if p.DatabaseName != d.Name || p.Engine == snapshotEngineVolume || p.Status != store.PredeploySnapshotSucceeded ||
			p.BackupHistoryID == "" || p.RestoreStatus == store.PredeployRestoreRunning {
			continue
		}
		at, err := time.Parse(time.RFC3339, p.CreatedAt)
		if err != nil || at.Before(rc.since.Truncate(time.Second)) {
			continue
		}
		if out.Snapshot == nil || p.CreatedAt < out.Snapshot.TakenAt {
			out.Snapshot = &rollbackDataSnapshot{DeployID: p.DeployID, TakenAt: p.CreatedAt, SizeBytes: p.SizeBytes}
		}
	}
	if d.PITREnabled {
		before := rc.later[0].StartedAt.UTC()
		if enabled, err := time.Parse(time.RFC3339, d.PITREnabledAt); err == nil && !enabled.After(before) {
			out.PointInTime = &rollbackDataPoint{SuggestedAt: before.Format(time.RFC3339)}
		}
	}
	return out
}
