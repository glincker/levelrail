package main

import (
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestAppBucketAsleepIsNotDeploying(t *testing.T) {
	if got := appBucket(&apiclient.AppStatusSummary{Label: "Asleep", Variant: "muted"}); got != "asleep" {
		t.Errorf("appBucket(Asleep) = %q, want asleep", got)
	}
}
