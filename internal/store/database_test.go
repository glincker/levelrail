package store

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strconv"
	"testing"
)

func TestSaveAndGetDesiredDatabase(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	want := DesiredDatabase{Name: "main", Engine: EnginePostgres, Version: "16"}
	if err := db.SaveDesiredDatabase(ctx, want); err != nil {
		t.Fatalf("SaveDesiredDatabase() error = %v", err)
	}

	got, err := db.GetDesiredDatabase(ctx, "main")
	if err != nil {
		t.Fatalf("GetDesiredDatabase() error = %v", err)
	}
	// Identity is generated on insert; everything else must round-trip.
	want.InstanceID, want.CreatedAt, want.UpdatedAt, want.WALRoot = got.InstanceID, got.CreatedAt, got.UpdatedAt, got.WALRoot
	if *got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// TestSaveAndGetDesiredDatabase_MySQL reproduces the real bug migration
// 0016 fixes: desired_databases.engine originally carried a hardcoded
// CHECK (engine IN ('postgres', 'redis')) (0003_desired_databases.sql),
// so a mysql row failed at the SQLite layer even though every
// application-layer check (validateDatabaseResource,
// SupportedDatabaseEngines) already accepted it. Confirmed live via a
// real browser click-through before this test existed: "CHECK
// constraint failed: engine IN ('postgres', 'redis')".
func TestSaveAndGetDesiredDatabase_MySQL(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	want := DesiredDatabase{Name: "orders", Engine: EngineMySQL, Version: "8"}
	if err := db.SaveDesiredDatabase(ctx, want); err != nil {
		t.Fatalf("SaveDesiredDatabase() error = %v", err)
	}

	got, err := db.GetDesiredDatabase(ctx, "orders")
	if err != nil {
		t.Fatalf("GetDesiredDatabase() error = %v", err)
	}
	// Identity is generated on insert; everything else must round-trip.
	want.InstanceID, want.CreatedAt, want.UpdatedAt, want.WALRoot = got.InstanceID, got.CreatedAt, got.UpdatedAt, got.WALRoot
	if *got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestSaveAndGetDesiredDatabase_Resources(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	want := DesiredDatabase{
		Name:    "main",
		Engine:  EnginePostgres,
		Version: "16",
		Resources: &ServiceResources{
			MemoryBytes:     512 * 1024 * 1024,
			NanoCPUs:        500_000_000,
			SwapMemoryBytes: 1024 * 1024 * 1024,
			CPUSetCPUs:      "0-1",
		},
	}
	if err := db.SaveDesiredDatabase(ctx, want); err != nil {
		t.Fatalf("SaveDesiredDatabase() error = %v", err)
	}

	got, err := db.GetDesiredDatabase(ctx, "main")
	if err != nil {
		t.Fatalf("GetDesiredDatabase() error = %v", err)
	}
	if got.Resources == nil {
		t.Fatalf("Resources = nil, want %+v", want.Resources)
	}
	if *got.Resources != *want.Resources {
		t.Errorf("Resources = %+v, want %+v", got.Resources, want.Resources)
	}
}

// TestSaveAndGetDesiredDatabase_ResourcesNil confirms today's behavior
// (no resources column existed before this field) is unchanged for a
// database that never sets one: Resources round-trips as nil, not a
// zero-value *ServiceResources.
func TestSaveAndGetDesiredDatabase_ResourcesNil(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	want := DesiredDatabase{Name: "main", Engine: EnginePostgres, Version: "16"}
	if err := db.SaveDesiredDatabase(ctx, want); err != nil {
		t.Fatalf("SaveDesiredDatabase() error = %v", err)
	}

	got, err := db.GetDesiredDatabase(ctx, "main")
	if err != nil {
		t.Fatalf("GetDesiredDatabase() error = %v", err)
	}
	if got.Resources != nil {
		t.Errorf("Resources = %+v, want nil", got.Resources)
	}
}

func TestSaveDesiredDatabase_UpsertReplacesNotAccumulates(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "main", Engine: EnginePostgres, Version: "15"}); err != nil {
		t.Fatalf("first save: %v", err)
	}
	if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "main", Engine: EnginePostgres, Version: "16"}); err != nil {
		t.Fatalf("second save: %v", err)
	}

	got, err := db.GetDesiredDatabase(ctx, "main")
	if err != nil {
		t.Fatalf("GetDesiredDatabase() error = %v", err)
	}
	if got.Version != "16" {
		t.Errorf("Version = %q, want 16 (the second save's value)", got.Version)
	}

	all, err := db.ListDesiredDatabases(ctx)
	if err != nil {
		t.Fatalf("ListDesiredDatabases() error = %v", err)
	}
	if len(all) != 1 {
		t.Errorf("expected exactly 1 row after two saves to the same name, got %d", len(all))
	}
}

func TestGetDesiredDatabase_NotFound(t *testing.T) {
	db := openTestDB(t)
	_, err := db.GetDesiredDatabase(context.Background(), "never-saved")
	if !errors.Is(err, ErrDatabaseNotFound) {
		t.Errorf("error = %v, want ErrDatabaseNotFound", err)
	}
}

func TestListDesiredDatabases_OrderedByName(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	for _, name := range []string{"cache", "main", "analytics"} {
		if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: name, Engine: EngineRedis}); err != nil {
			t.Fatalf("save %q: %v", name, err)
		}
	}

	got, err := db.ListDesiredDatabases(ctx)
	if err != nil {
		t.Fatalf("ListDesiredDatabases() error = %v", err)
	}
	want := []string{"analytics", "cache", "main"}
	if len(got) != len(want) {
		t.Fatalf("expected %d databases, got %d", len(want), len(got))
	}
	for i, name := range want {
		if got[i].Name != name {
			t.Errorf("position %d: got %q, want %q (expected alphabetical order)", i, got[i].Name, name)
		}
	}
}

