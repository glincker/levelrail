package backup

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

type fixedPassword struct{}

func (fixedPassword) Resolve(context.Context, string, string) (string, error) { return "pw", nil }

// mysqlRuntimeFake answers as MySQL 8.0 everywhere except in the private target container.
type mysqlRuntimeFake struct {
	badVersions int
	deniedLogin bool
	*upgradeRuntimeFake
	extraLogin string
	targetRows string
	leftover   string
}

func (f *mysqlRuntimeFake) InspectByName(ctx context.Context, name string) (*docker.ContainerState, error) {
	if name == f.leftover && !strings.Contains(f.opsJoined(), "remove "+name) {
		return &docker.ContainerState{ID: name, Running: true}, nil
	}
	st, err := f.upgradeRuntimeFake.InspectByName(ctx, name)
	if st != nil {
		st.Image = "mysql:" + f.st.db.Version
	}
	return st, err
}

func (f *mysqlRuntimeFake) Exec(ctx context.Context, id string, cmd []string) (io.ReadCloser, error) {
	joined, out := strings.Join(cmd, " "), ""
	switch {
	case strings.Contains(joined, "SELECT CONCAT('database '"):
		out = f.extraLogin
	case strings.Contains(joined, "views,routines"):
		out = "t=3"
		if strings.Contains(id, "-upgrade-dst-") {
			out = f.targetRows
		}
	default:
		return f.upgradeRuntimeFake.Exec(ctx, id, cmd)
	}
	if rc, err := f.upgradeRuntimeFake.Exec(ctx, id, cmd); err != nil {
		return rc, err
	}
	return io.NopCloser(strings.NewReader(out)), nil
}

func (f *mysqlRuntimeFake) ExecWithInput(_ context.Context, id string, _ []string, in io.Reader) (io.ReadCloser, error) {
	b, _ := io.ReadAll(in)
	out := ""
	if f.deniedLogin && strings.Contains(id, "-upgrade-src-") {
		return nil, errors.New("ERROR 1045 (28000): Access denied for user 'root'")
	}
	if id == "db-main" && f.st.db.Version == "8.4" && f.badVersions > 0 {
		f.badVersions--
		return nil, errors.New("connection refused")
	}
	switch sql := string(b); {
	case strings.Contains(sql, "VERSION()"):
		out = "8.0.43"
		if id == "db-main" {
			out = "8.0.43-log"
		}
		if strings.Contains(id, "-upgrade-dst-") || (id == "db-main" && f.st.db.Version == "8.4") {
			out = "8.4.6"
		}
	case strings.Contains(sql, "SELECT default_character_set_name"):
		out = "latin1\tlatin1_swedish_ci"
	}
	return io.NopCloser(strings.NewReader(out)), nil
}

const goodMySQLDump = "CREATE TABLE t (i int);\n-- Dump completed on 2026-10-05  0:00:00\n"

func newMySQLUpgrade(t *testing.T, version, dump string, rs Restorer) (*MajorUpgradeRunner, *upgradeStoreFake, *mysqlRuntimeFake) {
	t.Helper()
	st := newUpgradeStoreFake(version)
	st.db.Engine = store.EngineMySQL
	rt := &mysqlRuntimeFake{upgradeRuntimeFake: &upgradeRuntimeFake{}, targetRows: "t=3"}
	r := newUpgradeRunner(t, st, rt.upgradeRuntimeFake, upgradeDumper{dump}, rs)
	r.Runtime, r.Secrets = rt, fixedPassword{}
	return r, st, rt
}

func TestMySQLMajorUpgrade_VerifiesBeforeTheDatabaseComesBack(t *testing.T) {
	rs := &upgradeRestorer{}
	r, st, rt := newMySQLUpgrade(t, "8.0", goodMySQLDump, rs)
	if err := r.RunMajorUpgrade(context.Background(), "mu_m1", "main", "8.4"); err != nil {
		t.Fatal(err)
	}
	if st.db.Version != "8.4" || st.suspended || st.upgrades["mu_m1"].Status != store.BackupStatusSucceeded || st.upgrades["mu_m1"].SnapshotVolume == "" {
		t.Errorf("version %q suspended %v upgrade %+v", st.db.Version, st.suspended, st.upgrades["mu_m1"])
	}
	if !strings.HasPrefix(rs.got, "ALTER DATABASE CHARACTER SET latin1 COLLATE latin1_swedish_ci;\n") {
		t.Errorf("the schema default must be restored first, got %q", rs.got)
	}
	ops := rt.opsJoined()
	if !strings.Contains(ops, "create db-main-upgrade-dst-mum1 mysql:8.4") || strings.Index(ops, "cp -a /src/. /dst/") > strings.Index(ops, "rm -rf --") {
		t.Errorf("want a snapshot, then a wipe, then a private target:\n%s", ops)
	}
}

