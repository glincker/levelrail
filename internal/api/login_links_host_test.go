package api

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// lockDuringMint reports the instance unlocked until the link row is written.
type lockDuringMint struct {
	*store.DB
	created bool
}

func (l *lockDuringMint) CreateLoginLink(ctx context.Context, link store.LoginLink) error {
	l.created = true
	return l.DB.CreateLoginLink(ctx, link)
}

func (l *lockDuringMint) EmergencyLockState(context.Context) (store.EmergencyLock, error) {
	return store.EmergencyLock{Locked: l.created}, nil
}

func TestMintHostLoginLinkLockDuringMintRevokesLink(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "levelrail.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.CreateUser(ctx, store.User{ID: "usr_root", Email: "root@example.test", Abilities: []string{AbilityRoot}, IsFirstUser: true, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	wrapped := &lockDuringMint{DB: db}
	_, err = MintHostLoginLink(ctx, wrapped, nil, runtimesettings.New(db, nil), "", 0, time.Now())
	if !errors.Is(err, ErrHostLoginLinkLocked) {
		t.Fatalf("err = %v, want the lock refusal", err)
	}
	links, err := db.OutstandingLoginLinks(ctx, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(links) != 0 {
		t.Fatalf("a link written while the lock was taken must be revoked, %d outstanding", len(links))
	}
}
