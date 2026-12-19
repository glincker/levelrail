package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

func TestCanaryGatesFollowProtectionAndFreezes(t *testing.T) {
	rt, db, _ := newSafetyRouter(t, stubResolver{digest: newDigest})
	ctx := context.Background()
	if rec := canaryCall(t, rt.handleStartCanary, http.MethodPost, `{"image":"nginx:2","weight":10}`); rec.Code != http.StatusCreated {
		t.Fatalf("start = %d %s", rec.Code, rec.Body)
	}
	if err := db.SetAppProtection(ctx, "web", "frozen by owner", "u1"); err != nil {
		t.Fatal(err)
	}
	if rec := canaryCall(t, rt.handleSetCanaryWeight, http.MethodPut, `{"weight":50}`); rec.Code != http.StatusLocked {
		t.Fatalf("increase on protected app = %d, want 423", rec.Code)
	}
	if rec := canaryCall(t, rt.handlePromoteCanary, http.MethodPost, ``); rec.Code != http.StatusLocked {
		t.Fatalf("promote on protected app = %d, want 423", rec.Code)
	}
	if rec := canaryCall(t, rt.handleSetCanaryWeight, http.MethodPut, `{"weight":5}`); rec.Code != http.StatusOK {
		t.Fatalf("decrease on protected app = %d, want 200", rec.Code)
	}
	if rec := canaryCall(t, rt.handleAbortCanary, http.MethodDelete, ``); rec.Code != http.StatusOK {
		t.Fatalf("abort on protected app = %d, want 200", rec.Code)
	}
	if rec := canaryCall(t, rt.handleStartCanary, http.MethodPost, `{"image":"nginx:3"}`); rec.Code != http.StatusLocked {
		t.Fatalf("start on protected app = %d, want 423", rec.Code)
	}
}

func TestCanaryStartRefusesUnreadableFreeze(t *testing.T) {
	rt, db, _ := newSafetyRouter(t, stubResolver{digest: newDigest})
	rt.deploySafety = brokenFreezeStore{db}
	if rec := canaryCall(t, rt.handleStartCanary, http.MethodPost, `{"image":"nginx:2"}`); rec.Code != http.StatusConflict {
		t.Fatalf("start with unreadable freeze = %d, want 409", rec.Code)
	}
	if _, err := db.GetDesiredService(context.Background(), "web--canary"); err == nil {
		t.Fatal("no clone may exist after a refused start")
	}
}

func TestCanaryStartClearsLeftoverSecrets(t *testing.T) {
	rt, db, _ := newSafetyRouter(t, stubResolver{digest: newDigest})
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	m := secrets.NewManager(db, mk)
	rt.secrets = m
	ctx := context.Background()
	if err := m.SetValue(ctx, "web--canary", "LEFTOVER", "old"); err != nil {
		t.Fatal(err)
	}
	if rec := canaryCall(t, rt.handleStartCanary, http.MethodPost, `{"image":"nginx:2"}`); rec.Code != http.StatusCreated {
		t.Fatalf("start = %d %s", rec.Code, rec.Body)
	}
	keys, err := db.ListSecretKeys(ctx, "web--canary")
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range keys {
		if k.Key == "LEFTOVER" {
			t.Fatal("leftover secret survived into the canary")
		}
	}
}

func TestCanaryStartNeverWipesADatabaseNamedLikeTheClone(t *testing.T) {
	rt, db, _ := newSafetyRouter(t, stubResolver{digest: newDigest})
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	m := secrets.NewManager(db, mk)
	rt.secrets = m
	rt.databases = db
	ctx := context.Background()
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "web--canary", Engine: "redis", Version: "7"}); err != nil {
		t.Fatal(err)
	}
	if err := m.SetValue(ctx, "web--canary", "DB_PASSWORD", "keep"); err != nil {
		t.Fatal(err)
	}
	if rec := canaryCall(t, rt.handleStartCanary, http.MethodPost, `{"image":"nginx:2"}`); rec.Code != http.StatusConflict {
		t.Fatalf("start = %d, want 409", rec.Code)
	}
	if keys, _ := db.ListSecretKeys(ctx, "web--canary"); len(keys) != 1 {
		t.Fatalf("database secrets = %d keys, want 1", len(keys))
	}
	if validDatabaseName("web--canary") {
		t.Fatal("database names ending in the canary suffix must be refused")
	}
}
