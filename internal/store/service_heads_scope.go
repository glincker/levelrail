package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
)

// ListServiceRouteHeads returns the same services as ListDesiredServices with only Name, AppID,
// NodeID, EnvironmentID, Domains, Port, HostPort, BindAddress and PublishedPorts set.
func (db *DB) ListServiceRouteHeads(ctx context.Context) ([]DesiredService, error) {
	// ref: bee55f4ee7b4
	rows, err := db.reader().QueryContext(ctx, `
		SELECT name, app_id, node_id, environment_id, domains, port, host_port, bind_address, published_ports
		FROM desired_services WHERE kind <> 'ci' ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("store: list service route heads: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []DesiredService
	for rows.Next() {
		var (
			s                  DesiredService
			appID, envID       sql.NullString
			hostPort           sql.NullInt64
			domains, published string
		)
		if err := rows.Scan(&s.Name, &appID, &s.NodeID, &envID, &domains, &s.Port, &hostPort, &s.BindAddress, &published); err != nil {
			return nil, fmt.Errorf("store: scan service route head: %w", err)
		}
		s.AppID, s.EnvironmentID = appID.String, envID.String
		if hostPort.Valid {
			v := int(hostPort.Int64)
			s.HostPort = &v
		}
		if err := json.Unmarshal([]byte(domains), &s.Domains); err != nil {
			return nil, fmt.Errorf("store: unmarshal service route head domains: %w", err)
		}
		if err := decodeJSONCol(published, &s.PublishedPorts); err != nil {
			return nil, fmt.Errorf("store: unmarshal service route head published ports: %w", err)
		}
		if len(s.PublishedPorts) == 0 {
			s.PublishedPorts = nil
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate service route heads: %w", err)
	}
	return out, nil
}

// ListServiceNamesByApp returns the names ListServicesByApp would, without the rows.
func (db *DB) ListServiceNamesByApp(ctx context.Context, appID string) ([]string, error) {
	rows, err := db.reader().QueryContext(ctx, `SELECT name FROM desired_services WHERE `+appMemberFilter+` ORDER BY name`, appID)
	if err != nil {
		return nil, fmt.Errorf("store: list service names for app %q: %w", appID, err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("store: scan service name: %w", err)
		}
		out = append(out, name)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate service names: %w", err)
	}
	return out, nil
}

// ListExecEnabledServiceNames returns the apps that allow exec and terminal access.
func (db *DB) ListExecEnabledServiceNames(ctx context.Context) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT name FROM desired_services WHERE exec_enabled <> 0`)
	if err != nil {
		return nil, fmt.Errorf("store: list exec enabled services: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("store: scan exec enabled service: %w", err)
		}
		out = append(out, name)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate exec enabled services: %w", err)
	}
	return out, nil
}
