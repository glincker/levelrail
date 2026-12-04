package dbsleep

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/secretprovider"
	"github.com/glincker/levelrail/internal/store"
)

type failingStore struct {
	*store.DB
	failSuspend bool
}

func (f *failingStore) SleepDatabase(ctx context.Context, name string, auto bool, since time.Time) (bool, error) {
	if f.failSuspend {
		return false, errors.New("disk full")
	}
	return f.DB.SleepDatabase(ctx, name, auto, since)
}

func (f *failingStore) WakeDatabase(ctx context.Context, name string) (bool, error) {
	if f.failSuspend {
		return false, errors.New("disk full")
	}
	return f.DB.WakeDatabase(ctx, name)
}

func testRuntime() Runtime {
	return Runtime{
		Hosts: func(name string) []string {
			return []string{database.ContainerName(name), database.PoolerContainerName(name)}
		},
		TryHold: func(name string) (func(), bool) { return backup.TryMarkImport(backup.DatabaseBusyKey(name)) },
		Held:    func(name string) bool { return backup.CheckNoImport(backup.DatabaseBusyKey(name)) != nil },
		ProviderRef: func(value string) bool {
			_, isRef, _ := secretprovider.ParseRef(value)
			return isRef
		},
	}
}

func newService(t *testing.T) (*Service, *failingStore) {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "shop", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	fs := &failingStore{DB: db}
	return &Service{Store: fs, Runtime: testRuntime()}, fs
}

func TestSleepWake(t *testing.T) {
	ctx := context.Background()
	s, fs := newService(t)
	req := Request{Name: "shop", Reason: store.SleepReasonManual, Actor: "tester"}

	fs.failSuspend = true
	if _, err := s.Sleep(ctx, req); err == nil {
		t.Fatal("sleep with a failing stop must error")
	}
	if m, _ := fs.GetDatabaseSleep(ctx, "shop"); m.Sleeping {
		t.Fatal("failed stop must leave no mark")
	}
	fs.failSuspend = false

	if slept, err := s.Sleep(ctx, req); err != nil || !slept {
		t.Fatalf("sleep = %v, %v", slept, err)
	}
	st, err := s.Status(ctx, "shop")
	if err != nil || !st.Sleeping || st.Stopped {
		t.Fatalf("status = %+v, %v", st, err)
	}

	fs.failSuspend = true
	if _, err := s.Wake(ctx, req); err == nil {
		t.Fatal("wake with a failing start must error")
	}
	if m, _ := fs.GetDatabaseSleep(ctx, "shop"); !m.Sleeping {
		t.Fatal("failed start must keep the mark")
	}
	fs.failSuspend = false

	done := backup.MarkImport(backup.DatabaseBusyKey("shop"))
	if _, err := s.Wake(ctx, req); !errors.Is(err, ErrBusy) {
		t.Fatalf("wake during import = %v", err)
	}
	done()

	if woke, err := s.Wake(ctx, req); err != nil || !woke {
		t.Fatalf("wake = %v, %v", woke, err)
	}
	d, _ := fs.GetDesiredDatabase(ctx, "shop")
	m, _ := fs.GetDatabaseSleep(ctx, "shop")
	if d.Suspended || m.Sleeping || m.LastWakeReason != store.SleepReasonManual {
		t.Fatalf("after wake: suspended=%v mark=%+v", d.Suspended, m)
	}
	events, err := fs.ListDatabaseSleepEvents(ctx, "shop", time.Time{}, 10)
	if err != nil || len(events) != 3 {
		t.Fatalf("events = %+v, %v", events, err)
	}

	if err := fs.UpdateDatabaseSuspended(ctx, "shop", true); err != nil {
		t.Fatal(err)
	}
	if woke, err := s.Wake(ctx, req); err != nil || woke {
		t.Fatalf("a stopped database must stay stopped: %v, %v", woke, err)
	}
	var blocked *BlockedError
	if _, err := s.Sleep(ctx, req); !errors.As(err, &blocked) || blocked.Blockers[0].Code != CodeStopped {
		t.Fatalf("sleep of stopped database = %v", err)
	}
}

func TestSleepBlockedByRunningWork(t *testing.T) {
	ctx := context.Background()
	s, fs := newService(t)
	started := time.Now().UTC().Format(time.RFC3339)
	if err := fs.SaveBackupTarget(ctx, store.BackupTarget{ID: "t1", Name: "t", Provider: "aws", Bucket: "b", CreatedAt: started}); err != nil {
		t.Fatal(err)
	}
	if err := fs.StartBackupHistory(ctx, store.BackupHistory{ID: "b1", DatabaseName: "shop", TargetID: "t1", ObjectKey: "k", StartedAt: started}); err != nil {
		t.Fatal(err)
	}
	blockedBy := func(code string) {
		t.Helper()
		var blocked *BlockedError
		_, err := s.Sleep(ctx, Request{Name: "shop"})
		if !errors.As(err, &blocked) || len(blocked.Blockers) != 1 || blocked.Blockers[0].Code != code {
			t.Fatalf("sleep = %v, want blocker %s", err, code)
		}
	}
	blockedBy(CodeBackupRunning)
	if err := fs.FinishBackupHistory(ctx, "b1", store.BackupStatusSucceeded, 1, "", "", started); err != nil {
		t.Fatal(err)
	}
	if err := fs.StartRestoreHistory(ctx, store.RestoreHistory{ID: "r1", DatabaseName: "shop", BackupHistoryID: "b1", StartedAt: started}); err != nil {
		t.Fatal(err)
	}
	blockedBy(CodeRestoreRunning)
}

type fakeSecrets struct {
	values map[string]string
	fail   bool
}

