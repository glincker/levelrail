package imagelife

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/policy"
)

func gateBlocks(t *testing.T, mode policy.Mode, v policy.SignatureVerdict, image string) []policy.Violation {
	t.Helper()
	set := policy.Set{policy.RuleRequireSignature: {Mode: mode}}
	return policy.Blocking(policy.Evaluate(set, policy.Subject{Image: image, Signature: &v}))
}

func TestRequireSignedGate(t *testing.T) {
	priv, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	signedHost := signedRegistry(t, priv, false)
	bare := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(bare.Close)
	unsignedHost := strings.TrimPrefix(bare.URL, "http://")
	tv := &TrustVerifier{Keys: newLocalVerifier()}
	signers := []policy.Signer{keySigner(t, &priv.PublicKey)}
	ctx := context.Background()

	unsigned := unsignedHost + "/app@" + trustDigest
	v := tv.Verify(ctx, unsigned, signers, Credentials{})
	got := gateBlocks(t, policy.ModeEnforce, v, unsigned)
	if len(got) != 1 || got[0].Code != policy.CodeSignatureRequired || !strings.Contains(got[0].Message, policy.ReasonNoSignature) {
		t.Fatalf("unsigned digest with the flag on: %+v (verdict %+v)", got, v)
	}

	signed := signedHost + "/app@" + trustDigest
	v = tv.Verify(ctx, signed, signers, Credentials{})
	if v.Status != policy.SigVerified || v.Signer == "" {
		t.Fatalf("signed verdict = %+v", v)
	}
	if got := gateBlocks(t, policy.ModeEnforce, v, signed); len(got) != 0 {
		t.Fatalf("valid signature blocked: %+v", got)
	}

	// An unreachable registry fails closed.
	dead := httptest.NewServer(http.NotFoundHandler())
	deadHost := strings.TrimPrefix(dead.URL, "http://")
	dead.Close()
	v = tv.Verify(ctx, deadHost+"/app@"+trustDigest, signers, Credentials{})
	if got := gateBlocks(t, policy.ModeEnforce, v, deadHost+"/app@"+trustDigest); len(got) != 1 {
		t.Fatalf("unreachable registry did not block: %+v (verdict %+v)", got, v)
	}

	// Flag off passes the unsigned image.
	v = tv.Verify(ctx, unsigned, signers, Credentials{})
	if got := gateBlocks(t, policy.ModeOff, v, unsigned); len(got) != 0 {
		t.Fatalf("flag off blocked: %+v", got)
	}
}