func TestUpdateDatabaseNode(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "main", Engine: EnginePostgres, Version: "16"}); err != nil {
		t.Fatalf("SaveDesiredDatabase() error = %v", err)
	}
	if err := db.UpdateDatabaseNode(ctx, "main", "node-1"); err != nil {
		t.Fatalf("UpdateDatabaseNode() error = %v", err)
	}

	got, err := db.GetDesiredDatabase(ctx, "main")
	if err != nil {
		t.Fatalf("GetDesiredDatabase() error = %v", err)
	}
	if got.NodeID != "node-1" {
		t.Errorf("NodeID = %q, want node-1", got.NodeID)
	}
}

func TestUpdateDatabaseNode_NotFound(t *testing.T) {
	db := openTestDB(t)
	err := db.UpdateDatabaseNode(context.Background(), "nonexistent", "node-1")
	if !errors.Is(err, ErrDatabaseNotFound) {
		t.Errorf("UpdateDatabaseNode() error = %v, want ErrDatabaseNotFound", err)
	}
}

func TestUpdateDatabaseSuspended(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "main", Engine: EnginePostgres, Version: "16"}); err != nil {
		t.Fatalf("SaveDesiredDatabase() error = %v", err)
	}

	if err := db.UpdateDatabaseSuspended(ctx, "main", true); err != nil {
		t.Fatalf("UpdateDatabaseSuspended(true) error = %v", err)
	}
	got, err := db.GetDesiredDatabase(ctx, "main")
	if err != nil {
		t.Fatalf("GetDesiredDatabase() error = %v", err)
	}
	if !got.Suspended {
		t.Error("Suspended = false, want true")
	}

	if err := db.UpdateDatabaseSuspended(ctx, "main", false); err != nil {
		t.Fatalf("UpdateDatabaseSuspended(false) error = %v", err)
	}
	got, err = db.GetDesiredDatabase(ctx, "main")
	if err != nil {
		t.Fatalf("GetDesiredDatabase() error = %v", err)
	}
	if got.Suspended {
		t.Error("Suspended = true, want false")
	}
}

func TestUpdateDatabaseSuspended_NotFound(t *testing.T) {
	db := openTestDB(t)
	err := db.UpdateDatabaseSuspended(context.Background(), "nonexistent", true)
	if !errors.Is(err, ErrDatabaseNotFound) {
		t.Errorf("UpdateDatabaseSuspended() error = %v, want ErrDatabaseNotFound", err)
	}
}

// TestSaveDesiredDatabase_ResaveDoesNotResetSuspended mirrors
// TestSaveDesiredService_RedeployDoesNotResetSuspended: an ordinary
// resave must not silently un-stop a stopped database.
func TestSaveDesiredDatabase_ResaveDoesNotResetSuspended(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "main", Engine: EnginePostgres, Version: "15"}); err != nil {
		t.Fatalf("initial save: %v", err)
	}
	if err := db.UpdateDatabaseSuspended(ctx, "main", true); err != nil {
		t.Fatalf("UpdateDatabaseSuspended() error = %v", err)
	}
	if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "main", Engine: EnginePostgres, Version: "16"}); err != nil {
		t.Fatalf("resave: %v", err)
	}

	got, err := db.GetDesiredDatabase(ctx, "main")
	if err != nil {
		t.Fatalf("GetDesiredDatabase() error = %v", err)
	}
	if got.Version != "16" {
		t.Errorf("Version = %q, want 16", got.Version)
	}
	if !got.Suspended {
		t.Error("Suspended = false, want true (a resave must not clear it)")
	}
}

func TestSetDatabasePITR(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "main", Engine: EnginePostgres, Version: "16"}); err != nil {
		t.Fatalf("initial save: %v", err)
	}

	got, err := db.GetDesiredDatabase(ctx, "main")
	if err != nil {
		t.Fatalf("GetDesiredDatabase() error = %v", err)
	}
	if got.PITREnabled || got.PITREnabledAt != "" {
		t.Fatalf("fresh database PITR = (%v, %q), want (false, \"\")", got.PITREnabled, got.PITREnabledAt)
	}

	if err := db.SetDatabasePITR(ctx, "main", true, "2026-09-20T00:00:00Z"); err != nil {
		t.Fatalf("SetDatabasePITR(true) error = %v", err)
	}
	got, err = db.GetDesiredDatabase(ctx, "main")
	if err != nil {
		t.Fatalf("GetDesiredDatabase() error = %v", err)
	}
	if !got.PITREnabled || got.PITREnabledAt != "2026-09-20T00:00:00Z" {
		t.Fatalf("after enable = (%v, %q), want (true, 2026-09-20T00:00:00Z)", got.PITREnabled, got.PITREnabledAt)
	}

	// A resave (e.g. an ordinary version bump) must not silently disable
	// PITR: only SetDatabasePITR ever writes these columns.
	if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "main", Engine: EnginePostgres, Version: "17"}); err != nil {
		t.Fatalf("resave: %v", err)
	}
	got, err = db.GetDesiredDatabase(ctx, "main")
	if err != nil {
		t.Fatalf("GetDesiredDatabase() error = %v", err)
	}
	if !got.PITREnabled {
		t.Error("PITREnabled = false after resave, want true (a resave must not clear it)")
	}

	// Disabling clears the flag but keeps the original enabled_at around
	// for display, rather than blanking it.
	if err := db.SetDatabasePITR(ctx, "main", false, ""); err != nil {
		t.Fatalf("SetDatabasePITR(false) error = %v", err)
	}
	got, err = db.GetDesiredDatabase(ctx, "main")
	if err != nil {
		t.Fatalf("GetDesiredDatabase() error = %v", err)
	}
	if got.PITREnabled {
		t.Error("PITREnabled = true after disable, want false")
	}
	if got.PITREnabledAt != "2026-09-20T00:00:00Z" {
		t.Errorf("PITREnabledAt after disable = %q, want it preserved", got.PITREnabledAt)
	}
}

