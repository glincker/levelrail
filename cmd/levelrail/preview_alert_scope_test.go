package main

import (
	"context"
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

type fakePreviewScopeStore struct {
	appCreated string
	appErr     error
}

func (f fakePreviewScopeStore) ListPreviewEnvironments(context.Context) ([]store.PreviewEnvironment, error) {
	return []store.PreviewEnvironment{{ID: "prev_1", PreviewAppID: "web-pr-1", CreatedAt: "2026-01-02T00:00:00Z"}}, nil
}

func (f fakePreviewScopeStore) ListPreviewEphemeralDatabasesByPreview(context.Context, string) ([]store.PreviewEphemeralDatabase, error) {
	return []store.PreviewEphemeralDatabase{{DatabaseName: "web-pr-1-db"}}, nil
}

func (f fakePreviewScopeStore) GetAppByName(context.Context, string) (store.App, error) {
	return store.App{ID: "a1", CreatedAt: f.appCreated}, f.appErr
}

func (f fakePreviewScopeStore) ListServicesByApp(context.Context, string) ([]store.DesiredService, error) {
	return []store.DesiredService{{Name: "web-pr-1-api"}}, nil
}

func TestReadPreviewScope(t *testing.T) {
	got, err := readPreviewScope(context.Background(), fakePreviewScopeStore{appCreated: "2026-01-02T00:00:01Z"})
	if err != nil || !got.Services["web-pr-1"] || !got.Services["web-pr-1-api"] || !got.Databases["web-pr-1-db"] {
		t.Fatalf("scope = %+v, %v", got, err)
	}
	older, err := readPreviewScope(context.Background(), fakePreviewScopeStore{appCreated: "2025-01-01T00:00:00Z"})
	if err != nil || len(older.Services) != 0 {
		t.Fatalf("an app older than the preview stays alerted: %+v, %v", older, err)
	}
	if _, err := readPreviewScope(context.Background(), fakePreviewScopeStore{appErr: errors.New("boom")}); err == nil {
		t.Fatal("want the lookup error")
	}
}
