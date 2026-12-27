package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/dbsleep"
	"github.com/glincker/levelrail/internal/dbstats"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
	"github.com/glincker/levelrail/internal/unused"
)

const (
	unusedDatabasesHidden = "You cannot see every app, so no database can be shown to be unused. Ask someone with full access to run this."
	// unusedBackupHistory bounds the backup runs matched against samples; an older run only makes the check stricter.
	unusedBackupHistory = 1000
	// sampleReadRange stays inside the range that telemetry answers in minutes.
	sampleReadRange     = 24 * time.Hour
	outsideCheckTimeout = 5 * time.Second
)

type databaseUseStore interface {
	stackOwnerLister
	ListDatabaseUses(ctx context.Context, now time.Time) ([]store.DatabaseUse, error)
	ListDatabaseMentions(ctx context.Context) ([]store.DatabaseMention, error)
}

// unusedDatabaseScan holds what every database is checked against, read once.
type unusedDatabaseScan struct {
	rt       *Router
	sleep    *dbsleep.Service
	apps     []store.DesiredService
	appText  [][]string
	uses     map[string][]string
	mentions []store.DatabaseMention
	stacks   stackOwners
	days     int
	now      time.Time
}

// newUnusedDatabaseScan reads every app and record unfiltered, so callers must
// first establish that the caller may see every app.
func (rt *Router) newUnusedDatabaseScan(ctx context.Context, apps []store.DesiredService) (*unusedDatabaseScan, error) {
	// ref: 31fe56ef22e4
	st, ok := rt.databases.(databaseUseStore)
	sleepStore, ok2 := rt.databases.(dbsleep.Store)
	if !ok || !ok2 {
		return nil, errors.New("the store cannot list database uses")
	}
	s := &unusedDatabaseScan{rt: rt, apps: apps, uses: map[string][]string{}, days: rt.unusedIdleDays(ctx), now: time.Now()}
	s.sleep = &dbsleep.Service{Store: sleepStore, Runtime: databaseSleepRuntime(), Logger: rt.logger, MeshZone: rt.meshZone}
	if rt.secrets != nil {
		s.sleep.Secrets = rt.secrets
	}
	for _, a := range apps {
		texts, err := serviceTexts(a)
		if err != nil {
			return nil, fmt.Errorf("read app %q: %w", a.Name, err)
		}
		s.appText = append(s.appText, texts)
	}
	uses, err := st.ListDatabaseUses(ctx, s.now)
	if err != nil {
		return nil, err
	}
	for _, u := range uses {
		s.uses[u.Database] = append(s.uses[u.Database], fmt.Sprintf("%s (%d)", u.What, u.Count))
	}
	if s.mentions, err = st.ListDatabaseMentions(ctx); err != nil {
		return nil, err
	}
	owners, err := st.ListStackOwnerNames(ctx)
	if err != nil {
		return nil, err
	}
	s.stacks = owners
	return s, nil
}

// serviceTexts returns every string in an app's settings, so a host in a command,
// a file or a sidecar is found as well as one in an env value.
func serviceTexts(a store.DesiredService) ([]string, error) {
	body, err := json.Marshal(a)
	if err != nil {
		return nil, err
	}
	var out []string
	dec := json.NewDecoder(bytes.NewReader(body))
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return out, nil
		} else if err != nil {
			return nil, err
		}
		if text, ok := tok.(string); ok {
			out = append(out, text)
		}
	}
}

// secretFiles sorts apps by what their secret files, which are not part of the settings, say about name.
func (s *unusedDatabaseScan) secretFiles(ctx context.Context, name string) (linked, unknown []string) {
	for _, a := range s.apps {
		for _, f := range a.Files {
			if !f.Secret {
				continue
			}
			if s.sleep.Secrets == nil || spec.AppNamespace(a.Name) != nil {
				unknown = append(unknown, a.Name)
				break
			}
			// The error could quote the value, so it is dropped.
			text, err := s.sleep.Secrets.Resolve(ctx, a.Name, store.FileSecretKey(f.Path))
			if err != nil {
				unknown = append(unknown, a.Name)
				break
			}
			if s.sleep.Mentions(name, text) {
				linked = append(linked, a.Name)
				break
			}
		}
	}
	return linked, unknown
}