func TestSetDatabasePITR_NotFound(t *testing.T) {
	db := openTestDB(t)
	err := db.SetDatabasePITR(context.Background(), "missing", true, "2026-09-20T00:00:00Z")
	if !errors.Is(err, ErrDatabaseNotFound) {
		t.Fatalf("error = %v, want ErrDatabaseNotFound", err)
	}
}

func TestSaveDesiredDatabase_ResaveDoesNotResetNodeID(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "main", Engine: EnginePostgres, Version: "15"}); err != nil {
		t.Fatalf("initial save: %v", err)
	}
	if err := db.UpdateDatabaseNode(ctx, "main", "node-1"); err != nil {
		t.Fatalf("UpdateDatabaseNode() error = %v", err)
	}
	if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "main", Engine: EnginePostgres, Version: "16"}); err != nil {
		t.Fatalf("resave: %v", err)
	}

	got, err := db.GetDesiredDatabase(ctx, "main")
	if err != nil {
		t.Fatalf("GetDesiredDatabase() error = %v", err)
	}
	if got.Version != "16" {
		t.Errorf("Version = %q, want 16", got.Version)
	}
	if got.NodeID != "node-1" {
		t.Errorf("NodeID = %q, want node-1 (a resave must not silently un-assign a placed database)", got.NodeID)
	}
}

// seedDatabaseWithProject saves a "main" database at version, a "proj_1"
// project, and attaches one to the other: the shared setup every
// project-attachment test below starts from.
func seedDatabaseWithProject(ctx context.Context, t *testing.T, db *DB, version string) {
	t.Helper()
	if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "main", Engine: EnginePostgres, Version: version}); err != nil {
		t.Fatalf("SaveDesiredDatabase() error = %v", err)
	}
	if err := db.SaveProject(ctx, Project{ID: "proj_1", Name: "my-saas", CreatedAt: "2026-08-14T00:00:00Z"}); err != nil {
		t.Fatalf("SaveProject() error = %v", err)
	}
	if err := db.UpdateDatabaseProject(ctx, "main", "proj_1"); err != nil {
		t.Fatalf("UpdateDatabaseProject() error = %v", err)
	}
}

func TestUpdateDatabaseProject(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	seedDatabaseWithProject(ctx, t, db, "16")

	got, err := db.GetDesiredDatabase(ctx, "main")
	if err != nil {
		t.Fatalf("GetDesiredDatabase() error = %v", err)
	}
	if got.ProjectID != "proj_1" {
		t.Errorf("ProjectID = %q, want proj_1", got.ProjectID)
	}
}

func TestUpdateDatabaseProject_NotFound(t *testing.T) {
	db := openTestDB(t)
	err := db.UpdateDatabaseProject(context.Background(), "nonexistent", "proj_1")
	if !errors.Is(err, ErrDatabaseNotFound) {
		t.Errorf("UpdateDatabaseProject() error = %v, want ErrDatabaseNotFound", err)
	}
}

func TestSaveDesiredDatabase_ResaveDoesNotResetProjectID(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	seedDatabaseWithProject(ctx, t, db, "15")
	if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "main", Engine: EnginePostgres, Version: "16"}); err != nil {
		t.Fatalf("resave: %v", err)
	}

	got, err := db.GetDesiredDatabase(ctx, "main")
	if err != nil {
		t.Fatalf("GetDesiredDatabase() error = %v", err)
	}
	if got.Version != "16" {
		t.Errorf("Version = %q, want 16", got.Version)
	}
	if got.ProjectID != "proj_1" {
		t.Errorf("ProjectID = %q, want proj_1 (a resave must not silently un-assign a project)", got.ProjectID)
	}
}

func TestDeleteDesiredDatabase(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "main", Engine: EngineRedis, Version: "7"}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	if err := db.DeleteDesiredDatabase(ctx, "main"); err != nil {
		t.Fatalf("DeleteDesiredDatabase() error = %v", err)
	}

	if _, err := db.GetDesiredDatabase(ctx, "main"); !errors.Is(err, ErrDatabaseNotFound) {
		t.Errorf("GetDesiredDatabase after delete: error = %v, want ErrDatabaseNotFound", err)
	}
}

func TestDeleteDesiredDatabase_NotFound(t *testing.T) {
	db := openTestDB(t)

	err := db.DeleteDesiredDatabase(context.Background(), "never-saved")
	if !errors.Is(err, ErrDatabaseNotFound) {
		t.Errorf("error = %v, want ErrDatabaseNotFound", err)
	}
}

func TestDeleteDesiredDatabase_DoesNotAffectOtherDatabases(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	for _, name := range []string{"cache", "main"} {
		if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: name, Engine: EngineRedis, Version: "7"}); err != nil {
			t.Fatalf("seed %q: %v", name, err)
		}
	}

	if err := db.DeleteDesiredDatabase(ctx, "main"); err != nil {
		t.Fatalf("DeleteDesiredDatabase() error = %v", err)
	}

	if _, err := db.GetDesiredDatabase(ctx, "cache"); err != nil {
		t.Errorf("unrelated database cache should be untouched, got error = %v", err)
	}
}

func TestSetDatabaseBackupSchedule(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "main", Engine: EnginePostgres, Version: "16"}); err != nil {
		t.Fatalf("SaveDesiredDatabase() error = %v", err)
	}
	target := seedBackupTarget(t, db)

	if err := db.SetDatabaseBackupSchedule(ctx, "main", target.ID, "0 3 * * *", 7, 30); err != nil {
		t.Fatalf("SetDatabaseBackupSchedule() error = %v", err)
	}

	got, err := db.GetDesiredDatabase(ctx, "main")
	if err != nil {
		t.Fatalf("GetDesiredDatabase() error = %v", err)
	}
	if got.BackupTargetID != target.ID {
		t.Errorf("BackupTargetID = %q, want %q", got.BackupTargetID, target.ID)
	}
	if got.BackupSchedule != "0 3 * * *" {
		t.Errorf("BackupSchedule = %q, want %q", got.BackupSchedule, "0 3 * * *")
	}
	if got.BackupRetain != 7 {
		t.Errorf("BackupRetain = %d, want 7", got.BackupRetain)
	}
	if got.BackupRetainDays != 30 {
		t.Errorf("BackupRetainDays = %d, want 30", got.BackupRetainDays)
	}
}

