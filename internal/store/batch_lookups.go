package store

import (
	"context"
	"encoding/json"
	"fmt"
)

// ListPolicyIDsForPrincipals returns the attached policy ids of many principals of one type in one
// query, each ordered by policy name like ListPoliciesForPrincipal.
func (db *DB) ListPolicyIDsForPrincipals(ctx context.Context, principalType string, principalIDs []string) (map[string][]string, error) {
	// ref: 6d3819286a65
	out := make(map[string][]string, len(principalIDs))
	if len(principalIDs) == 0 {
		return out, nil
	}
	raw, err := json.Marshal(principalIDs)
	if err != nil {
		return nil, fmt.Errorf("store: encode principal ids: %w", err)
	}
	rows, err := db.QueryContext(ctx, `
		SELECT a.principal_id, p.id
		FROM iam_policies p
		JOIN iam_policy_attachments a ON a.policy_id = p.id
		WHERE a.principal_type = ? AND a.principal_id IN (SELECT value FROM json_each(?))
		ORDER BY p.name
	`, principalType, string(raw))
	if err != nil {
		return nil, fmt.Errorf("store: list policies for %s principals: %w", principalType, err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var pid, policyID string
		if err := rows.Scan(&pid, &policyID); err != nil {
			return nil, fmt.Errorf("store: scan principal policy row: %w", err)
		}
		out[pid] = append(out[pid], policyID)
	}
	return out, rows.Err()
}

// EnvironmentRefsOfApps returns the environment tag of each named service in one query; untagged or
// unknown services are absent from the map.
func (db *DB) EnvironmentRefsOfApps(ctx context.Context, names []string) (map[string]*EnvironmentRef, error) {
	out := make(map[string]*EnvironmentRef, len(names))
	if len(names) == 0 {
		return out, nil
	}
	raw, err := json.Marshal(names)
	if err != nil {
		return nil, fmt.Errorf("store: encode app names: %w", err)
	}
	rows, err := db.QueryContext(ctx, `
		SELECT s.name, e.id, e.name, e.kind, e.scope, e.project_id, e.protected
		FROM desired_services s JOIN environments e ON e.id = s.environment_id
		WHERE s.name IN (SELECT value FROM json_each(?))`, string(raw))
	if err != nil {
		return nil, fmt.Errorf("store: environments of apps: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var app string
		var ref EnvironmentRef
		var protected int
		if err := rows.Scan(&app, &ref.ID, &ref.Name, &ref.Kind, &ref.Scope, &ref.ProjectID, &protected); err != nil {
			return nil, fmt.Errorf("store: scan app environment: %w", err)
		}
		ref.Protected = protected == 1
		out[app] = &ref
	}
	return out, rows.Err()
}

// ListPipelineJobsForRuns returns the jobs with steps of many runs in two queries, keyed by run id.
func (db *DB) ListPipelineJobsForRuns(ctx context.Context, runIDs []string) (map[string][]PipelineJob, error) {
	out := make(map[string][]PipelineJob, len(runIDs))
	if len(runIDs) == 0 {
		return out, nil
	}
	raw, err := json.Marshal(runIDs)
	if err != nil {
		return nil, fmt.Errorf("store: encode run ids: %w", err)
	}
	jobs, err := db.readPipelineJobsIn(ctx, string(raw))
	if err != nil {
		return nil, err
	}
	steps, err := db.readPipelineStepsIn(ctx, string(raw))
	if err != nil {
		return nil, err
	}
	at := make(map[string]int, len(jobs))
	for i, j := range jobs {
		at[j.ID] = i
	}
	for _, s := range steps {
		if i, ok := at[s.JobID]; ok {
			jobs[i].Steps = append(jobs[i].Steps, s)
		}
	}
	for _, j := range jobs {
		out[j.RunID] = append(out[j.RunID], j)
	}
	return out, nil
}