// check returns the unused entry for d, or why it is kept. held says the caller
// already holds the database, so its own busy mark is not counted.
func (s *unusedDatabaseScan) check(ctx context.Context, d store.DesiredDatabase, held bool) (unused.Database, []unused.DatabaseUse) {
	uses := s.recorded(d)
	// The remaining checks read secrets and long metric ranges, so they only run when they decide.
	if len(uses) == 0 {
		uses = s.quiet(ctx, d)
	}
	if len(uses) == 0 {
		uses = s.reachable(ctx, d, held)
	}
	if len(uses) == 0 {
		uses = s.undumped(ctx, d)
	}
	if len(uses) > 0 {
		return unused.Database{}, uses
	}
	out, err := unused.Database{
		Name: d.Name, InstanceID: d.InstanceID, Engine: d.Engine, Version: d.Version, NodeID: d.NodeID, QuietDays: s.days,
		BackupTargetID: d.BackupTargetID, BackupSchedule: d.BackupSchedule,
	}.Seal()
	if err != nil {
		return unused.Database{}, s.failed(d.Name, err)
	}
	return out, nil
}

// failed keeps the database: a check that did not run proves nothing.
func (s *unusedDatabaseScan) failed(name string, err error) []unused.DatabaseUse {
	s.rt.logger.Warn("api: unused database check failed", slog.String("name", name), slog.String("error", err.Error()))
	return []unused.DatabaseUse{{Code: unused.UseCheckFailed, Detail: "a check failed, so it is treated as in use"}}
}

func (s *unusedDatabaseScan) recorded(d store.DesiredDatabase) []unused.DatabaseUse {
	if d.Suspended {
		return []unused.DatabaseUse{{Code: unused.UseNotRunning, Detail: "it is already stopped or asleep"}}
	}
	var out []unused.DatabaseUse
	add := func(code, detail string) { out = append(out, unused.DatabaseUse{Code: code, Detail: detail}) }
	var linked []string
	for i, a := range s.apps {
		if serviceUsesDatabase(a, d.Name) || slices.ContainsFunc(s.appText[i], func(t string) bool { return s.sleep.Mentions(d.Name, t) }) {
			linked = append(linked, a.Name)
		}
	}
	if len(linked) > 0 {
		add(unused.UseLinkedApps, "apps use it: "+strings.Join(linked, ", "))
	}
	if d.PubliclyAccessible {
		add(unused.UsePublicAccess, "it has a public port, so clients outside this server may use it")
	}
	if stack := s.stacks.of("Database", "Database/"+d.Name); stack != "" {
		add(unused.UseStack, "it is managed by stack "+stack)
	}
	for _, u := range s.uses[d.Name] {
		add(unused.UseRecord, u)
	}
	for _, m := range s.mentions {
		if s.sleep.Mentions(d.Name, m.Text) {
			add(unused.UseMentioned, m.Kind+" "+m.Name+" names it")
		}
	}
	return out
}

// quiet checks the measured connections and writes over the whole window.
func (s *unusedDatabaseScan) quiet(ctx context.Context, d store.DesiredDatabase) []unused.DatabaseUse {
	from := s.now.AddDate(0, 0, -s.days)
	created, err := time.Parse(time.RFC3339, d.CreatedAt)
	if err != nil || created.After(from) {
		return []unused.DatabaseUse{{Code: unused.UseTooNew, Detail: fmt.Sprintf("it is not known to be older than %d days", s.days)}}
	}
	if s.rt.telemetry == nil || d.Engine != store.EnginePostgres {
		return []unused.DatabaseUse{{Code: unused.UseNotMeasured, Detail: "connections are not measured for this database, so use by something else cannot be ruled out"}}
	}
	res := dbstats.ResourceID(d.Name)
	conns, err := s.samples(ctx, res, telemetry.MetricDBConnTotal, from)
	if err != nil {
		return s.failed(d.Name, err)
	}
	var writes []unused.Sample
	for _, metric := range []string{telemetry.MetricDBTupInserted, telemetry.MetricDBTupUpdated, telemetry.MetricDBTupDeleted} {
		w, err := s.samples(ctx, res, metric, from)
		if err != nil {
			return s.failed(d.Name, err)
		}
		// The three are sampled together, so each must be complete on its own.
		if writes = w; len(w) == 0 || anyAboveZero(w) {
			break
		}
	}
	var backups []unused.Span
	if s.rt.backupHistory != nil {
		runs, err := s.rt.backupHistory.ListBackupHistory(ctx, d.Name, unusedBackupHistory, nil)
		if err != nil {
			return s.failed(d.Name, err)
		}
		for _, b := range runs {
			start, err1 := time.Parse(time.RFC3339, b.StartedAt)
			end, err2 := time.Parse(time.RFC3339, b.FinishedAt)
			if err1 == nil && err2 == nil && b.ResourceKind != store.BackupResourceKindVolume {
				backups = append(backups, unused.Span{From: start, To: end})
			}
		}
	}
	fresh := max(dbFigureMinFresh, 3*s.rt.dbStatsSeconds(ctx, runtimesettings.KeyDatabaseStatsInterval))
	return unused.Quiet(conns, writes, backups, from, s.now, fresh)
}

