package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/spec"
)

// NameKind says which kind of resource holds a name in the shared secret namespace.
type NameKind string

// Name kinds that can hold a name.
const (
	NameKindReserved NameKind = "reserved"
	NameKindApp      NameKind = "app"
	NameKindDatabase NameKind = "database"
	NameKindStack    NameKind = "stack"
	NameKindParked   NameKind = "parked"
	// NameKindVolume is only asked of the new name guard, with the full name of the volume on the server.
	NameKindVolume NameKind = "volume"
)

// ErrNameTaken is returned when a name is held by a different kind of resource.
var ErrNameTaken = errors.New("store: name is not available")

// ErrNameInUseOnServer is ErrNameTaken for a name held by something this database does not know.
var ErrNameInUseOnServer = fmt.Errorf("%w: the name is in use on the server", ErrNameTaken)

// ErrNameNotChecked is ErrNameTaken for a name nobody could look up on the server.
var ErrNameNotChecked = fmt.Errorf("%w: the name could not be checked on the server", ErrNameTaken)

// NewNameGuard vets a name that has no row of its kind yet, and a volume its app does not have yet.
// A returned error refuses the save.
type NewNameGuard func(ctx context.Context, name string, kind NameKind) error

// SetNewNameGuard installs the guard every new app and database passes through. Nil removes it.
func (db *DB) SetNewNameGuard(g NewNameGuard) {
	if g == nil {
		db.nameGuard.Store(nil)
		return
	}
	db.nameGuard.Store(&g)
}

type nameTakeBackKey struct{}

// WithNameTakeBack lets a save under exactly this name pass the new name guard. Only a handler that checked
// that the caller may have what already runs under the name sets it, never a request field.
func WithNameTakeBack(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, nameTakeBackKey{}, name)
}

func (db *DB) checkNewNameOnServer(ctx context.Context, name string, own NameKind) error {
	g := db.nameGuard.Load()
	if g == nil {
		return nil
	}
	if back, ok := ctx.Value(nameTakeBackKey{}).(string); ok && back == name {
		return nil
	}
	return (*g)(ctx, name, own)
}

// HeldVolumeError refuses a volume that an app does not have yet and the new name guard does not let it have.
type HeldVolumeError struct {
	Volume string
	Err    error
}

func (e *HeldVolumeError) Error() string {
	if errors.Is(e.Err, ErrNameNotChecked) {
		return fmt.Sprintf("it could not be checked whether volume %q is in use on the server; check that Docker is running, then try again", e.Volume)
	}
	return fmt.Sprintf("volume %q is in use on the server by something the restored database does not know; choose another volume name, or ask an instance admin to look at it under Settings, Containers", e.Volume)
}

func (e *HeldVolumeError) Unwrap() error { return e.Err }

// CheckNewServiceVolumes runs the new name guard for each volume the stored row of app does not have.
func (db *DB) CheckNewServiceVolumes(ctx context.Context, app string, volumes []ServiceVolume) error {
	if len(volumes) == 0 || db.nameGuard.Load() == nil {
		return nil
	}
	if back, ok := ctx.Value(nameTakeBackKey{}).(string); ok && back == app {
		return nil
	}
	var raw string
	err := db.QueryRowContext(ctx, `SELECT volumes FROM desired_services WHERE name = ?`, app).Scan(&raw)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("store: read volumes of %q: %w", app, err)
	}
	var stored []ServiceVolume
	if json.Unmarshal([]byte(raw), &stored) != nil {
		// No row, or a damaged list: every volume is asked about.
		stored = nil
	}
	for _, v := range volumes {
		if v.Name == "" || slices.ContainsFunc(stored, func(s ServiceVolume) bool { return s.Name == v.Name }) {
			continue
		}
		// A volume recorded for this very app instance is its own, for example one that was detached before.
		if own, err := db.ownsVolume(ctx, app, v.Name); err != nil {
			return err
		} else if own {
			continue
		}
		if err := db.checkNewNameOnServer(ctx, v.Name, NameKindVolume); err != nil {
			return &HeldVolumeError{Volume: v.Name, Err: err}
		}
	}
	return nil
}

