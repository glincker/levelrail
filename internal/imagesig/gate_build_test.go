package imagesig

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/buildrecord"
	"github.com/glincker/levelrail/internal/docker"
)

func TestGateLevelrailBuild(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer := buildrecord.NewSigner(priv)
	id := "sha256:" + testDigest[7:]
	signAs := func(app, digest, tier, node string) buildrecord.Signed {
		s, err := signer.Sign(buildrecord.Claims{App: app, Digest: digest, BuilderTrust: tier, BuilderNodeID: node})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	sign := func(app, digest string) buildrecord.Signed {
		return signAs(app, digest, buildrecord.TierServer, "")
	}
	tampered := sign("web", id)
	tampered.Claims.Repo = "evil"
	cases := []struct {
		name, mode, outcome, reason string
		rec                         *buildrecord.Signed
		lookupErr                   error
	}{
		{"valid", ModeEnforce, OutcomeVerified, ReasonLevelrailBuild, ptr(sign("web", id)), nil},
		{"tampered enforce", ModeEnforce, OutcomeBlocked, ReasonBadSignature, &tampered, nil},
		{"tampered warn", ModeWarn, OutcomeWarned, ReasonBadSignature, &tampered, nil},
		{"other app", ModeEnforce, OutcomeBlocked, ReasonNoSignature, ptr(sign("api", id)), nil},
		{"personal builder", ModeEnforce, OutcomeBlocked, ReasonNoSignature, ptr(signAs("web", id, buildrecord.TierPersonal, "")), nil},
		{"remote builder node", ModeEnforce, OutcomeBlocked, ReasonNoSignature, ptr(signAs("web", id, buildrecord.TierServer, "node-1")), nil},
		{"digest mismatch", ModeEnforce, OutcomeBlocked, ReasonDigestMismatch, ptr(sign("web", "sha256:other")), nil},
		{"lookup error", ModeEnforce, OutcomeBlocked, ReasonBadSignature, nil, errors.New("db down")},
		{"no record falls back", ModeEnforce, OutcomeBlocked, ReasonNoSignature, nil, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var got Event
			g := Gate{
				Policy: func(context.Context, string) (string, []string, error) { return c.mode, nil, nil },
				BuildRecords: func(context.Context, string, string) (buildrecord.Signed, bool, error) {
					if c.rec == nil {
						return buildrecord.Signed{}, false, c.lookupErr
					}
					return *c.rec, true, nil
				},
				BuildKey: func() ed25519.PublicKey { return pub },
				Record:   func(_ context.Context, e Event) { got = e },
			}
			err := g.CheckImage(context.Background(), "web", "att", "repo/web:abc", id, (*docker.RegistryAuth)(nil))
			if got.Outcome != c.outcome || got.Reason != c.reason {
				t.Fatalf("got %s/%s, want %s/%s", got.Outcome, got.Reason, c.outcome, c.reason)
			}
			if (err != nil) != (c.outcome == OutcomeBlocked) {
				t.Fatalf("err = %v for outcome %s", err, c.outcome)
			}
			if c.outcome == OutcomeVerified && got.KeyFingerprint != c.rec.KeyID {
				t.Fatalf("fingerprint %q", got.KeyFingerprint)
			}
		})
	}
}

func ptr[T any](v T) *T { return &v }
