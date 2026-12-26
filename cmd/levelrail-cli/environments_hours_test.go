package main

import "testing"

func TestEnvHoursScheduleNameFitsTheAPILimit(t *testing.T) {
	if got := envHoursScheduleName("env_production"); got != "hours-env_production" || len(got) > 64 {
		t.Fatalf("name %q", got)
	}
}
