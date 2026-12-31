package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/quota"
)

// Blocker codes returned by MoveProjectTeam.
const (
	MoveBlockNameClash      = "name_clash"
	MoveBlockWildcardSplit  = "wildcard_split"
	MoveBlockMailDomains    = "mail_domains"
	MoveBlockActiveDeploys  = "active_deploys"
	MoveBlockActiveRuns     = "active_pipeline_runs"
	MoveBlockQuota          = "quota_exceeded"
	MoveWarnTeamEnvLost     = "team_env_lost"
	MoveWarnProjectTokens   = "project_tokens"
	MoveWarnAlertRoutes     = "alert_routes"
	moveActiveRunStatusList = `('` + PipelineStatusQueued + `', '` + PipelineStatusPending + `', '` +
		PipelineStatusRunning + `', '` + PipelineStatusWaitingApproval + `')`
)

// ErrProjectMoveBlocked means the plan holds blockers and nothing changed.
var ErrProjectMoveBlocked = errors.New("store: project move blocked")

// ErrProjectTeamChanged means the project left the team the caller was authorized on.
var ErrProjectTeamChanged = errors.New("store: project team changed")

// ProjectMove asks to file a project under another team.
type ProjectMove struct {
	ProjectID string
	// OrgID "" leaves the project without a team, which the default team owns.
	OrgID         string
	DryRun        bool
	QuotaDefaults quota.Amounts
	// ExpectedFrom is the team the caller was authorized against.
	ExpectedFrom string
	// The actor and ids of the audit rows written with the move.
	ActorID   string
	ActorName string
	EventIDs  [2]string
}

// MoveIssue is one blocker or warning, with the names it concerns.
type MoveIssue struct {
	Code  string   `json:"code"`
	Items []string `json:"items"`
}

// ProjectMovePlan lists what a move carries and what stops it.
type ProjectMovePlan struct {
	ProjectID    string      `json:"project_id"`
	ProjectName  string      `json:"project_name"`
	FromTeamID   string      `json:"from_team_id"`
	ToTeamID     string      `json:"to_team_id"`
	Apps         []string    `json:"apps"`
	Databases    []string    `json:"databases"`
	Environments []string    `json:"environments"`
	Pipelines    []string    `json:"pipelines"`
	EnvVarKeys   []string    `json:"env_var_keys"`
	Domains      []string    `json:"domains"`
	Blockers     []MoveIssue `json:"blockers"`
	Warnings     []MoveIssue `json:"warnings"`
}