func TestMySQLMajorUpgrade_RefusalsNeverTouchTheData(t *testing.T) {
	tests := []struct {
		name, from, to, dump, login, want string
	}{
		{"another login", "8.0", "8.4", goodMySQLDump, "user reporting@%", "user reporting@%"},
		{"floating tag hides a downgrade", "8", "8.0", goodMySQLDump, "", "unchanged"},
		{"skipped series", "8", "9.1", goodMySQLDump, "", "8.4 first"},
		{"marker only inside a row", "8.0", "8.4", "INSERT INTO t VALUES ('\n-- Dump completed on x\n')", "", "truncated"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rs := &upgradeRestorer{}
			r, st, rt := newMySQLUpgrade(t, tt.from, tt.dump, rs)
			rt.extraLogin = tt.login
			err := r.RunMajorUpgrade(context.Background(), "mu_m2", "main", tt.to)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want %q", err, tt.want)
			}
			if strings.Contains(rt.opsJoined(), "rm -rf --") || rs.calls != 0 || st.db.Version != tt.from || st.suspended {
				t.Errorf("data touched: version %q suspended %v ops:\n%s", st.db.Version, st.suspended, rt.opsJoined())
			}
		})
	}
}

func TestMySQLMajorUpgrade_FailureAfterWipeRollsBack(t *testing.T) {
	for name, tt := range map[string]struct {
		rows string
		err  error
	}{"rows lost": {"t=2", nil}, "restore fails": {"t=3", errors.New("ERROR 1064")}} {
		t.Run(name, func(t *testing.T) {
			r, st, rt := newMySQLUpgrade(t, "8.0", goodMySQLDump, &upgradeRestorer{err: tt.err})
			rt.targetRows = tt.rows
			err := r.RunMajorUpgrade(context.Background(), "mu_m3", "main", "8.4")
			if err == nil || !strings.Contains(err.Error(), "rolled back to version 8.0") {
				t.Fatalf("error = %v", err)
			}
			if st.db.Version != "8.0" || st.suspended || len(rt.removedVols) != 0 {
				t.Errorf("version %q suspended %v removed %v", st.db.Version, st.suspended, rt.removedVols)
			}
		})
	}
}

// A target server still running after a restart must be gone before its volume is rewritten, and
// a vanished snapshot must never replace live data.
func TestMySQLMajorUpgrade_RecoveryGuardsTheVolume(t *testing.T) {
	r, st, rt := newMySQLUpgrade(t, "8.0", goodMySQLDump, &upgradeRestorer{})
	st.upgrades["mu_m4"] = &store.MajorUpgrade{ID: "mu_m4", DatabaseName: "main", FromVersion: "8.0", ToVersion: "8.4", Status: store.BackupStatusRunning, Phase: phaseRestore, SnapshotVolume: "snap"}
	rt.leftover = "db-main-upgrade-dst-mum4"
	r.RecoverInterrupted(context.Background())
	ops := rt.opsJoined()
	removed := strings.Index(ops, "remove "+rt.leftover)
	if removed < 0 || removed > strings.Index(ops, "rm -rf --") || st.upgrades["mu_m4"].Status != store.MajorUpgradeStatusRolledBack {
		t.Errorf("status %q ops:\n%s", st.upgrades["mu_m4"].Status, ops)
	}

	r, st, rt = newMySQLUpgrade(t, "8.4", goodMySQLDump, &upgradeRestorer{})
	st.upgrades["mu_m5"] = &store.MajorUpgrade{ID: "mu_m5", DatabaseName: "main", FromVersion: "8.0", ToVersion: "8.4", Status: store.BackupStatusSucceeded, SnapshotVolume: "snap"}
	rt.emptySnapshot = true
	if err := r.Rollback(context.Background(), "mu_m5"); err == nil || strings.Contains(rt.opsJoined(), "rm -rf --") || st.db.Version != "8.4" {
		t.Errorf("rollback to an empty snapshot: error %v, version %q", err, st.db.Version)
	}
}

