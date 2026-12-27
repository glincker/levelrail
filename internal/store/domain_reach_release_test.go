package store

import (
	"context"
	"testing"
)

func TestDomainReachReleasedWithStandaloneDomain(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	const host, other = "gone.example.test", "kept.example.test"
	if err := db.CreateStandaloneDomain(ctx, StandaloneDomain{Domain: host, Target: "http://10.0.0.5:80", TargetKind: "url"}); err != nil {
		t.Fatal(err)
	}
	for _, h := range []string{host, other} {
		if err := db.SetDomainReachOverride(ctx, h, "tunnel"); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.DeleteStandaloneDomain(ctx, host); err != nil {
		t.Fatal(err)
	}
	got, err := db.ListDomainReach(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Domain != other {
		t.Fatalf("reach rows = %+v, want only %s", got, other)
	}
}
