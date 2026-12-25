package api

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/dbauthz"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// visibleSQLSchedules returns the schedules of all databases the caller would get from the list route of each one:
// their own, or everyone's for an administrator, on databases whose data they may read.
func (rt *Router) visibleSQLSchedules(r *http.Request) ([]store.DatabaseSQLSchedule, error) {
	// ref: 2dc8ebbee45d
	st := rt.sqlSchedules()
	if st == nil {
		return nil, nil
	}
	pt, pid, abilities, err := rt.callerPrincipal(r)
	if err != nil {
		return nil, fmt.Errorf("caller: %w", err)
	}
	all, err := st.ListAllDatabaseSQLSchedules(r.Context())
	if err != nil {
		return nil, err
	}
	admin := hasAbility(abilities, AbilityRoot)
	resolver := &dbauthz.Resolver{Engine: &dbPolicyEngine{rt: rt}}
	readable := map[string]bool{}
	var out []store.DatabaseSQLSchedule
	for _, s := range all {
		if !admin && (s.PrincipalType != pt || s.PrincipalID != pid) {
			continue
		}
		allowed, known := readable[s.DatabaseName]
		if !known {
			d, err := resolver.Resolve(r.Context(), dbauthz.Caller{PrincipalType: pt, PrincipalID: pid, Abilities: abilities}, dbauthz.ResourcePrefix+s.DatabaseName, dbauthz.ActionRead)
			if err != nil {
				return nil, fmt.Errorf("resolve access to database %q: %w", s.DatabaseName, err)
			}
			allowed = d.Allowed
			readable[s.DatabaseName] = allowed
		}
		if allowed {
			out = append(out, s)
		}
	}
	return out, nil
}

// sqlScheduleAttentionItems raises one item per schedule that paused itself or keeps failing. It never carries the
// statement or its rows.
func (rt *Router) sqlScheduleAttentionItems(r *http.Request) []attention.Item {
	list, err := rt.visibleSQLSchedules(r)
	if err != nil {
		rt.logger.Warn("api: attention feed: list scheduled SQL failed", slog.String("error", err.Error()))
		return nil
	}
	ctx := r.Context()
	threshold := max(rt.runtimeSettings.Int(ctx, runtimesettings.KeySQLScheduleAttentionFailures), 1)
	var items []attention.Item
	for _, s := range list {
		params := map[string]string{"database": s.DatabaseName, "schedule_id": s.ID, "name": s.Name}
		kind, detail := attention.KindSQLSchedulePaused, s.Name+": "+s.PausedReason
		switch {
		case !s.Enabled && s.PausedReason == sqlSchedulePausedBy:
			// A change that was still going when the schedule was paused can end without a clear result.
			unsure, err := rt.sqlSchedules().DatabaseSQLChangeInDoubt(ctx, s.ID)
			if err != nil {
				rt.logger.Warn("api: attention feed: read last SQL run", slog.String("schedule_id", s.ID), slog.String("error", err.Error()))
				continue
			}
			if !unsure {
				continue
			}
			detail, params["reason"] = s.Name+": "+store.SQLSchedulePausedUnsure, "unsure"
		case !s.Enabled:
			params["reason"] = "access"
			if s.PausedReason == store.SQLSchedulePausedUnsure {
				params["reason"] = "unsure"
			}
		default:
			n, err := rt.sqlSchedules().CountDatabaseSQLRunFailures(ctx, s.ID, threshold)
			if err != nil {
				rt.logger.Warn("api: attention feed: count failed SQL runs", slog.String("schedule_id", s.ID), slog.String("error", err.Error()))
				continue
			}
			if n < threshold {
				continue
			}
			kind, detail = attention.KindSQLScheduleFailing, fmt.Sprintf("%s failed its last %d runs", s.Name, n)
			params["failures"] = strconv.Itoa(n)
		}
		it := feedItem(attention.Warning, kind, s.DatabaseName, detail, params)
		it.ID = kind + ":" + s.ID
		it.Link = "/databases/" + url.PathEscape(s.DatabaseName) + "/console"
		items = append(items, it)
	}
	return items
}