func anyAboveZero(samples []unused.Sample) bool {
	for _, s := range samples {
		if s.Peak > 0 {
			return true
		}
	}
	return false
}

// samples reads one day at a time, because a longer range is answered in hour buckets that
// cannot tell a client from a backup. Only days past the minute retention stay coarse.
func (s *unusedDatabaseScan) samples(ctx context.Context, res, metric string, from time.Time) ([]unused.Sample, error) {
	var rows []telemetry.Sample
	// Whole hours, so no rollup bucket is split between two reads.
	for start := from.Truncate(time.Hour).Add(time.Hour); !start.After(s.now); start = start.Add(sampleReadRange) {
		end := start.Add(sampleReadRange - time.Second)
		if end.After(s.now) {
			end = s.now
		}
		part, err := s.rt.telemetry.QueryMetrics(ctx, res, metric, start, end)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", metric, err)
		}
		rows = append(rows, part...)
	}
	out := make([]unused.Sample, len(rows))
	for i, r := range rows {
		// A rolled up row keeps its peak apart from the mean.
		out[i] = unused.Sample{At: r.Timestamp, Peak: max(r.Value, r.Max)}
		if r.Count == 0 {
			continue
		}
		// Rows do not say their bucket size: an hour bucket starts on the hour and has no row within the hour after it.
		out[i].Width = time.Minute
		// The newest row has no successor, so the row before it decides.
		var alone bool
		if i+1 < len(rows) {
			alone = rows[i+1].Timestamp.Sub(r.Timestamp) >= unused.SampleBucket
		} else {
			alone = i == 0 || r.Timestamp.Sub(rows[i-1].Timestamp) >= unused.SampleBucket
		}
		if r.Timestamp.Unix()%int64(unused.SampleBucket.Seconds()) == 0 && alone {
			out[i].Width = unused.SampleBucket
		}
	}
	return out, nil
}

// undumped refuses a server with data in logical databases that a backup does not hold.
func (s *unusedDatabaseScan) undumped(ctx context.Context, d store.DesiredDatabase) []unused.DatabaseUse {
	state := s.rt.databaseContainerState(ctx, &d)
	if state == nil || !state.Running {
		return s.failed(d.Name, errors.New("its container cannot be read"))
	}
	node, err := s.rt.execRuntime(d.NodeID)
	if err != nil {
		return s.failed(d.Name, err)
	}
	timeout := max(outsideCheckTimeout, s.rt.dbStatsSeconds(ctx, runtimesettings.KeyDatabaseStatsTimeout))
	names, err := dbstats.OutsideMainDatabase(ctx, node, state.ID, timeout)
	if err != nil {
		return s.failed(d.Name, err)
	}
	if len(names) == 0 {
		return nil
	}
	return []unused.DatabaseUse{{Code: unused.UseOtherData, Detail: "it also holds logical databases that a backup does not include: " + strings.Join(names, ", ")}}
}

// reachable looks for hidden links in secrets and shared env, and for work that forbids a stop.
func (s *unusedDatabaseScan) reachable(ctx context.Context, d store.DesiredDatabase, held bool) []unused.DatabaseUse {
	linked, unknown, err := s.sleep.LinksAmong(ctx, d.Name, s.apps)
	if err != nil {
		return s.failed(d.Name, err)
	}
	fileLinked, fileUnknown := s.secretFiles(ctx, d.Name)
	linked, unknown = append(linked, fileLinked...), append(unknown, fileUnknown...)
	var out []unused.DatabaseUse
	if len(linked) > 0 {
		out = append(out, unused.DatabaseUse{Code: unused.UseLinkedApps, Detail: "apps use it: " + strings.Join(linked, ", ")})
	}
	if len(unknown) > 0 {
		out = append(out, unused.DatabaseUse{Code: unused.UseUncheckedApps, Detail: "apps have secret values that cannot be checked for its address: " + strings.Join(unknown, ", ")})
	}
	if len(out) > 0 {
		return out
	}
	st, err := s.sleep.Status(ctx, d.Name)
	if err != nil {
		return s.failed(d.Name, err)
	}
	for _, b := range st.Blockers {
		if held && b.Code == dbsleep.CodeImportRunning {
			continue
		}
		out = append(out, unused.DatabaseUse{Code: unused.UseBlocked, Detail: b.Detail})
	}
	return out
}