func TestSetDatabaseBackupSchedule_NotFound(t *testing.T) {
	db := openTestDB(t)
	err := db.SetDatabaseBackupSchedule(context.Background(), "nonexistent", "bkt_1", "0 3 * * *", 7, 0)
	if !errors.Is(err, ErrDatabaseNotFound) {
		t.Errorf("SetDatabaseBackupSchedule() error = %v, want ErrDatabaseNotFound", err)
	}
}

// TestSetDatabaseBackupSchedule_EmptyClears is the DELETE
// /api/v1/databases/{name}/backup-schedule path: passing empty targetID
// and schedule (retain forced to 0 by the caller) must return the
// database to its pre-scheduled, zero-value state, not merely leave a
// dangling schedule string with no target.
func TestSetDatabaseBackupSchedule_EmptyClears(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "main", Engine: EnginePostgres, Version: "16"}); err != nil {
		t.Fatalf("SaveDesiredDatabase() error = %v", err)
	}
	target := seedBackupTarget(t, db)
	if err := db.SetDatabaseBackupSchedule(ctx, "main", target.ID, "0 3 * * *", 7, 30); err != nil {
		t.Fatalf("SetDatabaseBackupSchedule() error = %v", err)
	}

	if err := db.SetDatabaseBackupSchedule(ctx, "main", "", "", 0, 0); err != nil {
		t.Fatalf("SetDatabaseBackupSchedule(clear) error = %v", err)
	}

	got, err := db.GetDesiredDatabase(ctx, "main")
	if err != nil {
		t.Fatalf("GetDesiredDatabase() error = %v", err)
	}
	if got.BackupTargetID != "" || got.BackupSchedule != "" || got.BackupRetain != 0 || got.BackupRetainDays != 0 {
		t.Errorf("after clear, got %+v, want all four fields zero-valued", got)
	}
}

// TestSetDatabaseBackupSchedule_TargetDeletedClearsColumn exercises
// migrations/0023's own ON DELETE SET NULL: deleting a backup_targets
// row a schedule points at must clear backup_target_id automatically,
// not leave it pointing at nothing.
func TestSetDatabaseBackupSchedule_TargetDeletedClearsColumn(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "main", Engine: EnginePostgres, Version: "16"}); err != nil {
		t.Fatalf("SaveDesiredDatabase() error = %v", err)
	}
	target := seedBackupTarget(t, db)
	if err := db.SetDatabaseBackupSchedule(ctx, "main", target.ID, "0 3 * * *", 7, 0); err != nil {
		t.Fatalf("SetDatabaseBackupSchedule() error = %v", err)
	}

	if err := db.DeleteBackupTarget(ctx, target.ID); err != nil {
		t.Fatalf("DeleteBackupTarget() error = %v", err)
	}

	got, err := db.GetDesiredDatabase(ctx, "main")
	if err != nil {
		t.Fatalf("GetDesiredDatabase() error = %v", err)
	}
	if got.BackupTargetID != "" {
		t.Errorf("BackupTargetID = %q after target delete, want empty (ON DELETE SET NULL)", got.BackupTargetID)
	}
	// backup_schedule is untouched by the FK action: only the target
	// reference is cleared, see SetDatabaseBackupSchedule's own doc
	// comment and internal/backup.Scheduler's own handling of this
	// half-configured state.
	if got.BackupSchedule != "0 3 * * *" {
		t.Errorf("BackupSchedule = %q after target delete, want it untouched", got.BackupSchedule)
	}
}

func TestListScheduledDatabases(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	target := seedBackupTarget(t, db)

	for _, name := range []string{"scheduled", "unscheduled"} {
		if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: name, Engine: EnginePostgres, Version: "16"}); err != nil {
			t.Fatalf("SaveDesiredDatabase(%s) error = %v", name, err)
		}
	}
	if err := db.SetDatabaseBackupSchedule(ctx, "scheduled", target.ID, "0 3 * * *", 7, 0); err != nil {
		t.Fatalf("SetDatabaseBackupSchedule() error = %v", err)
	}

	got, err := db.ListScheduledDatabases(ctx)
	if err != nil {
		t.Fatalf("ListScheduledDatabases() error = %v", err)
	}
	if len(got) != 1 || got[0].Name != "scheduled" {
		t.Fatalf("ListScheduledDatabases() = %+v, want exactly [scheduled]", got)
	}
}

// TestListScheduledDatabases_ExcludesHalfConfigured covers the exact
// scenario ListScheduledDatabases's own doc comment describes: a
// schedule string survives its target's deletion (the FK action only
// clears backup_target_id, see TestSetDatabaseBackupSchedule_
// TargetDeletedClearsColumn above), and that half-configured row must
// not show up as "scheduled" since it can never actually run.
func TestListScheduledDatabases_ExcludesHalfConfigured(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	target := seedBackupTarget(t, db)

	if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "main", Engine: EnginePostgres, Version: "16"}); err != nil {
		t.Fatalf("SaveDesiredDatabase() error = %v", err)
	}
	if err := db.SetDatabaseBackupSchedule(ctx, "main", target.ID, "0 3 * * *", 7, 0); err != nil {
		t.Fatalf("SetDatabaseBackupSchedule() error = %v", err)
	}
	if err := db.DeleteBackupTarget(ctx, target.ID); err != nil {
		t.Fatalf("DeleteBackupTarget() error = %v", err)
	}

	got, err := db.ListScheduledDatabases(ctx)
	if err != nil {
		t.Fatalf("ListScheduledDatabases() error = %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("ListScheduledDatabases() = %+v, want empty (target deleted, schedule half-configured)", got)
	}
}