func TestMySQLMajorUpgrade_NeverWipesADatabaseStartedMeanwhile(t *testing.T) {
	r, st, rt := newMySQLUpgrade(t, "8.0", goodMySQLDump, &upgradeRestorer{})
	r.Dumper = startingDumper{upgradeDumper{goodMySQLDump}, st}
	err := r.RunMajorUpgrade(context.Background(), "mu_s2", "main", "8.4")
	if err == nil || !strings.Contains(err.Error(), "was started while") {
		t.Fatalf("error = %v", err)
	}
	if strings.Contains(rt.opsJoined(), "rm -rf --") || st.db.Version != "8.0" || st.suspended {
		t.Errorf("version %q suspended %v ops:\n%s", st.db.Version, st.suspended, rt.opsJoined())
	}
}

// flakyFinishStore fails the first finish writes, as a locked store would.
type flakyFinishStore struct {
	*upgradeStoreFake
	failures int
}

func (s *flakyFinishStore) FinishMajorUpgrade(ctx context.Context, id, status, msg, at string) error {
	if s.failures > 0 {
		s.failures--
		return errors.New("database is locked")
	}
	return s.upgradeStoreFake.FinishMajorUpgrade(ctx, id, status, msg, at)
}

func TestMySQLMajorUpgrade_HandoverRetriesInsteadOfRollingBack(t *testing.T) {
	r, st, rt := newMySQLUpgrade(t, "8.0", goodMySQLDump, &upgradeRestorer{})
	r.Store = &flakyFinishStore{upgradeStoreFake: st, failures: 3}
	rt.badVersions = 3
	if err := r.RunMajorUpgrade(context.Background(), "mu_h1", "main", "8.4"); err != nil {
		t.Fatal(err)
	}
	if u := st.upgrades["mu_h1"]; u.Status != store.BackupStatusSucceeded || u.Phase != phaseHandover || st.db.Version != "8.4" {
		t.Errorf("upgrade %+v version %q", u, st.db.Version)
	}

	// A server that never answers fails the attempt but keeps the new data and what apps wrote to it.
	r, st, rt = newMySQLUpgrade(t, "8.0", goodMySQLDump, &upgradeRestorer{})
	r.Wait = 50 * time.Millisecond
	rt.badVersions = 1 << 30
	err := r.RunMajorUpgrade(context.Background(), "mu_h2", "main", "8.4")
	if err == nil || !strings.Contains(err.Error(), "nothing was rolled back") {
		t.Fatalf("error = %v", err)
	}
	if n := strings.Count(rt.opsJoined(), "rm -rf --"); n != 1 || st.db.Version != "8.4" || st.upgrades["mu_h2"].Status != store.BackupStatusFailed {
		t.Errorf("wipes %d version %q upgrade %+v", n, st.db.Version, st.upgrades["mu_h2"])
	}
}

func TestMajorUpgrade_RecoveryAfterHandoverNeverWipes(t *testing.T) {
	tests := []struct {
		name, phase, savedVersion, wantVersion, wantStatus string
	}{
		{"version not saved yet", phaseHandover, "8.0", "8.4", store.BackupStatusSucceeded},
		{"already running", phaseHandover, "8.4", "8.4", store.BackupStatusSucceeded},
		{"rollback", phaseRollbackHandover, "8.4", "8.0", store.MajorUpgradeStatusRolledBack},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, st, rt := newMySQLUpgrade(t, tt.savedVersion, goodMySQLDump, &upgradeRestorer{})
			st.suspended = true
			st.upgrades["mu_h3"] = &store.MajorUpgrade{ID: "mu_h3", DatabaseName: "main", FromVersion: "8.0", ToVersion: "8.4", Status: store.BackupStatusRunning, Phase: tt.phase, SnapshotVolume: "snap"}
			r.RecoverInterrupted(context.Background())
			if strings.Contains(rt.opsJoined(), "rm -rf --") || len(rt.removedVols) != 0 {
				t.Errorf("recovery touched a volume:\n%s", rt.opsJoined())
			}
			if st.db.Version != tt.wantVersion || st.suspended || st.upgrades["mu_h3"].Status != tt.wantStatus {
				t.Errorf("version %q suspended %v status %q", st.db.Version, st.suspended, st.upgrades["mu_h3"].Status)
			}
		})
	}
}