// ownsVolume only reads: ServiceInstanceID would record an instance for an app that is about to be refused.
func (db *DB) ownsVolume(ctx context.Context, app, volume string) (bool, error) {
	var own bool
	err := db.QueryRowContext(ctx, `
		SELECT EXISTS(SELECT 1 FROM app_volume_owners o
			JOIN service_instances i ON i.instance_id = o.instance_id
			WHERE o.volume_name = ? AND i.name = ?)`, volume, app).Scan(&own)
	if err != nil {
		return false, fmt.Errorf("store: read owner of volume %q: %w", volume, err)
	}
	return own, nil
}

// NameHolder returns the kind holding name in the shared namespace of apps,
// databases, compose stacks, parked deleted names and reserved names, or "" when free.
func (db *DB) NameHolder(ctx context.Context, name string) (NameKind, error) {
	if spec.IsReservedName(name) {
		return NameKindReserved, nil
	}
	checks := []struct {
		kind  NameKind
		query string
		args  []any
	}{
		{NameKindApp, `SELECT EXISTS(SELECT 1 FROM desired_services WHERE name = ?)`, []any{name}},
		{NameKindDatabase, `SELECT EXISTS(SELECT 1 FROM desired_databases WHERE name = ?)`, []any{name}},
		{NameKindStack, `SELECT EXISTS(SELECT 1 FROM desired_services WHERE app_id = ? AND name <> app_id)`, []any{name}},
		{NameKindParked, `SELECT EXISTS(SELECT 1 FROM recently_deleted WHERE name = ?)`, []any{name}},
	}
	for _, c := range checks {
		var found bool
		if err := db.QueryRowContext(ctx, c.query, c.args...).Scan(&found); err != nil {
			return "", fmt.Errorf("store: check name %q: %w", name, err)
		}
		if found {
			return c.kind, nil
		}
	}
	return "", nil
}

// refuseCrossKindName fails when a name is held by a kind other than own, ignoring parked rows
// because a restore reuses its parked name.
func (db *DB) refuseCrossKindName(ctx context.Context, name string, own NameKind) error {
	for _, other := range []NameKind{NameKindApp, NameKindDatabase, NameKindStack} {
		if other == own {
			continue
		}
		var found bool
		var query string
		switch other {
		case NameKindApp:
			query = `SELECT EXISTS(SELECT 1 FROM desired_services WHERE name = ?)`
		case NameKindDatabase:
			query = `SELECT EXISTS(SELECT 1 FROM desired_databases WHERE name = ?)`
		default:
			query = `SELECT EXISTS(SELECT 1 FROM desired_services WHERE app_id = ? AND name <> app_id)`
		}
		if err := db.QueryRowContext(ctx, query, name).Scan(&found); err != nil {
			return fmt.Errorf("store: check name %q: %w", name, err)
		}
		if found {
			return fmt.Errorf("%w: %q", ErrNameTaken, name)
		}
	}
	return nil
}

// checkNewNameKind applies the cross-kind rule to a name that has no row of its own kind yet,
// so a collision already in the data never blocks saving the existing row.
func (db *DB) checkNewNameKind(ctx context.Context, name string, own NameKind) error {
	table := "desired_services"
	if own == NameKindDatabase {
		table = "desired_databases"
	}
	var exists bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM `+table+` WHERE name = ?)`, name).Scan(&exists); err != nil {
		return fmt.Errorf("store: check name %q: %w", name, err)
	}
	if exists {
		return nil
	}
	if err := db.checkNewNameOnServer(ctx, name, own); err != nil {
		return err
	}
	if own == NameKindDatabase {
		if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM external_databases WHERE name = ?)`, name).Scan(&exists); err != nil {
			return fmt.Errorf("store: check external name %q: %w", name, err)
		}
		if exists {
			return fmt.Errorf("%w: %q", ErrNameTaken, name)
		}
	}
	return db.refuseCrossKindName(ctx, name, own)
}