func (f fakeSecrets) Exists(_ context.Context, ns, key string) (bool, error) {
	_, ok := f.values[ns+"/"+key]
	return ok, nil
}

func (f fakeSecrets) Resolve(_ context.Context, ns, key string) (string, error) {
	if f.fail {
		return "", errors.New("cannot decrypt")
	}
	return f.values[ns+"/"+key], nil
}

func TestRunningLinks(t *testing.T) {
	s, _ := newService(t)
	secret := func(name string) store.DesiredService {
		return store.DesiredService{Name: name, SecretEnv: []store.SecretEnvRef{{Name: "URL"}}}
	}
	s.MeshZone = "mesh.test"
	s.Secrets = fakeSecrets{values: map[string]string{
		"hidden/URL": "postgres://u@db-shop:5432/x",
		"clean/URL":  "postgres://u@elsewhere:5432/x",
		"remote/URL": "doppler://main/DATABASE_URL",
	}}
	svcs := []store.DesiredService{
		{Name: "attached", DatabaseAttachment: &store.DatabaseAttachment{DatabaseName: "shop"}},
		{Name: "url", Env: map[string]string{"URL": "postgres://u@db-shop:5432/x"}},
		{Name: "pooled", Env: map[string]string{"URL": "postgres://u@db-shop-pooler:6432/x"}},
		{Name: "meshed", Env: map[string]string{"HOST": "Shop.mesh.test"}},
		{Name: "other", Env: map[string]string{"URL": "postgres://u@db-shop2:5432/x"}},
		{Name: "asleep", Suspended: true, DatabaseAttachment: &store.DatabaseAttachment{DatabaseName: "shop"}},
		secret("hidden"), secret("clean"), secret("remote"), secret("unset"),
		{Name: "vaulted", VaultEnv: map[string]store.VaultEnvRef{"URL": {Path: "a", Key: "b"}}},
	}
	links, unknown, err := s.runningLinks(context.Background(), "shop", svcs)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(links, ","); got != "attached,hidden,meshed,pooled,url" {
		t.Fatalf("linked = %s", got)
	}
	if got := strings.Join(unknown, ","); got != "remote,vaulted" {
		t.Fatalf("unverified = %s", got)
	}

	for _, reader := range []SecretReader{nil, fakeSecrets{values: map[string]string{"clean/URL": "x"}, fail: true}} {
		s.Secrets = reader
		if _, unknown, err = s.runningLinks(context.Background(), "shop", []store.DesiredService{secret("clean")}); err != nil || len(unknown) != 1 {
			t.Fatalf("unreadable secret must block: %v, %v", unknown, err)
		}
	}
}

func TestSleepBlockedByPoolerSharedEnvAndBranch(t *testing.T) {
	ctx := context.Background()
	s, fs := newService(t)
	if err := fs.SetDatabasePooler(ctx, "shop", true); err != nil {
		t.Fatal(err)
	}
	if err := fs.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "nginx"}); err != nil {
		t.Fatal(err)
	}
	if err := fs.SetServiceEnvironment(ctx, "web", "env_dev"); err != nil {
		t.Fatal(err)
	}
	if err := fs.SetEnvironmentEnvVars(ctx, "env_dev", map[string]string{"DATABASE_URL": "postgres://db-shop/x"}); err != nil {
		t.Fatal(err)
	}
	st, err := s.Status(ctx, "shop")
	if err != nil {
		t.Fatal(err)
	}
	codes := []string{}
	for _, b := range st.Blockers {
		codes = append(codes, b.Code)
	}
	if got := strings.Join(codes, ","); got != CodeLinkedApps+","+CodePoolerEnabled {
		t.Fatalf("blockers = %s", got)
	}
	if got := Evaluate(Facts{DependentsBusy: 1}); len(got) != 1 || got[0].Code != CodeDependentBusy {
		t.Fatalf("dependents = %+v", got)
	}
}

// A restore that begins after the checks must find the database held.
type busyProbe struct {
	*store.DB
	held bool
}

func (p *busyProbe) SleepDatabase(ctx context.Context, name string, auto bool, since time.Time) (bool, error) {
	release, free := backup.TryMarkImport(backup.DatabaseBusyKey(name))
	if free {
		release()
	}
	p.held = !free
	return p.DB.SleepDatabase(ctx, name, auto, since)
}

func TestSleepHoldsBusyKey(t *testing.T) {
	ctx := context.Background()
	s, fs := newService(t)
	probe := &busyProbe{DB: fs.DB}
	s.Store = probe
	key := backup.DatabaseBusyKey("shop")

	done := backup.MarkImport(key)
	var blocked *BlockedError
	if _, err := s.Sleep(ctx, Request{Name: "shop"}); !errors.As(err, &blocked) || blocked.Blockers[0].Code != CodeImportRunning {
		t.Fatalf("sleep during import = %v", err)
	}
	done()

	if slept, err := s.Sleep(ctx, Request{Name: "shop"}); err != nil || !slept || !probe.held {
		t.Fatalf("sleep = %v, %v, held = %v", slept, err, probe.held)
	}
	if err := backup.CheckNoImport(key); err != nil {
		t.Fatalf("sleep left the database held: %v", err)
	}
}

func TestBlockersCountHiddenApps(t *testing.T) {
	got := Evaluate(Facts{HiddenLinked: 2, UnverifiedApps: []string{"web"}, HiddenUnverified: 1})
	if len(got) != 2 || got[0].Code != CodeLinkedApps || !strings.Contains(got[0].Detail, ": 2 you cannot view.") ||
		!strings.Contains(got[1].Detail, "web and 1 you cannot view") {
		t.Fatalf("blockers = %+v", got)
	}
}
