package store

import (
	"context"
	"fmt"

	"github.com/glincker/levelrail/internal/startorder"
)

// ListStartAfter returns every app's start-after references, keyed by service name.
func (db *DB) ListStartAfter(ctx context.Context) (map[string][]startorder.Ref, error) {
	// ref: 7d7e544b9c08
	rows, err := db.QueryContext(ctx, `SELECT app, kind, target FROM app_start_after ORDER BY app, kind, target`)
	if err != nil {
		return nil, fmt.Errorf("store: list start-after: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string][]startorder.Ref{}
	for rows.Next() {
		var app, kind, target string
		if err := rows.Scan(&app, &kind, &target); err != nil {
			return nil, fmt.Errorf("store: scan start-after: %w", err)
		}
		out[app] = append(out[app], startorder.Ref{Kind: startorder.Kind(kind), Name: target})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: list start-after: %w", err)
	}
	return out, nil
}

// GetStartAfter returns what app starts after, empty when nothing is declared.
func (db *DB) GetStartAfter(ctx context.Context, app string) ([]startorder.Ref, error) {
	rows, err := db.QueryContext(ctx, `SELECT kind, target FROM app_start_after WHERE app = ? ORDER BY kind, target`, app)
	if err != nil {
		return nil, fmt.Errorf("store: get start-after %q: %w", app, err)
	}
	defer func() { _ = rows.Close() }()
	var out []startorder.Ref
	for rows.Next() {
		var kind, target string
		if err := rows.Scan(&kind, &target); err != nil {
			return nil, fmt.Errorf("store: scan start-after %q: %w", app, err)
		}
		out = append(out, startorder.Ref{Kind: startorder.Kind(kind), Name: target})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: get start-after %q: %w", app, err)
	}
	return out, nil
}

// SetStartAfter replaces app's references, refusing with startorder.ErrCycle
// an order that could never be satisfied.
func (db *DB) SetStartAfter(ctx context.Context, app string, refs []startorder.Ref) error {
	if len(refs) > 0 {
		graph, services, err := db.StartGraph(ctx)
		if err != nil {
			return err
		}
		self := startorder.App(app)
		graph[self] = append(composeEdges(services, app), ExpandStartRefs(services, refs)...)
		if err := graph.CycleFrom(self); err != nil {
			return fmt.Errorf("store: start-after %q: %w", app, err)
		}
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: set start-after %q: %w", app, err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `DELETE FROM app_start_after WHERE app = ?`, app); err != nil {
		return fmt.Errorf("store: clear start-after %q: %w", app, err)
	}
	for _, r := range refs {
		if _, err := tx.ExecContext(ctx, `INSERT INTO app_start_after (app, kind, target) VALUES (?, ?, ?)`, app, r.Kind, r.Name); err != nil {
			return fmt.Errorf("store: set start-after %q: %w", app, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: set start-after %q: %w", app, err)
	}
	return nil
}

// StartGraph is every app's declared order (start-after and compose depends_on)
// with app references expanded to services.
func (db *DB) StartGraph(ctx context.Context) (startorder.Graph, []DesiredService, error) {
	services, err := db.ListDesiredServices(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("store: start graph: %w", err)
	}
	declared, err := db.ListStartAfter(ctx)
	if err != nil {
		return nil, nil, err
	}
	graph := startorder.Graph{}
	for _, s := range services {
		edges := append(composeEdges(services, s.Name), ExpandStartRefs(services, declared[s.Name])...)
		if len(edges) > 0 {
			graph[startorder.App(s.Name)] = edges
		}
	}
	return graph, services, nil
}

func composeEdges(services []DesiredService, name string) []startorder.Ref {
	var out []startorder.Ref
	for _, s := range services {
		if s.Name != name || s.AppID == "" {
			continue
		}
		for _, dep := range s.DependsOn {
			out = append(out, startorder.App(s.AppID+"-"+dep))
		}
	}
	return out
}

// ExpandStartRefs resolves an app reference naming a multi-service app to each
// of its services. An unknown name is kept so it shows up as missing.
func ExpandStartRefs(services []DesiredService, refs []startorder.Ref) []startorder.Ref {
	var out []startorder.Ref
	for _, r := range refs {
		if r.Kind != startorder.KindApp {
			out = append(out, r)
			continue
		}
		var members []startorder.Ref
		exact := false
		for _, s := range services {
			if s.Name == r.Name {
				exact = true
				break
			}
			if s.AppID == r.Name {
				members = append(members, startorder.App(s.Name))
			}
		}
		if exact || len(members) == 0 {
			out = append(out, r)
			continue
		}
		out = append(out, members...)
	}
	return out
}
