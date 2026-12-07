package api

import "testing"

func TestWithSleepStatusBucketsAsleepApart(t *testing.T) {
	stopped := appStatusSummary{Label: "Stopped", Variant: "muted"}
	failing := appStatusSummary{Label: "Attention needed", Variant: "destructive"}
	cases := []struct {
		name     string
		sum      appStatusSummary
		sleeping bool
		want     string
	}{
		{"asleep is not stopped", stopped, true, appBucketAsleep},
		{"stopped by hand stays stopped", stopped, false, appBucketStopped},
		{"a failure still wins", failing, true, appBucketFailing},
	}
	for _, c := range cases {
		if got := appStatusBucket(withSleepStatus(c.sum, c.sleeping)); got != c.want {
			t.Errorf("%s: bucket = %q, want %q", c.name, got, c.want)
		}
	}
}
