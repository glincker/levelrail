package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Grantable Cloudflare hub actions in display order.
const (
	CloudflareActionView         = "cloudflare.view"
	CloudflareActionDNSWrite     = "cloudflare.dns.write"
	CloudflareActionTunnelsWrite = "cloudflare.tunnels.write"
	CloudflareActionWorkersWrite = "cloudflare.workers.write"
	CloudflareActionR2Write      = "cloudflare.r2.write"
	CloudflareActionAccessWrite  = "cloudflare.access.write"
	CloudflareActionEdgeWrite    = "cloudflare.edge.write"
	CloudflareActionDriftResolve = "cloudflare.drift.resolve"
	CloudflareActionShare        = "cloudflare.share"
)

// Actions that only root may hold, whatever a grant says.
const (
	CloudflareActionTokensManage = "cloudflare.tokens.manage"
	CloudflareActionRegistrar    = "registrar"
)

// CloudflareActionInfo describes one grantable action for pickers and the route ability mapping.
type CloudflareActionInfo struct {
	Name  string   `json:"name"`
	Tier  string   `json:"tier"`
	Areas []string `json:"areas"`
}

// CloudflareGrantActions lists every grantable action with its tier and the areas it applies to.
func CloudflareGrantActions() []CloudflareActionInfo {
	// ref: dd342734c73d
	return []CloudflareActionInfo{
		{CloudflareActionView, "read", []string{}},
		{CloudflareActionDNSWrite, "write:sensitive", []string{"dns"}},
		{CloudflareActionTunnelsWrite, "write:sensitive", []string{"tunnels"}},
		{CloudflareActionWorkersWrite, "write:sensitive", []string{"workers"}},
		{CloudflareActionR2Write, "write:sensitive", []string{"r2"}},
		{CloudflareActionAccessWrite, "write:sensitive", []string{"access"}},
		{CloudflareActionEdgeWrite, "write:sensitive", []string{"edge"}},
		{CloudflareActionDriftResolve, "write", []string{}},
		{CloudflareActionShare, "write:sensitive", []string{}},
	}
}

// CloudflareNeverGrantable lists the actions only root holds.
func CloudflareNeverGrantable() []string {
	return []string{CloudflareActionTokensManage, CloudflareActionRegistrar}
}

// IsCloudflareGrantable reports whether a grant may carry the action.
func IsCloudflareGrantable(action string) bool {
	for _, a := range CloudflareGrantActions() {
		if a.Name == action {
			return true
		}
	}
	return false
}

var (
	cloudflareZoneIDPattern = regexp.MustCompile(`^[a-f0-9]{32}$`)

	// ErrCloudflareGrantNotFound means no grant with that id exists in the org.
	ErrCloudflareGrantNotFound = errors.New("store: cloudflare grant not found")
	// ErrCloudflareGrantExists means the team already holds a grant on that scope.
	ErrCloudflareGrantExists = errors.New("store: cloudflare grant already exists for this team and scope")
	// ErrCloudflareScopeInvalid means the scope string is not one of the four shapes.
	ErrCloudflareScopeInvalid = errors.New("store: invalid cloudflare scope")
)

var (
	cloudflareZoneAreas    = []string{"dns", "edge"}
	cloudflareAccountAreas = []string{"tunnels", "workers", "r2", "access"}
)

// CloudflareScope is a parsed grant scope or the resource a route touches.
// Zone and Area both empty is the account.
type CloudflareScope struct {
	Zone string
	Area string
}

// ParseCloudflareScope accepts account, zone:<id>, zone:<id>/area:<dns|edge> and account/area:<tunnels|workers|r2|access>.
func ParseCloudflareScope(s string) (CloudflareScope, error) {
	switch {
	case s == "account":
		return CloudflareScope{}, nil
	case strings.HasPrefix(s, "account/area:"):
		area := strings.TrimPrefix(s, "account/area:")
		if !slices.Contains(cloudflareAccountAreas, area) {
			return CloudflareScope{}, ErrCloudflareScopeInvalid
		}
		return CloudflareScope{Area: area}, nil
	case strings.HasPrefix(s, "zone:"):
		zone, area, hasArea := strings.Cut(strings.TrimPrefix(s, "zone:"), "/area:")
		if !cloudflareZoneIDPattern.MatchString(zone) {
			return CloudflareScope{}, ErrCloudflareScopeInvalid
		}
		if hasArea && !slices.Contains(cloudflareZoneAreas, area) {
			return CloudflareScope{}, ErrCloudflareScopeInvalid
		}
		return CloudflareScope{Zone: zone, Area: area}, nil
	}
	return CloudflareScope{}, ErrCloudflareScopeInvalid
}

