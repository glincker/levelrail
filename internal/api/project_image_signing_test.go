package api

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

	"github.com/glincker/levelrail/internal/imagesig"
	"github.com/glincker/levelrail/internal/store"
)

type fakeImageSigningStore struct{ p store.ProjectImageSigning }

func (f *fakeImageSigningStore) GetProjectImageSigning(_ context.Context, id string) (store.ProjectImageSigning, bool, error) {
	return f.p, f.p.ProjectID == id, nil
}

func (f *fakeImageSigningStore) SetProjectImageSigning(_ context.Context, p store.ProjectImageSigning) error {
	f.p = p
	return nil
}

func TestImageSigningModeValidation(t *testing.T) {
	fs := &fakeImageSigningStore{}
	rt := &Router{imageSigning: fs}
	view, err := rt.imageSigningView(context.Background(), "p1")
	if err != nil || view.EffectiveMode != "off" || len(view.Keys) != 0 {
		t.Fatalf("default view = %+v, %v", view, err)
	}
	_ = fs.SetProjectImageSigning(context.Background(), store.ProjectImageSigning{ProjectID: "p1", Mode: "warn"})
	view, _ = rt.imageSigningView(context.Background(), "p1")
	if view.Mode != "warn" || view.EffectiveMode != "warn" || view.Warning != "" {
		t.Fatalf("view = %+v", view)
	}
	// An instance enforce with no key is a floor and says only Levelrail builds pass.
	rt.imageVerifyRequested = ImageVerifyEnforce
	view, _ = rt.imageSigningView(context.Background(), "p1")
	if view.EffectiveMode != "enforce" || view.Warning != imageSigningWarnNoKeys {
		t.Fatalf("floor view = %+v", view)
	}
}

func sigTestKey(t *testing.T) (*ecdsa.PrivateKey, string) {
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

// sigTestRegistry serves one cosign signature manifest for digest, signed by signer.
func sigTestRegistry(t *testing.T, signer *ecdsa.PrivateKey, digest string) imagesig.Registry {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"critical": map[string]any{"image": map[string]string{"docker-manifest-digest": digest}}})
	h := sha256.Sum256(body)
	sig, err := ecdsa.SignASN1(rand.Reader, signer, h[:])
	if err != nil {
		t.Fatal(err)
	}
	layer := "sha256:" + hex.EncodeToString(h[:])
	manifest, _ := json.Marshal(map[string]any{"layers": []map[string]any{{
		"mediaType":   "application/vnd.dev.cosign.simplesigning.v1+json",
		"digest":      layer,
		"annotations": map[string]string{"dev.cosignproject.cosign/signature": base64.StdEncoding.EncodeToString(sig)},
	}}})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/manifests/"+imagesig.SignatureTag(digest)):
			_, _ = w.Write(manifest)
		case strings.HasSuffix(r.URL.Path, "/blobs/"+layer):
			_, _ = w.Write(body)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return &imagesig.HTTPRegistry{BaseURL: srv.URL, Client: srv.Client()}
}

func TestImageSigningPolicyAndVerifyEndToEnd(t *testing.T) {
	f := newTeamFixture(t)
	f.rt.SetImageSigning(f.db)
	owner := f.cookies[store.TeamRoleOwner]
	good, goodPEM := sigTestKey(t)
	other, _ := sigTestKey(t)
	digest := "sha256:" + strings.Repeat("ab", 32)
	image := "registry.test/app@" + digest
	base := "/api/v1/projects/" + projA + "/image-signing"
	do := func(c *http.Cookie, method, target, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		f.rt.Handler().ServeHTTP(rec, authedRequest(t, c, method, target, body))
		return rec
	}

	putBody, _ := json.Marshal(setImageSigningRequest{Mode: "enforce", Keys: []string{goodPEM}})
	if rec := do(f.cookies[store.TeamRoleDeveloper], http.MethodPut, base, string(putBody)); rec.Code != http.StatusForbidden {
		t.Fatalf("developer PUT = %d, want 403; %s", rec.Code, rec.Body.String())
	}
	if rec := do(owner, http.MethodPut, base, string(putBody)); rec.Code != http.StatusOK {
		t.Fatalf("owner PUT = %d; %s", rec.Code, rec.Body.String())
	}
	rec := do(owner, http.MethodGet, base, "")
	var view imageSigningResource
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("GET = %d, %v", rec.Code, err)
	}
	if view.Mode != "enforce" || len(view.Keys) != 1 || view.Keys[0].Fingerprint == "" {
		t.Fatalf("view = %+v", view)
	}

	verify := func(signer *ecdsa.PrivateKey) verifyImageSigningResponse {
		f.rt.imageSigRegistry = func(string) (imagesig.Registry, error) { return sigTestRegistry(t, signer, digest), nil }
		rec := do(owner, http.MethodPost, base+"/verify", `{"image":"`+image+`"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("verify = %d; %s", rec.Code, rec.Body.String())
		}
		var out verifyImageSigningResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if out := verify(good); !out.Verified || out.KeyFingerprint != view.Keys[0].Fingerprint {
		t.Fatalf("matching key verify = %+v, want verified with fingerprint %s", out, view.Keys[0].Fingerprint)
	}
	if out := verify(other); out.Verified || out.Reason != imagesig.ReasonBadSignature {
		t.Fatalf("other key verify = %+v, want bad_signature", out)
	}
}
