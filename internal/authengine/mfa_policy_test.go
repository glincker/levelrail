package authengine

import (
	"context"
	"testing"
	"time"

	theauth "github.com/glincker/theauth-go/v2"
)

func TestMFAPolicyDecidesLockout(t *testing.T) {
	budget := 3
	s := mfaPolicyStore{policy: func(context.Context) (int, time.Duration) { return budget, time.Minute }, resetAfter: time.Hour}
	now := time.Now()
	at := func(key string, failures int) theauth.LoginThrottleEntry {
		return s.apply(context.Background(), key, theauth.LoginThrottleEntry{Failures: failures, LastFailure: now, BlockedUntil: now.Add(9 * time.Hour)})
	}
	if !at("mfa:u", 2).BlockedUntil.IsZero() {
		t.Fatal("blocked under budget")
	}
	if got := at("mfa:u", 3).BlockedUntil; !got.Equal(now.Add(time.Minute)) {
		t.Fatalf("blocked until %v", got)
	}
	if got := at("user:u", 1).BlockedUntil; !got.Equal(now.Add(9 * time.Hour)) {
		t.Fatal("password throttle must be untouched")
	}
	budget = 0
	if at("mfa:u", defaultMFAMaxFailures).BlockedUntil.IsZero() {
		t.Fatal("unusable policy must fail closed")
	}
}