// NameCollision is one name held by more than one kind.
type NameCollision struct {
	Name  string
	Kinds []NameKind
}

// NameCollisions lists names already held by two kinds (app and database, or app and stack, or database and stack).
func (db *DB) NameCollisions(ctx context.Context) ([]NameCollision, error) {
	// Retained deploy copies and candidates share their app's app_id without making it a stack.
	const ownCopies = ` AND s.name NOT IN (SELECT service_name FROM deploy_urls UNION ALL SELECT service_name FROM deploy_candidates)`
	// A preview or branch deploy is one app: its own service and its helpers (the mail catcher) share an app_id.
	const ownPreview = ` AND NOT (o.app_id = s.app_id AND s.app_id IN (SELECT preview_app_id FROM preview_environments UNION ALL SELECT deploy_app_id FROM branch_deploys))`
	rows, err := db.QueryContext(ctx, `
		SELECT d.name, 'app' FROM desired_databases d JOIN desired_services s ON s.name = d.name
		UNION ALL
		SELECT s.app_id, 'stack_database' FROM desired_services s JOIN desired_databases d ON d.name = s.app_id WHERE s.name <> s.app_id`+ownCopies+`
		UNION ALL
		SELECT s.app_id, 'stack_app' FROM desired_services s JOIN desired_services o ON o.name = s.app_id WHERE s.name <> s.app_id`+ownCopies+ownPreview)
	if err != nil {
		return nil, fmt.Errorf("store: list name collisions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	byName := map[string][]NameKind{}
	for rows.Next() {
		var name, tag string
		if err := rows.Scan(&name, &tag); err != nil {
			return nil, fmt.Errorf("store: scan name collision: %w", err)
		}
		kinds := byName[name]
		switch tag {
		case "app":
			kinds = append(kinds, NameKindApp, NameKindDatabase)
		case "stack_database":
			kinds = append(kinds, NameKindStack, NameKindDatabase)
		default:
			kinds = append(kinds, NameKindStack, NameKindApp)
		}
		byName[name] = kinds
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]NameCollision, 0, len(byName))
	for name, kinds := range byName {
		out = append(out, NameCollision{Name: name, Kinds: uniqueKinds(kinds)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func uniqueKinds(in []NameKind) []NameKind {
	seen := map[NameKind]bool{}
	var out []NameKind
	for _, k := range in {
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	sort.Slice(out, func(i, j int) bool { return string(out[i]) < string(out[j]) })
	return out
}

// String joins kinds for display.
func (c NameCollision) String() string {
	parts := make([]string, len(c.Kinds))
	for i, k := range c.Kinds {
		parts[i] = string(k)
	}
	return c.Name + " (" + strings.Join(parts, ", ") + ")"
}

// checkStackNameNotDatabase refuses a new stack member whose stack name is a database name,
// since the stack's generated values would land in the database's credential namespace.
func (db *DB) checkStackNameNotDatabase(ctx context.Context, svc DesiredService) error {
	if svc.AppID == "" || svc.AppID == svc.Name {
		return nil
	}
	var exists, member bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM desired_services WHERE name = ?)`, svc.Name).Scan(&member); err != nil {
		return fmt.Errorf("store: check name %q: %w", svc.Name, err)
	}
	if member {
		return nil
	}
	if err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM desired_databases WHERE name = ?)`, svc.AppID).Scan(&exists); err != nil {
		return fmt.Errorf("store: check name %q: %w", svc.AppID, err)
	}
	if exists {
		return fmt.Errorf("%w: %q", ErrNameTaken, svc.AppID)
	}
	return nil
}
