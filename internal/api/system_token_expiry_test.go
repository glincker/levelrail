package api

import (
	"testing"
	"time"
)

func TestExpiringCountSkipsPlatformTokens(t *testing.T) {
	now := time.Now()
	soon := now.Add(time.Hour)
	user := tokenResource{Name: "ci", Status: tokenStatusActive, ExpiresAt: &soon}
	system := tokenResource{Name: stackDriftTokenName, Status: tokenStatusActive, ExpiresAt: &soon,
		Scope: &tokenScopeResource{TeamID: systemTokenTeamID}}
	got := countTokenStatuses([]tokenResource{user, system}, now, 24*time.Hour)
	if got[tokenStatusExpiring] != 1 || got[tokenStatusActive] != 2 {
		t.Fatalf("counts = %v, want 1 expiring of 2 active", got)
	}
}
