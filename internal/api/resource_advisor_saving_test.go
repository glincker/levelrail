package api

import (
	"testing"

	"github.com/glincker/levelrail/internal/costestimate"
	"github.com/glincker/levelrail/internal/resourceadvisor"
)

func TestIdleAppSaving(t *testing.T) {
	rates := costestimate.DefaultRateTable()
	idle := resourceadvisor.Finding{Kind: resourceadvisor.KindIdleApp}
	idle.Impact.SavingMemoryBytes = 2 << 30
	usd, provider := idleAppSaving(idle, rates)
	if usd <= 0 || provider == "" {
		t.Fatalf("idle app with 2 GiB: saving = %v, provider = %q", usd, provider)
	}
	db := idle
	db.Kind = resourceadvisor.KindIdleDatabase
	if usd, _ := idleAppSaving(db, rates); usd <= 0 {
		t.Fatalf("idle database not priced: %v", usd)
	}
	other := idle
	other.Kind = resourceadvisor.KindMemoryOverProvisioned
	if usd, _ := idleAppSaving(other, rates); usd != 0 {
		t.Fatalf("non-idle finding priced: %v", usd)
	}
}

func TestCanSleepFinding(t *testing.T) {
	holding := func(have string) advisorAccess {
		return advisorAccess{canWrite: func(_ resourceadvisor.Ref, need string) bool { return need == have }}
	}
	db := resourceadvisor.Finding{Kind: resourceadvisor.KindIdleDatabase, Resource: resourceadvisor.Ref{Kind: resourceadvisor.ResourceDatabase, Name: "pg"}}
	if !canSleepFinding(db, holding(AbilityWriteSensitive)) {
		t.Fatal("write:sensitive caller not offered sleep")
	}
	if canSleepFinding(db, holding(AbilityWrite)) {
		t.Fatal("caller without write:sensitive offered sleep")
	}
	other := db
	other.Kind = resourceadvisor.KindMemoryLimitMissing
	if canSleepFinding(other, holding(AbilityWriteSensitive)) {
		t.Fatal("sleep offered on a finding that is not an idle database")
	}
}
