package store

import (
	"context"
	"errors"
	"testing"
)

func TestEnvContractRoundTrip(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	rules := []EnvContractRule{
		{Key: "PORT", Required: true, Format: "port"},
		{Key: "DATABASE_URL", Required: true, Format: "url", Secret: true, Source: EnvContractSourceTemplate},
	}
	if err := db.ReplaceEnvContract(ctx, "web", rules); err != nil {
		t.Fatal(err)
	}
	got, err := db.ListEnvContract(ctx, "web")
	if err != nil || len(got) != 2 || got[0].Key != "DATABASE_URL" || got[1].Key != "PORT" || got[1].Source != EnvContractSourceManual {
		t.Fatalf("list = %+v err=%v", got, err)
	}
	if err := db.ReplaceEnvContract(ctx, "web", []EnvContractRule{{Key: "A=B"}}); !errors.Is(err, ErrEnvContractInvalid) {
		t.Fatalf("bad key err = %v", err)
	}
	if again, _ := db.ListEnvContract(ctx, "web"); len(again) != 2 {
		t.Fatalf("a refused replace must keep the old rules, got %d", len(again))
	}
	if err := db.DeleteAppEnvContract(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	if gone, _ := db.ListEnvContract(ctx, "web"); len(gone) != 0 {
		t.Fatalf("rules left after delete: %+v", gone)
	}
}

func TestEnvContractRecreatedAppStartsEmpty(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.ReplaceEnvContract(ctx, "web", []EnvContractRule{{Key: "PORT", Required: true}}); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteAppCacheEpoch(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.ListEnvContract(ctx, "web"); len(got) != 0 {
		t.Fatalf("a new instance inherited %+v", got)
	}
}
