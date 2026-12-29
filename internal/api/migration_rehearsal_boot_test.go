package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/diskguard"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// bootRestorer stands in for the restore by starting the copy on the network it is given.
type bootRestorer struct {
	*fakeBackupProtection
	runtime *rehearsalRuntime
	copies  []backup.RehearsalCopy
	err     error
	// during runs while the restore is in progress, and block holds it until the run is stopped.
	during func()
	block  bool
}

func (b *bootRestorer) ReserveRehearsal(string) (func(), error) { return func() {}, nil }

func (b *bootRestorer) RestoreRehearsalCopy(ctx context.Context, _ string, c backup.RehearsalCopy) error {
	b.copies = append(b.copies, c)
	if b.during != nil {
		b.during()
	}
	if b.block {
		<-ctx.Done()
		return ctx.Err()
	}
	if b.err != nil {
		return b.err
	}
	id, err := b.runtime.Create(ctx, docker.ContainerSpec{Name: c.Name, NetworkMode: c.Network, Labels: c.Labels})
	if err != nil {
		return err
	}
	return b.runtime.Start(ctx, id)
}

func bootRehearsalRun(t *testing.T, restoreErr error, output string) (migrationRehearsalResource, *rehearsalRuntime, *bootRestorer) {
	t.Helper()
	t.Setenv(envRehearsalHealthSeconds, "1")
	rt, db, fake, drills, cookie := newBackupRehearsalRouter(t)
	restorer := &bootRestorer{fakeBackupProtection: drills, runtime: fake, err: restoreErr}
	rt.backupProtection = restorer
	fake.output = output
	// Without an HTTP check only the port is tried, so the answer would not count.
	svc, err := db.GetDesiredService(context.Background(), rehearsalApp(t))
	if err != nil {
		t.Fatal(err)
	}
	svc.Health = &store.ServiceHealth{Readiness: &store.ServiceProbe{Path: "/"}}
	if err := db.SaveDesiredService(context.Background(), *svc); err != nil {
		t.Fatal(err)
	}
	seedRehearsalBackup(t, db, "b1", store.BackupStatusSucceeded, time.Now().Add(time.Minute))
	got := runRehearsal(t, rt, cookie, `{"source":"backup","boot":true}`)
	if len(fake.live) != 0 || len(fake.internal) != 0 {
		t.Errorf("left behind: containers %v, networks %v", fake.live, fake.internal)
	}
	return got, fake, restorer
}

func TestMigrationRehearsalBootFromBackup(t *testing.T) {
	got, fake, restorer := bootRehearsalRun(t, nil, "HTTP/1.1 200 OK\n")
	if got.Status != store.MigrationRehearsalPassed || got.BackupID != "b1" || got.CopyMode != copyModeBackup || got.Health == "" {
		t.Fatalf("result = %+v", got)
	}
	if len(restorer.copies) != 1 {
		t.Fatalf("copies = %v", restorer.copies)
	}
	copyName := restorer.copies[0].Name
	for name, s := range fake.specs {
		if s.NetworkMode != restorer.copies[0].Network || len(s.Ports) != 0 || len(s.Volumes) != 0 {
			t.Errorf("container %s is not isolated: %+v", name, s)
		}
		if name != copyName && !strings.Contains(s.Env["DATABASE_URL"], copyName) {
			t.Errorf("container %s does not point at the copy: %q", name, s.Env["DATABASE_URL"])
		}
	}
}

func TestMigrationRehearsalBootFailures(t *testing.T) {
	for _, tc := range []struct {
		name, output, status string
		restoreErr           error
	}{
		{name: "restore fails", status: store.MigrationRehearsalError, restoreErr: context.Canceled},
		{name: "unhealthy", output: "HTTP/1.1 500 Internal Server Error\n", status: store.MigrationRehearsalFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, _, _ := bootRehearsalRun(t, tc.restoreErr, tc.output)
			if got.Status != tc.status {
				t.Fatalf("result = %+v", got)
			}
		})
	}
}