// TestListDesiredDatabasesByNode is the database-kind counterpart to
// TestListDesiredServicesByNode (service_test.go), same drain/delete-guard
// callers.
func TestListDesiredDatabasesByNode(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	for _, d := range []DesiredDatabase{
		{Name: "main", Engine: EngineRedis, Version: "7"},
		{Name: "cache", Engine: EngineRedis, Version: "7"},
	} {
		if err := db.SaveDesiredDatabase(ctx, d); err != nil {
			t.Fatalf("SaveDesiredDatabase(%s) error = %v", d.Name, err)
		}
	}
	if err := db.UpdateDatabaseNode(ctx, "main", "node-1"); err != nil {
		t.Fatalf("UpdateDatabaseNode(main) error = %v", err)
	}
	// cache stays on the local node ("").

	got, err := db.ListDesiredDatabasesByNode(ctx, "node-1")
	if err != nil {
		t.Fatalf("ListDesiredDatabasesByNode(node-1) error = %v", err)
	}
	if len(got) != 1 || got[0].Name != "main" {
		t.Fatalf("ListDesiredDatabasesByNode(node-1) = %+v, want [main]", got)
	}

	gotEmpty, err := db.ListDesiredDatabasesByNode(ctx, "node-2")
	if err != nil {
		t.Fatalf("ListDesiredDatabasesByNode(node-2) error = %v", err)
	}
	if len(gotEmpty) != 0 {
		t.Errorf("ListDesiredDatabasesByNode(node-2) = %+v, want empty", gotEmpty)
	}
}

func TestListDesiredDatabasesByProject(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	for _, p := range []Project{{ID: "proj-1", Name: "one"}, {ID: "proj-2", Name: "two"}} {
		if err := db.SaveProject(ctx, p); err != nil {
			t.Fatalf("SaveProject(%s) error = %v", p.ID, err)
		}
	}
	for _, d := range []struct {
		name      string
		projectID string
	}{
		{"main", "proj-1"},
		{"cache", "proj-1"},
		{"other", "proj-2"},
	} {
		if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: d.name, Engine: EngineRedis, Version: "7"}); err != nil {
			t.Fatalf("SaveDesiredDatabase(%s) error = %v", d.name, err)
		}
		if err := db.UpdateDatabaseProject(ctx, d.name, d.projectID); err != nil {
			t.Fatalf("UpdateDatabaseProject(%s) error = %v", d.name, err)
		}
	}

	tests := []struct {
		name      string
		projectID string
		want      []string
	}{
		{name: "project with two databases", projectID: "proj-1", want: []string{"cache", "main"}},
		{name: "project with one database", projectID: "proj-2", want: []string{"other"}},
		{name: "unknown project", projectID: "proj-none", want: nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := db.ListDesiredDatabasesByProject(ctx, tt.projectID)
			if err != nil {
				t.Fatalf("ListDesiredDatabasesByProject(%q) error = %v", tt.projectID, err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("ListDesiredDatabasesByProject(%q) = %+v, want %v", tt.projectID, got, tt.want)
			}
			for i, name := range tt.want {
				if got[i].Name != name {
					t.Errorf("ListDesiredDatabasesByProject(%q)[%d].Name = %q, want %q", tt.projectID, i, got[i].Name, name)
				}
			}
		})
	}
}

func TestSetDatabasePublicAccess_AutoAssignsFromRange(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "main", Engine: EngineRedis, Version: "7"}); err != nil {
		t.Fatalf("SaveDesiredDatabase() error = %v", err)
	}

	port, err := db.SetDatabasePublicAccess(ctx, "main", true, 0, "")
	if err != nil {
		t.Fatalf("SetDatabasePublicAccess() error = %v", err)
	}
	if port < PublicPortRangeStart || port > PublicPortRangeEnd {
		t.Errorf("assigned port %d, want in [%d, %d]", port, PublicPortRangeStart, PublicPortRangeEnd)
	}

	got, err := db.GetDesiredDatabase(ctx, "main")
	if err != nil {
		t.Fatalf("GetDesiredDatabase() error = %v", err)
	}
	if !got.PubliclyAccessible || got.PublicPort != port {
		t.Errorf("got PubliclyAccessible=%v PublicPort=%d, want true %d", got.PubliclyAccessible, got.PublicPort, port)
	}
}

// TestDatabasePublicBindAddressMigration_BackfillsExistingPublicRows
// mirrors TestServiceBindAddressMigration_BackfillsExistingRowsToPublic's
// own technique (service_test.go): applies every migration up to, but
// not including, 0104_database_public_bind_address by hand, inserts a
// desired_databases row already publicly_accessible the way a pre-0099
// database would have one, then applies 0099 and checks the backfill.
// A database that was never publicly accessible must stay NULL, not
// backfilled to any value.
func TestDatabasePublicBindAddressMigration_BackfillsExistingPublicRows(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "levelrail.db")

	sqlDB, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		t.Fatalf("sql.Open() error = %v", err)
	}
	sqlDB.SetMaxOpenConns(1)
	db := &DB{DB: sqlDB}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("closing test db: %v", err)
		}
	})

	if _, err := db.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version    INTEGER PRIMARY KEY,
			name       TEXT NOT NULL,
			applied_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
		)
	`); err != nil {
		t.Fatalf("create schema_migrations: %v", err)
	}

	migrations, err := loadMigrations()
	if err != nil {
		t.Fatalf("loadMigrations() error = %v", err)
	}

	var bindAddressMigration *migration
	for i, m := range migrations {
		if m.name == "database_public_bind_address" {
			bindAddressMigration = &migrations[i]
			continue
		}
		if err := db.applyMigration(ctx, m); err != nil {
			t.Fatalf("apply migration %04d_%s: %v", m.version, m.name, err)
		}
	}
	if bindAddressMigration == nil {
		t.Fatal("database_public_bind_address migration not found among embedded migrations")
	}

	if _, err := db.ExecContext(ctx, `
		INSERT INTO desired_databases (name, engine, version, publicly_accessible, public_port, updated_at)
		VALUES ('legacy-cache', 'redis', '7', 1, 20000, '2026-08-01T00:00:00Z')
	`); err != nil {
		t.Fatalf("insert pre-migration public desired_databases row: %v", err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO desired_databases (name, engine, version, updated_at)
		VALUES ('legacy-main', 'postgres', '16', '2026-08-01T00:00:00Z')
	`); err != nil {
		t.Fatalf("insert pre-migration private desired_databases row: %v", err)
	}

	if err := db.applyMigration(ctx, *bindAddressMigration); err != nil {
		t.Fatalf("apply database_public_bind_address migration: %v", err)
	}

	public, err := db.GetDesiredDatabase(ctx, "legacy-cache")
	if err != nil {
		t.Fatalf("GetDesiredDatabase(legacy-cache) after backfill error = %v", err)
	}
	if public.PublicBindAddress != "public" {
		t.Errorf("backfilled PublicBindAddress = %q, want %q (preserve pre-existing exposure)", public.PublicBindAddress, "public")
	}

	private, err := db.GetDesiredDatabase(ctx, "legacy-main")
	if err != nil {
		t.Fatalf("GetDesiredDatabase(legacy-main) after backfill error = %v", err)
	}
	if private.PublicBindAddress != "" {
		t.Errorf("PublicBindAddress = %q, want empty for a database that was never publicly accessible", private.PublicBindAddress)
	}
}

