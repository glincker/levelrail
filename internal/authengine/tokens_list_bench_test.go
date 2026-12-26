package authengine_test

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/authengine"
	"github.com/glincker/levelrail/internal/store"
)

func newTokenListEngine(tb testing.TB, n int) (*authengine.Engine, []authengine.TokenRecord) {
	tb.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(tb.TempDir(), "levelrail.db"))
	if err != nil {
		tb.Fatalf("store.Open: %v", err)
	}
	tb.Cleanup(func() { _ = db.Close() })
	eng, err := authengine.New(db.DB, authengine.Config{BaseURL: "http://example.test", Directory: authengine.NewDirectory(db.DB)})
	if err != nil {
		tb.Fatalf("authengine.New: %v", err)
	}
	tb.Cleanup(eng.Close)
	now := time.Now().UTC()
	if err := db.CreateUser(ctx, store.User{ID: "usr_1", Email: "a@example.test", CreatedAt: now}); err != nil {
		tb.Fatalf("create user: %v", err)
	}
	minted := make([]authengine.TokenRecord, 0, n)
	for i := range n {
		_, rec, err := eng.MintToken(ctx, authengine.MintInput{OwnerLegacyID: "usr_1", Name: fmt.Sprintf("t%03d", i), Abilities: []string{"read"}})
		if err != nil {
			tb.Fatalf("mint: %v", err)
		}
		if i%2 == 0 {
			legacy := fmt.Sprintf("tok_%03d", i)
			if err := db.SaveAPIToken(ctx, store.APIToken{ID: legacy, Name: rec.Name, TokenHash: rec.HashHex, Abilities: []string{"read"}, CreatedAt: now}); err != nil {
				tb.Fatalf("save legacy token: %v", err)
			}
			if err := eng.LinkToken(ctx, legacy, rec.EngineID); err != nil {
				tb.Fatalf("link: %v", err)
			}
			rec.ID = legacy
		}
		minted = append(minted, rec)
	}
	return eng, minted
}

func TestListTokens_MapsLegacyIDs(t *testing.T) {
	eng, minted := newTokenListEngine(t, 6)
	want := map[string]authengine.TokenRecord{}
	for _, r := range minted {
		want[r.EngineID] = r
	}
	for _, owner := range []string{"", "usr_1"} {
		got, err := eng.ListTokens(context.Background(), owner)
		if err != nil {
			t.Fatalf("list %q: %v", owner, err)
		}
		if len(got) != len(minted) {
			t.Fatalf("list %q: %d records, want %d", owner, len(got), len(minted))
		}
		for _, g := range got {
			w := want[g.EngineID]
			if g.ID != w.ID || g.OwnerLegacyID != "usr_1" || g.OwnerLegacyID != w.OwnerLegacyID || g.Name != w.Name {
				t.Errorf("list %q: got id=%s owner=%s name=%s, want id=%s owner=%s name=%s", owner, g.ID, g.OwnerLegacyID, g.Name, w.ID, w.OwnerLegacyID, w.Name)
			}
		}
	}
}

func BenchmarkListTokens500(b *testing.B) {
	eng, _ := newTokenListEngine(b, 500)
	b.ReportAllocs()
	for b.Loop() {
		if got, err := eng.ListTokens(context.Background(), ""); err != nil || len(got) != 500 {
			b.Fatalf("list: %d records, err %v", len(got), err)
		}
	}
}