// String is the canonical grant scope string.
func (c CloudflareScope) String() string {
	switch {
	case c.Zone == "" && c.Area == "":
		return "account"
	case c.Zone == "":
		return "account/area:" + c.Area
	case c.Area == "":
		return "zone:" + c.Zone
	}
	return "zone:" + c.Zone + "/area:" + c.Area
}

// Covers reports whether a grant on c reaches the resource res.
func (c CloudflareScope) Covers(res CloudflareScope) bool {
	switch {
	case c.Zone == "" && c.Area == "":
		return true
	case c.Zone == "":
		return res.Zone == "" && res.Area == c.Area
	}
	return res.Zone == c.Zone && (c.Area == "" || res.Area == c.Area)
}

// CloudflareGrant gives one team a set of actions on a scope. A nil ExpiresAt never expires.
type CloudflareGrant struct {
	ID        string
	OrgID     string
	TeamID    string
	Scope     string
	Actions   []string
	ExpiresAt *time.Time
	CreatedBy string
	CreatedAt time.Time
}

// ValidateCloudflareGrant checks the scope shape and that every action is grantable.
func ValidateCloudflareGrant(g CloudflareGrant) error {
	if g.OrgID == "" || g.TeamID == "" {
		return errors.New("store: a cloudflare grant needs an org and a team")
	}
	if _, err := ParseCloudflareScope(g.Scope); err != nil {
		return err
	}
	if len(g.Actions) == 0 {
		return errors.New("store: a cloudflare grant needs at least one action")
	}
	for _, a := range g.Actions {
		if !IsCloudflareGrantable(a) {
			return fmt.Errorf("store: action %q cannot be granted", a)
		}
	}
	return nil
}

const cloudflareGrantCols = `id, org_id, team_id, scope, actions, expires_at, created_by, created_at`

// CreateCloudflareGrant inserts a grant; a second one for the same team and scope returns ErrCloudflareGrantExists.
func (db *DB) CreateCloudflareGrant(ctx context.Context, g CloudflareGrant) error {
	if err := ValidateCloudflareGrant(g); err != nil {
		return err
	}
	actions, err := encodeCloudflareActions(g.Actions)
	if err != nil {
		return err
	}
	if g.CreatedAt.IsZero() {
		g.CreatedAt = time.Now().UTC()
	}
	_, err = db.ExecContext(ctx, `INSERT INTO cloudflare_grants (`+cloudflareGrantCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		g.ID, g.OrgID, g.TeamID, g.Scope, actions, cloudflareGrantExpiry(g.ExpiresAt), g.CreatedBy, formatTime(g.CreatedAt))
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed") {
			return ErrCloudflareGrantExists
		}
		return fmt.Errorf("store: create cloudflare grant: %w", err)
	}
	return nil
}