// MoveProjectTeam plans and, unless DryRun or blocked, applies a team move in
// one transaction. The same plan backs the preview and the real move.
func (db *DB) MoveProjectTeam(ctx context.Context, m ProjectMove) (ProjectMovePlan, error) {
	// ref: 0adb0c46a85e
	dest := m.OrgID
	if dest == "" {
		dest = DefaultTeamID
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return ProjectMovePlan{}, fmt.Errorf("store: move project: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	// A first write takes the lock, so the plan cannot go stale before the move.
	if _, err := tx.ExecContext(ctx, `UPDATE projects SET org_id = org_id WHERE id = ?`, m.ProjectID); err != nil {
		return ProjectMovePlan{}, fmt.Errorf("store: move project: lock: %w", err)
	}
	p, err := planProjectMove(ctx, tx, m.ProjectID, dest)
	if err != nil {
		return ProjectMovePlan{}, err
	}
	if m.ExpectedFrom != "" && p.FromTeamID != m.ExpectedFrom {
		return p, ErrProjectTeamChanged
	}
	exceeded, err := moveQuotaViolations(ctx, tx, m.ProjectID, dest, m.QuotaDefaults)
	if err != nil {
		return p, err
	}
	if len(exceeded) > 0 && p.FromTeamID != dest {
		p.Blockers = append(p.Blockers, MoveIssue{Code: MoveBlockQuota, Items: exceeded})
	}
	if m.DryRun {
		return p, nil
	}
	if len(p.Blockers) > 0 {
		return p, ErrProjectMoveBlocked
	}
	if err := applyProjectMove(ctx, tx, m, dest, p.FromTeamID != dest); err != nil {
		return p, err
	}
	if p.FromTeamID != dest {
		if err := recordMoveEvents(ctx, tx, m, p); err != nil {
			return p, err
		}
	}
	if err := tx.Commit(); err != nil {
		return p, fmt.Errorf("store: move project: commit: %w", err)
	}
	return p, nil
}

func moveQuotaViolations(ctx context.Context, tx *sql.Tx, projectID, dest string, defaults quota.Amounts) ([]string, error) {
	explicit, err := getQuota(ctx, tx, quota.ScopeTeam, dest)
	if err != nil {
		return nil, fmt.Errorf("store: move project: quota: %w", err)
	}
	used, err := quotaUsage(ctx, tx, quota.ScopeTeam, dest)
	if err != nil {
		return nil, fmt.Errorf("store: move project: team usage: %w", err)
	}
	adds, err := quotaUsage(ctx, tx, quota.ScopeProject, projectID)
	if err != nil {
		return nil, fmt.Errorf("store: move project: project usage: %w", err)
	}
	var out []string
	for _, v := range quota.Check(quota.Merge(explicit, defaults), used, adds) {
		out = append(out, string(v.Resource))
	}
	return out, nil
}

const moveProjectApps = `(SELECT name FROM desired_services WHERE project_id = ?1)`

func planProjectMove(ctx context.Context, tx *sql.Tx, projectID, dest string) (ProjectMovePlan, error) {
	p := ProjectMovePlan{ProjectID: projectID, ToTeamID: dest, Blockers: []MoveIssue{}, Warnings: []MoveIssue{}}
	err := tx.QueryRowContext(ctx, `SELECT name, COALESCE(org_id, '`+DefaultTeamID+`') FROM projects WHERE id = ?`, projectID).
		Scan(&p.ProjectName, &p.FromTeamID)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrProjectNotFound
	}
	if err != nil {
		return p, fmt.Errorf("store: move project: read project: %w", err)
	}
	owner := ProjectPipelineOwner(projectID)
	lists := []struct {
		into  *[]string
		query string
		args  []any
	}{
		{&p.Apps, `SELECT name FROM desired_services WHERE project_id = ?1 ORDER BY 1`, []any{projectID}},
		{&p.Databases, `SELECT name FROM desired_databases WHERE project_id = ?1
			UNION SELECT name FROM external_databases WHERE project_id = ?1 ORDER BY 1`, []any{projectID}},
		{&p.Environments, `SELECT name FROM environments WHERE project_id = ?1 ORDER BY 1`, []any{projectID}},
		{&p.Pipelines, `SELECT name FROM pipelines WHERE app_name = ?2 OR app_name IN ` + moveProjectApps + ` ORDER BY 1`, []any{projectID, owner}},
		{&p.EnvVarKeys, `SELECT key FROM project_env_vars WHERE project_id = ?1 ORDER BY 1`, []any{projectID}},
		{&p.Domains, `SELECT domain FROM service_domains WHERE service_name IN ` + moveProjectApps + ` ORDER BY 1`, []any{projectID}},
	}
	for _, l := range lists {
		if *l.into, err = moveNames(ctx, tx, l.query, l.args...); err != nil {
			return p, err
		}
	}
	if p.FromTeamID == dest {
		return p, nil
	}

	issues := []struct {
		into  *[]MoveIssue
		code  string
		query string
		args  []any
	}{
		{&p.Blockers, MoveBlockNameClash, `SELECT name FROM projects WHERE id <> ?1 AND COALESCE(org_id, '` + DefaultTeamID + `') = ?2
			AND lower(name) = lower(?3) ORDER BY 1`, []any{projectID, dest, p.ProjectName}},
		{&p.Blockers, MoveBlockMailDomains, `SELECT domain FROM mail_domains WHERE service IN ` + moveProjectApps + ` ORDER BY 1`, []any{projectID}},
		{&p.Blockers, MoveBlockActiveDeploys, `SELECT DISTINCT service_name FROM deploy_attempts WHERE status IN (?2, ?3)
			AND service_name IN ` + moveProjectApps + ` ORDER BY 1`, []any{projectID, DeployAttemptStatusQueued, DeployAttemptStatusRunning}},
		{&p.Blockers, MoveBlockActiveRuns, `SELECT id FROM pipeline_runs WHERE (status IN ` + moveActiveRunStatusList + ` OR hold_state = 'pending')
			AND (app_name = ?2 OR app_name IN ` + moveProjectApps + `) ORDER BY 1`, []any{projectID, owner}},
		{&p.Warnings, MoveWarnTeamEnvLost, `SELECT key FROM organization_env_vars WHERE org_id = ?1
			AND key NOT IN (SELECT key FROM organization_env_vars WHERE org_id = ?2) ORDER BY 1`, []any{p.FromTeamID, dest}},
		{&p.Warnings, MoveWarnProjectTokens, `SELECT token_id FROM api_token_scopes WHERE project_id = ?1 ORDER BY 1`, []any{projectID}},
		{&p.Warnings, MoveWarnAlertRoutes, `SELECT name FROM alert_routes WHERE project_id = ?1 AND team_id = ?2 ORDER BY 1`, []any{projectID, p.FromTeamID}},
	}
	for _, is := range issues {
		items, err := moveNames(ctx, tx, is.query, is.args...)
		if err != nil {
			return p, err
		}
		if len(items) > 0 {
			*is.into = append(*is.into, MoveIssue{Code: is.code, Items: items})
		}
	}
	split, err := moveWildcardSplits(ctx, tx, p.Domains, dest)
	if err != nil {
		return p, err
	}
	if len(split) > 0 {
		p.Blockers = append(p.Blockers, MoveIssue{Code: MoveBlockWildcardSplit, Items: split})
	}
	return p, nil
}

func moveNames(ctx context.Context, tx *sql.Tx, query string, args ...any) ([]string, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: move project: list: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []string{}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, fmt.Errorf("store: move project: scan: %w", err)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// moveWildcardSplits returns names that would end up in another team than the
// wildcard above them, the state checkDomainTeam refuses to create.
func moveWildcardSplits(ctx context.Context, tx *sql.Tx, moving []string, dest string) ([]string, error) {
	if len(moving) == 0 {
		return nil, nil
	}
	instance, err := instanceDomainsTx(ctx, tx)
	if err != nil {
		return nil, fmt.Errorf("store: move project: instance domains: %w", err)
	}
	rows, err := tx.QueryContext(ctx, `SELECT lower(domain), COALESCE(team_id, '') FROM service_domains`)
	if err != nil {
		return nil, fmt.Errorf("store: move project: domains: %w", err)
	}
	defer func() { _ = rows.Close() }()
	teams := map[string]string{}
	for rows.Next() {
		var domain, team string
		if err := rows.Scan(&domain, &team); err != nil {
			return nil, fmt.Errorf("store: move project: scan domain: %w", err)
		}
		teams[domain] = team
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: move project: domains: %w", err)
	}
	moved := map[string]bool{}
	for _, d := range moving {
		moved[strings.ToLower(d)] = true
		teams[strings.ToLower(d)] = dest
	}
	var out []string
	for name, team := range teams {
		labels := strings.Split(name, ".")
		for i := 1; i+2 <= len(labels); i++ {
			parent := strings.Join(labels[i:], ".")
			wild := "*." + parent
			if wild == name || underDomain(parent, instance[0]) || underDomain(parent, instance[1]) {
				continue
			}
			owner := teams[wild]
			if owner != "" && team != "" && owner != team && (moved[name] || moved[wild]) {
				out = append(out, name)
				break
			}
		}
	}
	sort.Strings(out)
	return out, nil
}

func applyProjectMove(ctx context.Context, tx *sql.Tx, m ProjectMove, dest string, teamChanged bool) error {
	// Link grants were given by the old team, so the new one must grant again.
	if teamChanged {
		if _, err := tx.ExecContext(ctx, `DELETE FROM link_grants WHERE (kind = ?2 AND target = ?1)
			OR (kind = ?3 AND target IN `+moveProjectApps+`)`, m.ProjectID, LinkGrantStatus, LinkGrantDeployExisting); err != nil {
			return fmt.Errorf("store: move project: drop link grants: %w", err)
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE projects SET org_id = ? WHERE id = ?`, dest, m.ProjectID); err != nil {
		return fmt.Errorf("store: move project: set team: %w", err)
	}
	if err := revokeKeysOfMovingAppsTx(ctx, tx, dest, `service_name IN (SELECT name FROM desired_services WHERE project_id = ?)`, m.ProjectID); err != nil {
		return fmt.Errorf("store: move project: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE service_domains SET team_id = ?2 WHERE service_name IN `+moveProjectApps, m.ProjectID, dest); err != nil {
		return fmt.Errorf("store: move project: retag domains: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE database_volume_owners SET team_id = ?2
		WHERE project_id = ?1 OR name IN (SELECT name FROM desired_databases WHERE project_id = ?1)`, m.ProjectID, dest); err != nil {
		return fmt.Errorf("store: move project: retag volumes: %w", err)
	}
	return nil
}

func recordMoveEvents(ctx context.Context, tx *sql.Tx, m ProjectMove, p ProjectMovePlan) error {
	for i, e := range []TeamEvent{
		{TeamID: p.FromTeamID, Action: "project.moved_out", Detail: p.ProjectName + " to " + p.ToTeamID},
		{TeamID: p.ToTeamID, Action: "project.moved_in", Detail: p.ProjectName + " from " + p.FromTeamID},
	} {
		e.ID, e.ActorID, e.ActorName = m.EventIDs[i], m.ActorID, m.ActorName
		e.Subject, e.CreatedAt = m.ProjectID, time.Now()
		if err := recordTeamEvent(ctx, tx, e); err != nil {
			return err
		}
	}
	return nil
}
