package api

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

type fakeImageSigningStore struct{ p store.ProjectImageSigning }

func (f *fakeImageSigningStore) GetProjectImageSigning(_ context.Context, id string) (store.ProjectImageSigning, bool, error) {
	return f.p, f.p.ProjectID == id, nil
}

func (f *fakeImageSigningStore) SetProjectImageSigning(_ context.Context, p store.ProjectImageSigning) error {
	f.p = p
	return nil
}

func TestImageSigningModeValidation(t *testing.T) {
	fs := &fakeImageSigningStore{}
	rt := &Router{imageSigning: fs}
	view, err := rt.imageSigningView(context.Background(), "p1")
	if err != nil || view.EffectiveMode != "off" || len(view.Keys) != 0 {
		t.Fatalf("default view = %+v, %v", view, err)
	}
	_ = fs.SetProjectImageSigning(context.Background(), store.ProjectImageSigning{ProjectID: "p1", Mode: "warn"})
	view, _ = rt.imageSigningView(context.Background(), "p1")
	if view.Mode != "warn" || view.EffectiveMode != "warn" {
		t.Fatalf("view = %+v", view)
	}
}
