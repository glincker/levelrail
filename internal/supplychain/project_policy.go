package supplychain

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Where an effective policy came from.
const (
	SourceApp      = "app"
	SourceProject  = "project"
	SourceInstance = "instance"
)

// Project policy words the UI and CLI use; enforce maps to block_on_high.
const (
	PolicyInherit = "inherit"
	PolicyEnforce = "enforce"
)

// ProjectPolicies stores the scan gate a project hands to its apps.
type ProjectPolicies interface {
	// AppProject returns the project id of an app, empty when it has none.
	AppProject(ctx context.Context, app string) (string, error)
	GetProjectGate(ctx context.Context, projectID string) (GateMode, bool, error)
	SaveProjectGate(ctx context.Context, projectID string, gate GateMode, at time.Time) error
	DeleteProjectGate(ctx context.Context, projectID string) error
}

// ParseProjectPolicy maps a UI word to a gate. inherit is true when the project follows the instance default.
func ParseProjectPolicy(s string) (gate GateMode, inherit bool, err error) {
	// ref: df00bfed208b
	switch w := strings.TrimSpace(s); w {
	case PolicyInherit, "":
		return "", true, nil
	case PolicyEnforce:
		return GateBlockOnHigh, false, nil
	default:
		g, perr := ParseGateMode(w)
		if perr != nil {
			return "", false, fmt.Errorf("%w: policy must be off, warn, enforce, block_on_critical, block_on_high or inherit", ErrInvalid)
		}
		return g, false, nil
	}
}

// PolicyWord is the UI word for a gate.
func PolicyWord(g GateMode) string {
	if g == GateBlockOnHigh || g == GateBlockOnCritical {
		return PolicyEnforce
	}
	return string(g)
}

// ResolvePolicy applies the order app, then project, then instance default.
func ResolvePolicy(app Settings, project *GateMode, def DefaultPolicy) Settings {
	if app.Explicit {
		app.Source = SourceApp
		return app
	}
	if project != nil {
		app.Gate, app.Enabled, app.Source = *project, *project != GateOff, SourceProject
		return app
	}
	app.Enabled, app.Gate, app.Source = def.Enabled, def.Gate, SourceInstance
	if app.Gate == "" {
		app.Gate = GateOff
	}
	return app
}

// AppProject reads the project an app belongs to.
func (s *SQLStore) AppProject(ctx context.Context, app string) (string, error) {
	var p sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT project_id FROM desired_services WHERE name = ?`, app).Scan(&p)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("store: app project for %q: %w", app, err)
	}
	return p.String, nil
}

// GetProjectGate returns a project's gate and whether it has one.
func (s *SQLStore) GetProjectGate(ctx context.Context, projectID string) (GateMode, bool, error) {
	var gate string
	err := s.db.QueryRowContext(ctx, `SELECT scan_gate FROM project_supply_chain_policy WHERE project_id = ?`, projectID).Scan(&gate)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("store: get project scan gate: %w", err)
	}
	g, perr := ParseGateMode(gate)
	if perr != nil {
		return "", false, nil
	}
	return g, true, nil
}

// SaveProjectGate upserts a project's gate.
func (s *SQLStore) SaveProjectGate(ctx context.Context, projectID string, gate GateMode, at time.Time) error {
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO project_supply_chain_policy (project_id, scan_gate, updated_at) VALUES (?, ?, ?)
		ON CONFLICT (project_id) DO UPDATE SET scan_gate = excluded.scan_gate, updated_at = excluded.updated_at
	`, projectID, string(gate), fmtTime(at)); err != nil {
		return fmt.Errorf("store: save project scan gate: %w", err)
	}
	return nil
}

// DeleteProjectGate drops a project's gate so apps fall back to the instance default.
func (s *SQLStore) DeleteProjectGate(ctx context.Context, projectID string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM project_supply_chain_policy WHERE project_id = ?`, projectID); err != nil {
		return fmt.Errorf("store: delete project scan gate: %w", err)
	}
	return nil
}

// ProjectPolicy returns a project's own gate and whether it is set.
func (s *Service) ProjectPolicy(ctx context.Context, projectID string) (GateMode, bool, error) {
	if s.deps.Projects == nil {
		return "", false, nil
	}
	return s.deps.Projects.GetProjectGate(ctx, projectID)
}

// SaveProjectPolicy sets or clears a project's gate from a UI word.
func (s *Service) SaveProjectPolicy(ctx context.Context, projectID, policy string) (GateMode, bool, error) {
	if s.deps.Projects == nil {
		return "", false, fmt.Errorf("%w: project policies are not available", ErrInvalid)
	}
	gate, inherit, err := ParseProjectPolicy(policy)
	if err != nil {
		return "", false, err
	}
	if inherit {
		return "", false, s.deps.Projects.DeleteProjectGate(ctx, projectID)
	}
	if gate != GateOff && !s.cfg.Enabled {
		return "", false, fmt.Errorf("%w: scanning is not enabled on this server", ErrInvalid)
	}
	if err := s.deps.Projects.SaveProjectGate(ctx, projectID, gate, s.now()); err != nil {
		return "", false, err
	}
	return gate, true, nil
}