// GetCloudflareGrant loads one grant of the org.
func (db *DB) GetCloudflareGrant(ctx context.Context, orgID, id string) (CloudflareGrant, error) {
	g, err := scanCloudflareGrant(db.QueryRowContext(ctx, `SELECT `+cloudflareGrantCols+` FROM cloudflare_grants WHERE org_id = ? AND id = ?`, orgID, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return CloudflareGrant{}, ErrCloudflareGrantNotFound
	}
	if err != nil {
		return CloudflareGrant{}, fmt.Errorf("store: get cloudflare grant: %w", err)
	}
	return g, nil
}

// ListCloudflareGrants returns the org's grants, optionally narrowed to a team or an exact scope.
func (db *DB) ListCloudflareGrants(ctx context.Context, orgID, teamID, scope string) ([]CloudflareGrant, error) {
	where, args := `WHERE org_id = ?`, []any{orgID}
	if teamID != "" {
		where += ` AND team_id = ?`
		args = append(args, teamID)
	}
	if scope != "" {
		where += ` AND scope = ?`
		args = append(args, scope)
	}
	return db.queryCloudflareGrants(ctx, where, args...)
}

// ListCloudflareGrantsForTeams returns the grants any of the teams hold in the org. Expired rows are
// included so the pure authz check owns the expiry decision.
func (db *DB) ListCloudflareGrantsForTeams(ctx context.Context, orgID string, teamIDs []string) ([]CloudflareGrant, error) {
	if len(teamIDs) == 0 {
		return []CloudflareGrant{}, nil
	}
	marks := strings.TrimSuffix(strings.Repeat("?,", len(teamIDs)), ",")
	args := []any{orgID}
	for _, t := range teamIDs {
		args = append(args, t)
	}
	return db.queryCloudflareGrants(ctx, `WHERE org_id = ? AND team_id IN (`+marks+`)`, args...)
}

// UpdateCloudflareGrant replaces the actions and expiry of one grant.
func (db *DB) UpdateCloudflareGrant(ctx context.Context, g CloudflareGrant) error {
	if err := ValidateCloudflareGrant(g); err != nil {
		return err
	}
	actions, err := encodeCloudflareActions(g.Actions)
	if err != nil {
		return err
	}
	res, err := db.ExecContext(ctx, `UPDATE cloudflare_grants SET actions = ?, expires_at = ? WHERE org_id = ? AND id = ?`,
		actions, cloudflareGrantExpiry(g.ExpiresAt), g.OrgID, g.ID)
	if err != nil {
		return fmt.Errorf("store: update cloudflare grant: %w", err)
	}
	return rowsAffectedOrNotFound(res, ErrCloudflareGrantNotFound, "update cloudflare grant %q", g.ID)
}

// DeleteCloudflareGrant removes one grant of the org.
func (db *DB) DeleteCloudflareGrant(ctx context.Context, orgID, id string) error {
	res, err := db.ExecContext(ctx, `DELETE FROM cloudflare_grants WHERE org_id = ? AND id = ?`, orgID, id)
	if err != nil {
		return fmt.Errorf("store: delete cloudflare grant: %w", err)
	}
	return rowsAffectedOrNotFound(res, ErrCloudflareGrantNotFound, "delete cloudflare grant %q", id)
}

func (db *DB) queryCloudflareGrants(ctx context.Context, where string, args ...any) ([]CloudflareGrant, error) {
	rows, err := db.QueryContext(ctx, `SELECT `+cloudflareGrantCols+` FROM cloudflare_grants `+where+` ORDER BY created_at, id`, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list cloudflare grants: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []CloudflareGrant{}
	for rows.Next() {
		g, err := scanCloudflareGrant(rows.Scan)
		if err != nil {
			return nil, fmt.Errorf("store: scan cloudflare grant: %w", err)
		}
		out = append(out, g)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate cloudflare grants: %w", err)
	}
	return out, nil
}

func encodeCloudflareActions(actions []string) (string, error) {
	raw, err := json.Marshal(slices.Compact(slices.Sorted(slices.Values(actions))))
	if err != nil {
		return "", fmt.Errorf("store: encode grant actions: %w", err)
	}
	return string(raw), nil
}

func cloudflareGrantExpiry(t *time.Time) string {
	if t == nil {
		return ""
	}
	return formatTime(*t)
}

func scanCloudflareGrant(scan func(dest ...any) error) (CloudflareGrant, error) {
	var (
		g                         CloudflareGrant
		actions, expires, created string
	)
	if err := scan(&g.ID, &g.OrgID, &g.TeamID, &g.Scope, &actions, &expires, &g.CreatedBy, &created); err != nil {
		return CloudflareGrant{}, err
	}
	if err := json.Unmarshal([]byte(actions), &g.Actions); err != nil {
		return CloudflareGrant{}, fmt.Errorf("decode actions: %w", err)
	}
	if expires != "" {
		t, err := time.Parse(time.RFC3339Nano, expires)
		if err != nil {
			return CloudflareGrant{}, fmt.Errorf("parse expires_at: %w", err)
		}
		g.ExpiresAt = &t
	}
	var err error
	if g.CreatedAt, err = time.Parse(time.RFC3339Nano, created); err != nil {
		return CloudflareGrant{}, fmt.Errorf("parse created_at: %w", err)
	}
	return g, nil
}
