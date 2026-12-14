package imagesig

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const testDigest = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func newKey(t *testing.T) (*ecdsa.PrivateKey, string) {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&k.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	return k, string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
}

func signedRegistry(t *testing.T, signer *ecdsa.PrivateKey, signedDigest string) *HTTPRegistry {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"critical": map[string]any{"image": map[string]string{"docker-manifest-digest": signedDigest}}})
	h := sha256.Sum256(body)
	sig, err := ecdsa.SignASN1(rand.Reader, signer, h[:])
	if err != nil {
		t.Fatal(err)
	}
	layer := "sha256:" + hex.EncodeToString(h[:])
	manifest, _ := json.Marshal(map[string]any{"layers": []map[string]any{{
		"mediaType": payloadMediaType, "digest": layer,
		"annotations": map[string]string{signatureNote: base64.StdEncoding.EncodeToString(sig)},
	}}})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/manifests/"+SignatureTag(testDigest)):
			_, _ = w.Write(manifest)
		case strings.HasSuffix(r.URL.Path, "/blobs/"+layer):
			_, _ = w.Write(body)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return &HTTPRegistry{BaseURL: srv.URL, Client: srv.Client()}
}

func TestVerifyOutcomes(t *testing.T) {
	signer, pub := newKey(t)
	_, otherPub := newKey(t)
	img := "example.com/team/app@" + testDigest
	cases := []struct {
		name   string
		reg    *HTTPRegistry
		keys   []string
		reason string
	}{
		{"valid", signedRegistry(t, signer, testDigest), []string{pub}, ""},
		{"wrong key", signedRegistry(t, signer, testDigest), []string{otherPub}, ReasonBadSignature},
		{"digest mismatch", signedRegistry(t, signer, "sha256:"+strings.Repeat("a", 64)), []string{pub}, ReasonDigestMismatch},
		{"no signature", &HTTPRegistry{BaseURL: httptest.NewServer(http.NotFoundHandler()).URL, Client: http.DefaultClient}, []string{pub}, ReasonNoSignature},
	}
	for _, c := range cases {
		res, err := Verify(context.Background(), img, testDigest, c.keys, c.reg)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if res.Reason != c.reason || res.Verified != (c.reason == "") {
			t.Fatalf("%s: got %+v want reason %q", c.name, res, c.reason)
		}
		if c.reason == "" && res.KeyFingerprint == "" {
			t.Fatalf("%s: missing fingerprint", c.name)
		}
	}
}
