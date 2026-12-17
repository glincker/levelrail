package api

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func TestMintHostLoginLinkRecordsHostAsMinter(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.CreateUser(ctx, store.User{ID: "u1", Email: "admin@example.test", Abilities: []string{AbilityRoot}, IsFirstUser: true, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	minted, err := MintHostLoginLinkAs(ctx, db, nil, runtimesettings.New(db, nil), "", "alice\n", 0, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	link, err := db.LoginLinkByID(ctx, minted.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !link.MintedOnHost || link.HostOSUser != "alice" || link.MintedBy != "u1" {
		t.Fatalf("link = %+v", link)
	}
	entries, err := db.ListAuditEntries(ctx, 10, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].ActorName != "host (alice)" || entries[0].ActorID != HostLoginLinkActor {
		t.Fatalf("audit = %+v", entries)
	}
	if detail := loginLinkHostDetail(link); !strings.Contains(detail, "host (alice)") {
		t.Fatalf("use detail = %q", detail)
	}
}