func TestMySQLRollbackRefusalIsRecorded(t *testing.T) {
	r, st, rt := newMySQLUpgrade(t, "8.4", goodMySQLDump, &upgradeRestorer{})
	st.upgrades["mu_r9"] = &store.MajorUpgrade{ID: "mu_r9", DatabaseName: "main", FromVersion: "8.0", ToVersion: "8.4", Status: store.BackupStatusSucceeded, SnapshotVolume: "snap"}
	rt.deniedLogin = true
	if err := r.Rollback(context.Background(), "mu_r9"); err == nil {
		t.Fatal("rollback to a snapshot with another password must be refused")
	}
	u := st.upgrades["mu_r9"]
	if u.Status != store.BackupStatusSucceeded || !strings.Contains(u.Error, "rollback refused") || !strings.Contains(u.Error, "password") {
		t.Errorf("upgrade = %+v, want the reason in its error", u)
	}
	if strings.Contains(rt.opsJoined(), "rm -rf --") || st.suspended {
		t.Error("a refused rollback touched the database")
	}
}

func TestNormalizeSchemaPrint(t *testing.T) {
	old := normalizeSchemaPrint("column t 1 id int(11) unsigned - -\ncolumn t 2 n varchar(20) utf8 utf8_bin \n")
	same := normalizeSchemaPrint("column t 2 n varchar(20) utf8mb3 utf8mb3_bin \ncolumn t 1 id int unsigned - -\n")
	if d := firstDifference(old, same); d != "" {
		t.Errorf("spelling differences reported: %s", d)
	}
	if d := firstDifference(old, strings.Replace(same, "varchar(20)", "varchar(10)", 1)); d == "" {
		t.Error("a narrowed column was not reported")
	}
}

// staleListStore lists an upgrade as running that has finished by the time it is claimed.
type staleListStore struct{ *upgradeStoreFake }

func (s staleListStore) ListRunningMajorUpgrades(context.Context) ([]store.MajorUpgrade, error) {
	return []store.MajorUpgrade{{ID: "mu_z1", DatabaseName: "main", FromVersion: "8.0", ToVersion: "8.4", Status: store.BackupStatusRunning, Phase: phaseRestore, SnapshotVolume: "snap"}}, nil
}

func TestMajorUpgrade_RecoverySkipsAnAttemptThatFinished(t *testing.T) {
	r, st, rt := newMySQLUpgrade(t, "8.4", goodMySQLDump, &upgradeRestorer{})
	st.upgrades["mu_z1"] = &store.MajorUpgrade{ID: "mu_z1", DatabaseName: "main", FromVersion: "8.0", ToVersion: "8.4", Status: store.BackupStatusSucceeded, Phase: phaseHandover, SnapshotVolume: "snap"}
	r.Store = staleListStore{st}
	r.RecoverInterrupted(context.Background())
	if rt.opsJoined() != "" || st.db.Version != "8.4" || st.upgrades["mu_z1"].Status != store.BackupStatusSucceeded {
		t.Errorf("version %q status %q ops:\n%s", st.db.Version, st.upgrades["mu_z1"].Status, rt.opsJoined())
	}
}

type deletedDatabaseStore struct{ *upgradeStoreFake }

func (deletedDatabaseStore) GetDesiredDatabase(context.Context, string) (*store.DesiredDatabase, error) {
	return nil, store.ErrDatabaseNotFound
}

func (deletedDatabaseStore) UpdateDatabaseSuspended(context.Context, string, bool) error {
	return store.ErrDatabaseNotFound
}

func TestMajorUpgrade_RecoveryClosesTheAttemptOfADeletedDatabase(t *testing.T) {
	for _, phase := range []string{phaseHandover, phaseRollbackHandover, phaseRestore} {
		r, st, rt := newMySQLUpgrade(t, "8.0", goodMySQLDump, &upgradeRestorer{})
		st.upgrades["mu_d1"] = &store.MajorUpgrade{ID: "mu_d1", DatabaseName: "main", FromVersion: "8.0", ToVersion: "8.4", Status: store.BackupStatusRunning, Phase: phase, SnapshotVolume: "snap"}
		r.Store = deletedDatabaseStore{st}
		r.RecoverInterrupted(context.Background())
		if u := st.upgrades["mu_d1"]; u.Status != store.BackupStatusFailed || strings.Contains(rt.opsJoined(), "rm -rf --") {
			t.Errorf("%s: upgrade %+v ops:\n%s", phase, u, rt.opsJoined())
		}
	}
}
