package workloadid

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/oidc"
)

type memKeys map[string]string

func (m memKeys) k(s, e string) string { return s + "/" + e }
func (m memKeys) Exists(_ context.Context, s, e string) (bool, error) {
	_, ok := m[m.k(s, e)]
	return ok, nil
}
func (m memKeys) SetValue(_ context.Context, s, e, v string) error { m[m.k(s, e)] = v; return nil }
func (m memKeys) Resolve(_ context.Context, s, e string) (string, error) {
	return m[m.k(s, e)], nil
}

func TestAppTokenVerifiesAgainstJWKS(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	mgr, err := oidc.NewManager(oidc.Config{KeyStore: memKeys{}, IssuerURL: "https://lr.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	tok, err := mgr.IssueToken(ctx, oidc.TokenRequest{
		Audience: "sts.amazonaws.com", Subject: Subject("shop", "web"), App: "web", Project: "shop",
		Environment: "prod", TTL: 20 * time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		t.Fatalf("want 3 jwt parts, got %d", len(parts))
	}
	var hdr struct{ Kid string }
	var c struct {
		Sub, Aud, App string
		Exp, Iat      int64
	}
	decode := func(s string, v any) {
		b, err := base64.RawURLEncoding.DecodeString(s)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, v); err != nil {
			t.Fatal(err)
		}
	}
	decode(parts[0], &hdr)
	decode(parts[1], &c)
	if c.Sub != "app:shop/web" || c.Aud != "sts.amazonaws.com" || c.App != "web" {
		t.Fatalf("unexpected claims %+v", c)
	}
	if got := time.Duration(c.Exp-c.Iat) * time.Second; got != 20*time.Minute {
		t.Fatalf("ttl %v", got)
	}
	set, err := mgr.JWKS(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var pub *ecdsa.PublicKey
	for _, k := range set.Keys {
		if k.Kid == hdr.Kid {
			xb, _ := base64.RawURLEncoding.DecodeString(k.X)
			yb, _ := base64.RawURLEncoding.DecodeString(k.Y)
			raw := append([]byte{4}, append(xb, yb...)...)
			if pub, err = ecdsa.ParseUncompressedPublicKey(elliptic.P256(), raw); err != nil {
				t.Fatal(err)
			}
		}
	}
	if pub == nil {
		t.Fatal("signing key not in JWKS")
	}
	sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if !ecdsa.Verify(pub, digest[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Fatal("signature does not verify against the JWKS")
	}
}
