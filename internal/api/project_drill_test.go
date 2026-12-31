package api

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestSummarizeDrill_CountsOnlyVisibleItems(t *testing.T) {
	t.Parallel()
	hiddenMS := int64(90_000)
	d := store.ProjectDrill{Items: []store.ProjectDrillItem{
		{Kind: drillKindApp, Name: "web", State: store.DrillItemProven, BackupAt: "2026-01-02T00:00:00Z"},
		{Kind: drillKindDatabase, Name: "secret", State: store.DrillItemProven, BackupAt: "2026-01-01T00:00:00Z", RestoreMS: &hiddenMS},
		{Kind: drillKindDatabase, Name: "secret-2", State: store.DrillItemFailed},
		{Kind: drillKindVolume, Name: "secret/data", State: store.DrillItemNotProven},
	}}
	got := summarizeDrill(d, func(_, name string) bool { return name == "web" }, time.Date(2026, 1, 2, 0, 1, 0, 0, time.UTC))
	if got.Proven != 1 || got.Failed != 0 || got.NotProven != 0 || got.MeasuredSeconds != nil {
		t.Errorf("summary counts hidden items: %+v", got)
	}
	if got.DataAgeSeconds == nil || *got.DataAgeSeconds != 60 {
		t.Errorf("data age = %v, want the visible backup's 60s", got.DataAgeSeconds)
	}
}

func TestRunDrillItem_AccessIsCheckedAgain(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, want string
		err        error
	}{
		{"revoked since the plan", drillNoAccess, nil},
		{"check failed", drillRunError, errors.New("store down")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rt, _ := newTestRouter(t)
			it := store.ProjectDrillItem{Kind: drillKindDatabase, Name: "pg"}
			// Reaching the backup drill would panic: this router has none.
			rt.runDrillItem(context.Background(), "user:1", plannedDrillItem{Kind: drillKindDatabase, Name: "pg", Database: "pg", Method: drillMethodBackup},
				func(context.Context, plannedDrillItem) (bool, error) { return false, tt.err }, &it, func() {})
			if it.State != store.DrillItemNotProven || it.ReasonCode != tt.want {
				t.Errorf("item = %+v, want not proven for %s", it, tt.want)
			}
		})
	}
}

// refusingDrillStore notes whether a cancel could reach the drill when its row is written.
type refusingDrillStore struct {
	projectDrillStore
	id         string
	registered bool
}

func (s *refusingDrillStore) CreateProjectDrill(_ context.Context, d store.ProjectDrill, _ int) error {
	s.id = d.ID
	_, s.registered = projectDrillCancels.Load(d.ID)
	return store.ErrProjectDrillRunning
}

func TestStartProjectDrill_CancelIsRegisteredBeforeTheRow(t *testing.T) {
	t.Parallel()
	rt, _ := newTestRouter(t)
	ds := &refusingDrillStore{}
	if _, err := rt.startProjectDrill(context.Background(), ds, "p1", drillTriggerManual, "user:1", nil, nil, nil); !errors.Is(err, store.ErrProjectDrillRunning) {
		t.Fatalf("err = %v", err)
	}
	if !ds.registered {
		t.Error("a cancel right after the row appears would find nothing to cancel")
	}
	if _, left := projectDrillCancels.Load(ds.id); left {
		t.Error("a refused drill left its cancel behind")
	}
}

// volumeDrillStore records which volume names the plan looks backups up by.
type volumeDrillStore struct {
	projectDrillStore
	asked []string
}

func (s *volumeDrillStore) ListSucceededVolumeBackups(_ context.Context, _, volume string) ([]store.BackupHistory, error) {
	s.asked = append(s.asked, volume)
	return nil, nil
}

func TestPlanProjectDrill_NamesVolumesAsTheTriggerCommandDoes(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "p1", Name: "p1"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{
		Name: "web", Image: "img:1", Port: 80,
		Volumes: []store.ServiceVolume{{Name: store.ServiceVolumeName("web", "data"), ContainerPath: "/data"}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceProject(ctx, "web", "p1"); err != nil {
		t.Fatal(err)
	}
	ds := &volumeDrillStore{}
	items, err := rt.planProjectDrill(ctx, ds, "p1")
	if err != nil {
		t.Fatal(err)
	}
	if len(ds.asked) != 1 || ds.asked[0] != "data" {
		t.Errorf("backups looked up for %v, want the logical name", ds.asked)
	}
	for _, it := range items {
		if it.Kind == drillKindVolume && it.Volume != "data" {
			t.Errorf("item = %+v, want volume data", it)
		}
	}
}