// TestSetDatabasePublicAccess_BindAddressDefaultsToPrivate proves an
// empty requestedBindAddress resolves to DefaultBindAddress, the same
// "resolve and always persist a concrete value" guarantee
// SaveDesiredService gives BindAddress.
func TestSetDatabasePublicAccess_BindAddressDefaultsToPrivate(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "main", Engine: EngineRedis, Version: "7"}); err != nil {
		t.Fatalf("SaveDesiredDatabase() error = %v", err)
	}

	if _, err := db.SetDatabasePublicAccess(ctx, "main", true, 0, ""); err != nil {
		t.Fatalf("SetDatabasePublicAccess() error = %v", err)
	}

	got, err := db.GetDesiredDatabase(ctx, "main")
	if err != nil {
		t.Fatalf("GetDesiredDatabase() error = %v", err)
	}
	if got.PublicBindAddress != DefaultBindAddress {
		t.Errorf("PublicBindAddress = %q, want default %q", got.PublicBindAddress, DefaultBindAddress)
	}
}

// TestSetDatabasePublicAccess_ExplicitBindAddress proves an explicit
// requestedBindAddress round-trips as-is.
func TestSetDatabasePublicAccess_ExplicitBindAddress(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "main", Engine: EngineRedis, Version: "7"}); err != nil {
		t.Fatalf("SaveDesiredDatabase() error = %v", err)
	}

	if _, err := db.SetDatabasePublicAccess(ctx, "main", true, 0, "public"); err != nil {
		t.Fatalf("SetDatabasePublicAccess() error = %v", err)
	}

	got, err := db.GetDesiredDatabase(ctx, "main")
	if err != nil {
		t.Fatalf("GetDesiredDatabase() error = %v", err)
	}
	if got.PublicBindAddress != "public" {
		t.Errorf("PublicBindAddress = %q, want %q", got.PublicBindAddress, "public")
	}
}

// TestSetDatabasePublicAccess_DisableClearsBindAddress proves disabling
// clears public_bind_address back to "" (SQL NULL), the same treatment
// PublicPort itself already gets.
func TestSetDatabasePublicAccess_DisableClearsBindAddress(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "main", Engine: EngineRedis, Version: "7"}); err != nil {
		t.Fatalf("SaveDesiredDatabase() error = %v", err)
	}
	if _, err := db.SetDatabasePublicAccess(ctx, "main", true, 0, "public"); err != nil {
		t.Fatalf("enable SetDatabasePublicAccess() error = %v", err)
	}

	if _, err := db.SetDatabasePublicAccess(ctx, "main", false, 0, ""); err != nil {
		t.Fatalf("disable SetDatabasePublicAccess() error = %v", err)
	}

	got, err := db.GetDesiredDatabase(ctx, "main")
	if err != nil {
		t.Fatalf("GetDesiredDatabase() error = %v", err)
	}
	if got.PublicBindAddress != "" {
		t.Errorf("PublicBindAddress = %q, want empty after disabling", got.PublicBindAddress)
	}
}

func TestSetDatabasePublicAccess_ExplicitPort(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "main", Engine: EngineRedis, Version: "7"}); err != nil {
		t.Fatalf("SaveDesiredDatabase() error = %v", err)
	}

	port, err := db.SetDatabasePublicAccess(ctx, "main", true, 15432, "")
	if err != nil {
		t.Fatalf("SetDatabasePublicAccess() error = %v", err)
	}
	if port != 15432 {
		t.Errorf("port = %d, want 15432", port)
	}
}

// TestSetDatabasePublicAccess_ExplicitPortAlreadyTaken proves the
// friendly ErrPublicPortInUse path fires before the unique index ever
// would: two databases requesting the identical explicit port, second
// one must be rejected, first one's assignment untouched.
func TestSetDatabasePublicAccess_ExplicitPortAlreadyTaken(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	for _, name := range []string{"main", "cache"} {
		if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: name, Engine: EngineRedis, Version: "7"}); err != nil {
			t.Fatalf("SaveDesiredDatabase(%s) error = %v", name, err)
		}
	}
	if _, err := db.SetDatabasePublicAccess(ctx, "main", true, 15432, ""); err != nil {
		t.Fatalf("SetDatabasePublicAccess(main) error = %v", err)
	}

	_, err := db.SetDatabasePublicAccess(ctx, "cache", true, 15432, "")
	if !errors.Is(err, ErrPublicPortInUse) {
		t.Errorf("SetDatabasePublicAccess(cache) error = %v, want ErrPublicPortInUse", err)
	}

	got, err := db.GetDesiredDatabase(ctx, "cache")
	if err != nil {
		t.Fatalf("GetDesiredDatabase(cache) error = %v", err)
	}
	if got.PubliclyAccessible {
		t.Errorf("cache PubliclyAccessible = true, want false: the rejected claim must not have been written")
	}
}

