package store

import (
	"context"
	"testing"
	"time"
)

func TestWellKnownFiles_SetReplaceDelete(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	set := func(app, kind, content string) {
		t.Helper()
		if err := db.SetWellKnownFile(ctx, WellKnownFile{App: app, Domain: "a.example.com", Kind: kind, Content: content, UpdatedAt: at}); err != nil {
			t.Fatalf("SetWellKnownFile() error = %v", err)
		}
	}
	set("web", "security.txt", "one")
	set("web", "security.txt", "two")
	set("web", "assetlinks.json", "[]")
	set("other", "security.txt", "other")

	got, err := db.ListWellKnownFiles(ctx, "web", "a.example.com")
	if err != nil {
		t.Fatalf("ListWellKnownFiles() error = %v", err)
	}
	if len(got) != 2 || got[1].Content != "two" || !got[1].UpdatedAt.Equal(at) {
		t.Fatalf("ListWellKnownFiles() = %+v", got)
	}
	if err := db.DeleteWellKnownFile(ctx, "web", "a.example.com", "security.txt"); err != nil {
		t.Fatalf("DeleteWellKnownFile() error = %v", err)
	}
	all, err := db.ListAllWellKnownFiles(ctx)
	if err != nil {
		t.Fatalf("ListAllWellKnownFiles() error = %v", err)
	}
	if len(all) != 2 {
		t.Fatalf("ListAllWellKnownFiles() = %+v, want 2 rows", all)
	}
}

func TestWellKnownFiles_GoneWithTheApp(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"a.example.com"}}); err != nil {
		t.Fatalf("SaveDesiredService() error = %v", err)
	}
	if err := db.SetWellKnownFile(ctx, WellKnownFile{App: "web", Domain: "a.example.com", Kind: "security.txt", Content: "x", UpdatedAt: time.Now()}); err != nil {
		t.Fatalf("SetWellKnownFile() error = %v", err)
	}
	if err := db.DeleteDesiredService(ctx, "web"); err != nil {
		t.Fatalf("DeleteDesiredService() error = %v", err)
	}
	got, err := db.ListAllWellKnownFiles(ctx)
	if err != nil {
		t.Fatalf("ListAllWellKnownFiles() error = %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("ListAllWellKnownFiles() = %+v, want none after the app is deleted", got)
	}
}

func TestWellKnownFiles_GoneWhenTheDomainLeavesTheApp(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	svc := DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"a.example.com", "b.example.com"}}
	if err := db.SaveDesiredService(ctx, svc); err != nil {
		t.Fatalf("SaveDesiredService() error = %v", err)
	}
	for _, d := range svc.Domains {
		if err := db.SetWellKnownFile(ctx, WellKnownFile{App: "web", Domain: d, Kind: "security.txt", Content: "x", UpdatedAt: time.Now()}); err != nil {
			t.Fatalf("SetWellKnownFile() error = %v", err)
		}
	}
	svc.Domains = []string{"b.example.com"}
	if err := db.SaveDesiredService(ctx, svc); err != nil {
		t.Fatalf("SaveDesiredService() error = %v", err)
	}
	got, err := db.ListAllWellKnownFiles(ctx)
	if err != nil {
		t.Fatalf("ListAllWellKnownFiles() error = %v", err)
	}
	if len(got) != 1 || got[0].Domain != "b.example.com" {
		t.Fatalf("ListAllWellKnownFiles() = %+v, want only the kept domain's file", got)
	}
}
