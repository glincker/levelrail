package api

import (
	"context"
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestSaveNewOnlyNeverOverwrites(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := rt.saveNewOnly(ctx, store.DesiredService{Name: "web", Image: "first:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	if err := rt.saveNewOnly(ctx, store.DesiredService{Name: "web", Image: "second:1", Port: 80}); !errors.Is(err, store.ErrServiceExists) {
		t.Fatalf("second create = %v, want ErrServiceExists", err)
	}
	if svc, err := db.GetDesiredService(ctx, "web"); err != nil || svc.Image != "first:1" {
		t.Fatalf("app = %+v, %v; want the first one untouched", svc, err)
	}
}

func TestSaveCloneNeverOverwrites(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "first:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	clone := store.DesiredService{Name: "web", Image: "second:1", Port: 80}
	for label, data := range map[string]*cloneDataPlan{"plain": nil, "with data": {saver: db}} {
		if err := rt.saveClone(ctx, clone, data); !errors.Is(err, store.ErrServiceExists) {
			t.Fatalf("%s: clone over an app = %v, want ErrServiceExists", label, err)
		}
	}
	if svc, err := db.GetDesiredService(ctx, "web"); err != nil || svc.Image != "first:1" || svc.Suspended {
		t.Fatalf("app = %+v, %v; want the first one untouched", svc, err)
	}
}