// TestSetDatabasePublicAccess_ReenablingSamePortDoesNotConflictWithSelf
// proves claimPublicPort's own name-exclusion: re-running the same
// enable call for a database that already holds a port (e.g. a repeated
// PUT, or SaveDesiredDatabase's own upsert semantics being exercised
// again) must not treat the database's own prior claim as taken.
func TestSetDatabasePublicAccess_ReenablingSamePortDoesNotConflictWithSelf(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "main", Engine: EngineRedis, Version: "7"}); err != nil {
		t.Fatalf("SaveDesiredDatabase() error = %v", err)
	}
	if _, err := db.SetDatabasePublicAccess(ctx, "main", true, 15432, ""); err != nil {
		t.Fatalf("first SetDatabasePublicAccess() error = %v", err)
	}

	port, err := db.SetDatabasePublicAccess(ctx, "main", true, 15432, "")
	if err != nil {
		t.Fatalf("second SetDatabasePublicAccess() error = %v", err)
	}
	if port != 15432 {
		t.Errorf("port = %d, want 15432", port)
	}
}

func TestSetDatabasePublicAccess_DisableClearsPort(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "main", Engine: EngineRedis, Version: "7"}); err != nil {
		t.Fatalf("SaveDesiredDatabase() error = %v", err)
	}
	if _, err := db.SetDatabasePublicAccess(ctx, "main", true, 15432, ""); err != nil {
		t.Fatalf("enable SetDatabasePublicAccess() error = %v", err)
	}

	port, err := db.SetDatabasePublicAccess(ctx, "main", false, 0, "")
	if err != nil {
		t.Fatalf("disable SetDatabasePublicAccess() error = %v", err)
	}
	if port != 0 {
		t.Errorf("disable returned port %d, want 0", port)
	}

	got, err := db.GetDesiredDatabase(ctx, "main")
	if err != nil {
		t.Fatalf("GetDesiredDatabase() error = %v", err)
	}
	if got.PubliclyAccessible || got.PublicPort != 0 {
		t.Errorf("after disable, got PubliclyAccessible=%v PublicPort=%d, want false 0", got.PubliclyAccessible, got.PublicPort)
	}
}

func TestSetDatabasePublicAccess_NotFound(t *testing.T) {
	_, err := openTestDB(t).SetDatabasePublicAccess(context.Background(), "missing", true, 0, "")
	if !errors.Is(err, ErrDatabaseNotFound) {
		t.Errorf("SetDatabasePublicAccess() error = %v, want ErrDatabaseNotFound", err)
	}
}

// TestSetDatabasePublicAccess_RangeExhausted proves
// ErrPublicPortRangeExhausted actually fires once every port in range is
// claimed, exercised against a tiny synthetic range rather than filling
// the real 1000-port default one row at a time.
func TestSetDatabasePublicAccess_RangeExhausted(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "main", Engine: EngineRedis, Version: "7"}); err != nil {
		t.Fatalf("SaveDesiredDatabase() error = %v", err)
	}
	if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "other", Engine: EngineRedis, Version: "7"}); err != nil {
		t.Fatalf("SaveDesiredDatabase() error = %v", err)
	}
	// Claim every port in the real range via direct SQL, cheaper than
	// PublicPortRangeEnd-PublicPortRangeStart+1 individual API calls:
	// this test only needs claimPublicPort to see the range fully taken,
	// not to exercise SetDatabasePublicAccess's own commit path for each
	// one.
	if _, err := db.ExecContext(ctx, `UPDATE desired_databases SET publicly_accessible = 1, public_port = ? WHERE name = 'other'`, PublicPortRangeStart); err != nil {
		t.Fatalf("seed other's port: %v", err)
	}
	for p := PublicPortRangeStart + 1; p <= PublicPortRangeEnd; p++ {
		if _, err := db.ExecContext(ctx, `
			INSERT INTO desired_databases (name, engine, version, node_id, publicly_accessible, public_port, updated_at)
			VALUES (?, 'redis', '7', '', 1, ?, strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
		`, "filler-"+strconv.Itoa(p), p); err != nil {
			t.Fatalf("seed filler port %d: %v", p, err)
		}
	}

	_, err := db.SetDatabasePublicAccess(ctx, "main", true, 0, "")
	if !errors.Is(err, ErrPublicPortRangeExhausted) {
		t.Errorf("SetDatabasePublicAccess() error = %v, want ErrPublicPortRangeExhausted", err)
	}
}

func TestListBaseBackupScheduledDatabases(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	for _, name := range []string{"on", "pitr-off", "no-schedule"} {
		if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: name, Engine: EnginePostgres, Version: "16"}); err != nil {
			t.Fatalf("SaveDesiredDatabase(%s) error = %v", name, err)
		}
	}
	for _, name := range []string{"on", "no-schedule"} {
		if err := db.SetDatabasePITR(ctx, name, true, "2026-08-14T00:00:00Z"); err != nil {
			t.Fatalf("SetDatabasePITR(%s) error = %v", name, err)
		}
	}
	for _, name := range []string{"on", "pitr-off"} {
		if err := db.SetDatabaseBaseBackupSchedule(ctx, name, "0 4 * * 0", "bkt_x"); err != nil {
			t.Fatalf("SetDatabaseBaseBackupSchedule(%s) error = %v", name, err)
		}
	}

	got, err := db.ListBaseBackupScheduledDatabases(ctx)
	if err != nil {
		t.Fatalf("ListBaseBackupScheduledDatabases() error = %v", err)
	}
	if len(got) != 1 || got[0].Name != "on" || got[0].BaseBackupSchedule != "0 4 * * 0" || got[0].BaseBackupTargetID != "bkt_x" {
		t.Fatalf("got = %+v, want exactly [on] with its schedule", got)
	}
	if err := db.SetDatabaseBaseBackupSchedule(ctx, "missing", "", ""); !errors.Is(err, ErrDatabaseNotFound) {
		t.Errorf("missing database error = %v, want ErrDatabaseNotFound", err)
	}
}

