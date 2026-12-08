package api

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/policy"
)

func TestTrustedSignersAddRemoveAndTest(t *testing.T) {
	rt, _, cookie := newSafetyRouter(t, stubResolver{})
	do := func(method, path, body string) (int, string) {
		res := serve(rt, authedRequest(t, cookie, method, path, body))
		return res.Code, res.Body.String()
	}
	const base = "/api/v1/deploy-policies/signers"

	if code, _ := do(http.MethodPost, base, `{"public_key_pem":"not a key"}`); code != http.StatusBadRequest {
		t.Fatalf("bad PEM = %d, want 400", code)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)
	pemKey := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
	pemBody, _ := json.Marshal(map[string]string{"public_key_pem": pemKey})
	code, out := do(http.MethodPost, base, string(pemBody))
	if code != http.StatusOK || !strings.Contains(out, `"kind":"key"`) || !strings.Contains(out, `"fingerprint"`) {
		t.Fatalf("add key = %d %s", code, out)
	}

	code, out = do(http.MethodPost, base, `{"issuer":"https://token.example.test","subject":".*"}`)
	if code != http.StatusBadRequest || !strings.Contains(out, signerTooBroadCode) {
		t.Fatalf("add .* = %d %s", code, out)
	}
	code, out = do(http.MethodPost, base, `{"issuer":"https://token.example.test","subject":"https://ci.example.test/build@refs/heads/main"}`)
	if code != http.StatusOK || !strings.Contains(out, `"kind":"keyless"`) {
		t.Fatalf("add keyless = %d %s", code, out)
	}

	rt.imageTrust.verifyFn = func(_ context.Context, _ string, signers []policy.Signer) policy.SignatureVerdict {
		return policy.SignatureVerdict{Status: policy.SigVerified, Signer: signers[0].Label()}
	}
	code, out = do(http.MethodPost, base+"/test", `{"image":"ghcr.io/x/y@sha256:abc"}`)
	if code != http.StatusOK || !strings.Contains(out, `"verdict":"verified"`) || !strings.Contains(out, `"signer":"key:`) {
		t.Fatalf("test = %d %s", code, out)
	}

	label := "keyless:https://token.example.test|https://ci.example.test/build@refs/heads/main"
	if code, _ = do(http.MethodDelete, base+"?label="+url.QueryEscape(label), ""); code != http.StatusOK {
		t.Fatalf("remove = %d", code)
	}
	if code, _ = do(http.MethodDelete, base+"?label="+url.QueryEscape(label), ""); code != http.StatusNotFound {
		t.Fatalf("remove again = %d, want 404", code)
	}
	if _, out = do(http.MethodGet, base, ""); strings.Contains(out, "keyless") {
		t.Fatalf("list after remove = %s", out)
	}
}
