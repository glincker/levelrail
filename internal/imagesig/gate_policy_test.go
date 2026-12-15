package imagesig

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/buildrecord"
)

func TestEffectiveInstanceEnforceIsAFloor(t *testing.T) {
	cases := []struct{ global, project, want string }{
		{ModeEnforce, ModeOff, ModeEnforce},
		{ModeEnforce, ModeWarn, ModeEnforce},
		{ModeWarn, ModeOff, ModeOff},
		{ModeOff, ModeEnforce, ModeEnforce},
		{ModeWarn, "", ModeWarn},
	}
	for _, c := range cases {
		g := Gate{
			GlobalMode: func(context.Context) string { return c.global },
			Policy:     func(context.Context, string) (string, []string, error) { return c.project, nil, nil },
		}
		if got, _, _ := g.Effective(context.Background(), "web"); got != c.want {
			t.Errorf("global %s project %q: mode %s, want %s", c.global, c.project, got, c.want)
		}
	}
}

func TestRollbackWithUnreadablePolicy(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	id := "sha256:" + testDigest[7:]
	signed, err := buildrecord.NewSigner(priv).Sign(buildrecord.Claims{App: "web", Digest: id, BuilderTrust: buildrecord.TierServer})
	if err != nil {
		t.Fatal(err)
	}
	gate := func(withRecord bool, got *Event) Gate {
		return Gate{
			Policy: func(context.Context, string) (string, []string, error) { return "", nil, errors.New("db down") },
			BuildRecords: func(context.Context, string, string) (buildrecord.Signed, bool, error) {
				return signed, withRecord, nil
			},
			BuildKey: func() ed25519.PublicKey { return pub },
			Record:   func(_ context.Context, e Event) { *got = e },
		}
	}
	var ev Event
	if err := gate(true, &ev).CheckRollbackImage(context.Background(), "web", "att", "repo/web:abc", id, nil); err != nil || ev.Outcome != OutcomeVerified {
		t.Fatalf("signed rollback: err %v, outcome %s", err, ev.Outcome)
	}
	if err := gate(true, &ev).CheckImage(context.Background(), "web", "att", "repo/web:abc", id, nil); err == nil || ev.Reason != ReasonPolicyUnread {
		t.Fatalf("normal deploy must still refuse: err %v, reason %s", err, ev.Reason)
	}
	if err := gate(false, &ev).CheckRollbackImage(context.Background(), "web", "att", "repo/web:abc", id, nil); err == nil || ev.Reason != ReasonPolicyUnread {
		t.Fatalf("unproven rollback must refuse: err %v, reason %s", err, ev.Reason)
	}
}