// unusedDatabases splits every running database into unused and kept.
func (rt *Router) unusedDatabases(ctx context.Context, apps []store.DesiredService) ([]unused.Database, []unused.KeptDatabase, error) {
	found, kept := []unused.Database{}, []unused.KeptDatabase{}
	dbs, err := rt.databases.ListDesiredDatabases(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("list databases: %w", err)
	}
	if len(dbs) == 0 {
		return found, kept, nil
	}
	scan, err := rt.newUnusedDatabaseScan(ctx, apps)
	if err != nil {
		return nil, nil, err
	}
	for _, d := range dbs {
		if u, uses := scan.check(ctx, d, false); len(uses) > 0 {
			kept = append(kept, unused.KeptDatabase{Name: d.Name, Uses: uses})
		} else {
			found = append(found, u)
		}
	}
	return found, kept, nil
}

// stopDatabaseRequest is the optional body of POST /api/v1/databases/{name}/stop.
// With UnusedPlanID the stop only happens while the database is still unused.
type stopDatabaseRequest struct {
	UnusedPlanID string `json:"unused_plan_id"`
	BackupID     string `json:"backup_id"`
}

// refuseUnlessUnused answers and returns true unless name is still exactly what the
// plan showed and backupID is a finished backup of its main database. The caller must hold the database.
func (rt *Router) refuseUnlessUnused(w http.ResponseWriter, r *http.Request, name string, req stopDatabaseRequest) bool {
	ctx := r.Context()
	if req.UnusedPlanID == "" || req.BackupID == "" {
		writeError(w, http.StatusBadRequest, "unused_plan_id and backup_id are required together")
		return true
	}
	_, filtered, err := rt.callerAppVisibility(r)
	if err != nil {
		rt.internalError(w, "api: stop unused database: resolve caller failed", err, slog.String("name", name))
		return true
	}
	if filtered {
		writeError(w, http.StatusForbidden, unusedDatabasesHidden)
		return true
	}
	d, err := rt.databases.GetDesiredDatabase(ctx, name)
	if errors.Is(err, store.ErrDatabaseNotFound) {
		writeError(w, http.StatusNotFound, "database not found")
		return true
	} else if err != nil {
		rt.internalError(w, "api: stop unused database: load failed", err, slog.String("name", name))
		return true
	}
	apps, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		rt.internalError(w, "api: stop unused database: list apps failed", err, slog.String("name", name))
		return true
	}
	scan, err := rt.newUnusedDatabaseScan(ctx, apps)
	if err != nil {
		rt.internalError(w, "api: stop unused database: read uses failed", err, slog.String("name", name))
		return true
	}
	now, uses := scan.check(ctx, *d, true)
	if len(uses) > 0 {
		details := make([]string, len(uses))
		for i, u := range uses {
			details[i] = u.Detail
		}
		writeError(w, http.StatusConflict, "not stopped, the database may be in use: "+strings.Join(details, "; "))
		return true
	}
	if now.PlanID != req.UnusedPlanID {
		writeError(w, http.StatusConflict, "not stopped, the database changed since the plan was shown")
		return true
	}
	b, err := rt.backupHistory.GetBackupHistory(ctx, req.BackupID)
	if errors.Is(err, store.ErrBackupHistoryNotFound) {
		writeError(w, http.StatusConflict, "not stopped, the backup was not found")
		return true
	} else if err != nil {
		rt.internalError(w, "api: stop unused database: load backup failed", err, slog.String("name", name))
		return true
	}
	// Nothing was written during the window, so a backup started inside it holds the current
	// state of the main database. The scan refused any server with data in other logical databases.
	started, err := time.Parse(time.RFC3339, b.StartedAt)
	if err != nil || b.DatabaseName != name || b.ResourceKind == store.BackupResourceKindVolume || b.Status != store.BackupStatusSucceeded ||
		!d.OwnsBackup(b.InstanceID, b.StartedAt) || started.Before(scan.now.AddDate(0, 0, -scan.days)) {
		writeError(w, http.StatusConflict, "not stopped, the backup is not a finished recent backup of this database")
		return true
	}
	return false
}
