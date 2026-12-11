package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestVolumeProtector(t *testing.T) {
	db, p, on := protectFixture(t)
	ctx := context.Background()
	svc := store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Volumes: []store.ServiceVolume{{Name: "app-web-data", ContainerPath: "/d"}}}
	save := func() {
		t.Helper()
		if err := db.SaveDesiredService(ctx, svc); err != nil {
			t.Fatal(err)
		}
		if err := p.Run(ctx); err != nil {
			t.Fatal(err)
		}
	}
	schedule := func(name string) (store.ServiceVolumeBackupConfig, error) {
		return db.GetServiceVolumeBackupSchedule(ctx, "web", name)
	}

	save()
	if _, err := schedule("data"); !errors.Is(err, store.ErrServiceVolumeBackupNotFound) {
		t.Fatalf("scheduled without a target: %v", err)
	}
	for _, tgt := range []store.BackupTarget{
		{ID: "disk", Name: "disk", Provider: store.BackupProviderCustom, Endpoint: store.LocalEndpointScheme, Bucket: "b"},
		{ID: "s3", Name: "s3", Provider: store.BackupProviderCustom, Endpoint: "https://s3.example.com", Bucket: "b"},
	} {
		if err := db.SaveBackupTarget(ctx, tgt); err != nil {
			t.Fatal(err)
		}
	}
	if err := p.Run(ctx); err != nil {
		t.Fatal(err)
	}
	cfg, err := schedule("data")
	if err != nil || cfg.BackupTargetID != "s3" || cfg.BackupSchedule != "0 3 * * *" {
		t.Fatalf("schedule = %+v, %v", cfg, err)
	}
	if pol, err := db.GetVolumeBackupPolicy(ctx, "web", "data"); err != nil || pol.RetainMonthly != 6 {
		t.Fatalf("policy = %+v, %v", pol, err)
	}

	// Cleared by the user: attaching again must not bring it back.
	if err := db.SetServiceVolumeBackupSchedule(ctx, "web", "data", "", "", 0, 0, ""); err != nil {
		t.Fatal(err)
	}
	vols := svc.Volumes
	svc.Volumes = nil
	save()
	svc.Volumes = vols
	save()
	if cfg, _ := schedule("data"); cfg.BackupSchedule != "" {
		t.Fatalf("opted out volume rescheduled: %+v", cfg)
	}

	*on = false
	svc.Volumes = append(svc.Volumes, store.ServiceVolume{Name: "app-web-off", ContainerPath: "/o"})
	save()
	*on = true
	if err := p.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := schedule("off"); !errors.Is(err, store.ErrServiceVolumeBackupNotFound) {
		t.Fatalf("volume attached while off was scheduled: %v", err)
	}
}

func TestRepositoryMaintenanceRotatesAndRepeatsAFailedSlice(t *testing.T) {
	repo, checks := &fakeRepo{}, &fakeChecks{}
	m := &RepositoryMaintenance{
		Store: checks, Repo: repo,
		Resolve:  func(context.Context, string) (Destination, error) { return Destination{}, nil },
		Interval: func(context.Context) time.Duration { return time.Hour },
		Subsets:  func(context.Context) int { return 2 },
	}
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i, fail := range []bool{false, true, false, false} {
		repo.err = nil
		if fail {
			repo.err = errors.New("damaged")
		}
		for range 2 { // the second call is not due
			if err := m.Run(context.Background(), at.Add(time.Duration(i)*time.Hour)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if got, want := repo.subsets, []int{1, 2, 2, 1}; len(got) != 4 || got[1] != want[1] || got[2] != want[2] || got[3] != want[3] {
		t.Fatalf("subsets = %v, want %v", got, want)
	}
}

func TestCheckSQLiteFileRejectsADamagedSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.db")
	if err := os.WriteFile(path, []byte(testSQLiteDB), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := checkSQLiteFile(context.Background(), path); err == nil {
		t.Fatal("a file with only the header passed")
	}
}