func TestMigrationRehearsalBootNeedsBackupSource(t *testing.T) {
	rt, _, _, _, cookie := newBackupRehearsalRouter(t)
	rec := branchDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/"+rehearsalApp(t)+"/migration-rehearsals", `{"boot":true}`)
	var body map[string]any
	if rec.Code != http.StatusBadRequest || json.Unmarshal(rec.Body.Bytes(), &body) != nil {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
}

const bootBody = `{"source":"backup","boot":true}`

func newBootRouter(t *testing.T) (*Router, *store.DB, *rehearsalRuntime, *bootRestorer, *http.Cookie) {
	t.Helper()
	rt, db, fake, drills, cookie := newBackupRehearsalRouter(t)
	restorer := &bootRestorer{fakeBackupProtection: drills, runtime: fake}
	rt.backupProtection = restorer
	fake.output = "HTTP/1.1 500 Internal Server Error\n"
	seedRehearsalBackup(t, db, "b1", store.BackupStatusSucceeded, time.Now().Add(time.Minute))
	return rt, db, fake, restorer, cookie
}

// diskGuardWith reads the free bytes of a 100 GiB disk from free.
func diskGuardWith(free *atomic.Int64) *diskguard.Guard {
	stat := func(string) (int64, int64, error) { return free.Load(), 100 << 30, nil }
	return diskguard.New("", "/docker", diskguard.Thresholds{LowFree: 1 << 30, CriticalFree: 512 << 20, Reserve: 16 << 20}, stat, nil)
}

func TestMigrationRehearsalBootRefusesWithoutDiskSpace(t *testing.T) {
	rt, _, _, restorer, cookie := newBootRouter(t)
	t.Setenv(envRehearsalSizeFactor, "1e15")
	free := &atomic.Int64{}
	free.Store(50 << 30)
	rt.SetDiskGuard(diskGuardWith(free))
	rec := branchDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/"+rehearsalApp(t)+"/migration-rehearsals", bootBody)
	if rec.Code != http.StatusInsufficientStorage || len(restorer.copies) != 0 {
		t.Fatalf("got %d %s, copies = %v", rec.Code, rec.Body, restorer.copies)
	}
}

func TestMigrationRehearsalBootStopsOnLowDisk(t *testing.T) {
	rt, _, fake, restorer, cookie := newBootRouter(t)
	free := &atomic.Int64{}
	free.Store(50 << 30)
	rt.SetDiskGuard(diskGuardWith(free))
	restorer.block, restorer.during = true, func() { free.Store(1 << 20) }
	got := runRehearsal(t, rt, cookie, bootBody)
	if got.Status != store.MigrationRehearsalError || !strings.Contains(got.Reason, "disk space") || len(fake.live) != 0 {
		t.Fatalf("result = %+v, containers = %v", got, fake.live)
	}
}

func TestMigrationRehearsalBootRefusesChangedMaskingRules(t *testing.T) {
	rt, db, fake, restorer, cookie := newBootRouter(t)
	restorer.during = func() {
		rule := store.MaskingRule{ID: "r1", Target: "public.users.email", Kind: "null"}
		if _, err := db.SaveMaskingRuleset(context.Background(), store.MaskingRuleset{ID: "rs1", DatabaseName: "main", CreatedAt: "t"}, []store.MaskingRule{rule}); err != nil {
			t.Error(err)
		}
	}
	got := runRehearsal(t, rt, cookie, bootBody)
	if got.Status != store.MigrationRehearsalError || !strings.Contains(got.Reason, "changed") || len(fake.ran) != 0 {
		t.Fatalf("result = %+v, ran = %v", got, fake.ran)
	}
}

func TestMigrationRehearsalBootCapsReadyTimeout(t *testing.T) {
	rt, db, _, _, cookie := newBootRouter(t)
	t.Setenv(envRehearsalHealthSeconds, "1")
	t.Setenv(envRehearsalHealthMaxSeconds, "1")
	svc, err := db.GetDesiredService(context.Background(), rehearsalApp(t))
	if err != nil {
		t.Fatal(err)
	}
	svc.Health = &store.ServiceHealth{Readiness: &store.ServiceProbe{Path: "/"}, ReadyTimeout: time.Hour}
	if err := db.SaveDesiredService(context.Background(), *svc); err != nil {
		t.Fatal(err)
	}
	got := runRehearsal(t, rt, cookie, bootBody)
	if got.Status != store.MigrationRehearsalFailed || !strings.Contains(got.Reason, "within 1s") {
		t.Fatalf("result = %+v", got)
	}
}

// leakOnProbe joins a second network once the health check starts.
type leakOnProbe struct {
	*rehearsalRuntime
	leak atomic.Bool
}

func (l *leakOnProbe) Exec(ctx context.Context, id string, cmd []string) (io.ReadCloser, error) {
	if cmd[0] == "timeout" {
		l.leak.Store(true)
	}
	return l.rehearsalRuntime.Exec(ctx, id, cmd)
}

func (l *leakOnProbe) InspectByName(ctx context.Context, name string) (*docker.ContainerState, error) {
	s, err := l.rehearsalRuntime.InspectByName(ctx, name)
	if s != nil && l.leak.Load() {
		c := *s
		c.Networks = append(slices.Clone(c.Networks), docker.ContainerNetwork{Name: "bridge"})
		s = &c
	}
	return s, err
}

func TestMigrationRehearsalBootWatchesIsolationDuringHealthWait(t *testing.T) {
	rt, _, fake, _, cookie := newBootRouter(t)
	t.Setenv(envRehearsalHealthSeconds, "15")
	leaky := &leakOnProbe{rehearsalRuntime: fake}
	rt.execRuntime = func(string) (docker.Runtime, error) { return leaky, nil }
	got := runRehearsal(t, rt, cookie, bootBody)
	if got.Status != store.MigrationRehearsalError || !strings.Contains(got.Reason, "not isolated") {
		t.Fatalf("result = %+v", got)
	}
}
