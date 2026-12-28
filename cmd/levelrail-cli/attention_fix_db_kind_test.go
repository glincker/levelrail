package main

import (
	"testing"

	"github.com/glincker/levelrail/internal/dbupgrade"
)

func TestUpgradeKindMajorMatchesAdvisor(t *testing.T) {
	if upgradeKindMajor != dbupgrade.KindMajor {
		t.Fatalf("upgradeKindMajor = %q, want %q", upgradeKindMajor, dbupgrade.KindMajor)
	}
}