func TestCreateDesiredDatabase_SecondCreateOfSameNameFails(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	ctx := context.Background()
	d := DesiredDatabase{Name: "dup", Engine: EnginePostgres, Version: "16"}
	if err := db.CreateDesiredDatabase(ctx, d); err != nil {
		t.Fatalf("first create: %v", err)
	}
	if err := db.CreateDesiredDatabase(ctx, d); !errors.Is(err, ErrDatabaseExists) {
		t.Fatalf("second create = %v, want ErrDatabaseExists", err)
	}
}

func TestDatabaseInstance_BackupsAreStampedAndNotSharedAcrossNameReuse(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "n", Engine: EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	first, _ := db.GetDesiredDatabase(ctx, "n")
	if first.InstanceID == "" || first.CreatedAt == "" {
		t.Fatalf("instance identity not set: %+v", first)
	}
	target := seedBackupTarget(t, db)
	if err := db.StartBackupHistory(ctx, BackupHistory{ID: "b1", DatabaseName: "n", TargetID: target.ID, ObjectKey: "k", StartedAt: "2026-08-14T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	b, _ := db.GetBackupHistory(ctx, "b1")
	if b.InstanceID != first.InstanceID || !first.OwnsBackup(b.InstanceID, b.StartedAt) {
		t.Fatalf("backup instance = %q, database = %q", b.InstanceID, first.InstanceID)
	}
	if err := db.DeleteDesiredDatabase(ctx, "n"); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "n", Engine: EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	second, _ := db.GetDesiredDatabase(ctx, "n")
	if second.InstanceID == first.InstanceID || second.OwnsBackup(b.InstanceID, b.StartedAt) {
		t.Fatalf("recreated database shares identity with the deleted one: %q", second.InstanceID)
	}
	// Save over an existing row must not rotate the identity.
	if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "n", Engine: EnginePostgres, Version: "17"}); err != nil {
		t.Fatal(err)
	}
	again, _ := db.GetDesiredDatabase(ctx, "n")
	if again.InstanceID != second.InstanceID || again.CreatedAt != second.CreatedAt {
		t.Errorf("identity changed on update: %+v vs %+v", again, second)
	}
}

func TestOwnsBackup_LegacyRowRules(t *testing.T) {
	t.Parallel()
	d := DesiredDatabase{InstanceID: "abc", CreatedAt: "2026-05-01T00:00:00Z"}
	cases := []struct {
		name, inst, started string
		want                bool
	}{
		{"same instance", "abc", "2020-01-01T00:00:00Z", true},
		{"other instance", "zzz", "2026-06-01T00:00:00Z", false},
		{"legacy after creation", "", "2026-06-01T00:00:00Z", true},
		{"legacy before creation", "", "2026-04-01T00:00:00Z", false},
		{"legacy unparsable", "", "soon", false},
	}
	for _, c := range cases {
		if got := d.OwnsBackup(c.inst, c.started); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestPausedScheduleKeepsConfig(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "main", Engine: EnginePostgres, Version: "16"}); err != nil {
		t.Fatalf("SaveDesiredDatabase() error = %v", err)
	}
	target := seedBackupTarget(t, db)
	if err := db.SetDatabaseBackupSchedule(ctx, "main", target.ID, "0 3 * * *", 7, 30); err != nil {
		t.Fatalf("SetDatabaseBackupSchedule() error = %v", err)
	}
	if err := db.SetServiceVolumeBackupSchedule(ctx, "web", "data", target.ID, "0 4 * * *", 3, 0, ""); err != nil {
		t.Fatalf("SetServiceVolumeBackupSchedule() error = %v", err)
	}
	if err := db.SetDatabaseBackupPaused(ctx, "main", true); err != nil {
		t.Fatalf("SetDatabaseBackupPaused() error = %v", err)
	}
	if err := db.SetServiceVolumeBackupPaused(ctx, "web", "data", true); err != nil {
		t.Fatalf("SetServiceVolumeBackupPaused() error = %v", err)
	}
	if dbs, _ := db.ListScheduledDatabases(ctx); len(dbs) != 0 {
		t.Errorf("paused database still scheduled: %+v", dbs)
	}
	if vols, _ := db.ListScheduledServiceVolumes(ctx); len(vols) != 0 {
		t.Errorf("paused volume still scheduled: %+v", vols)
	}
	got, _ := db.GetDesiredDatabase(ctx, "main")
	if !got.BackupPaused || got.BackupSchedule != "0 3 * * *" || got.BackupRetain != 7 {
		t.Errorf("paused config = %+v, want kept schedule and paused flag", got)
	}
	if err := db.SetDatabaseBackupPaused(ctx, "main", false); err != nil {
		t.Fatalf("resume error = %v", err)
	}
	if dbs, _ := db.ListScheduledDatabases(ctx); len(dbs) != 1 {
		t.Errorf("resumed database not scheduled: %+v", dbs)
	}
	if err := db.SetServiceVolumeBackupPaused(ctx, "web", "none", true); !errors.Is(err, ErrServiceVolumeBackupNotFound) {
		t.Errorf("missing volume error = %v, want ErrServiceVolumeBackupNotFound", err)
	}
}

func TestCreateDesiredDatabase_RefusesReservedName(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	err := db.CreateDesiredDatabase(context.Background(), DesiredDatabase{Name: "vault", Engine: EnginePostgres, Version: "16"})
	if !errors.Is(err, ErrInvalidServiceName) {
		t.Fatalf("create = %v, want ErrInvalidServiceName", err)
	}
}
