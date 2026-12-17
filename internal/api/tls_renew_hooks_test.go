package api

import (
	"testing"
	"time"
)

func TestCertRenewedTestCooldownIsPerActor(t *testing.T) {
	c := &actorCooldown{last: map[string]time.Time{}}
	now := time.Now()
	if c.take("session:a", time.Minute, now) != 0 || c.take("session:a", time.Minute, now.Add(time.Second)) == 0 {
		t.Fatal("a second test within the window must wait")
	}
	if c.take("session:b", time.Minute, now) != 0 || c.take("session:a", time.Minute, now.Add(time.Minute)) != 0 {
		t.Fatal("another actor, or a later window, must pass")
	}
}
