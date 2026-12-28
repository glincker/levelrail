package apiclient

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/glincker/levelrail/internal/tlspin"
)

func TestTLSFingerprintPin(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()
	sum := sha256.Sum256(srv.Certificate().Raw)
	good := hex.EncodeToString(sum[:])

	t.Setenv(EnvTLSFingerprint, good)
	if _, err := NewClient(srv.URL, "tok").ListApps(context.Background()); err != nil {
		t.Fatalf("pinned certificate refused: %v", err)
	}
	t.Setenv(EnvTLSFingerprint, strings.Repeat("0", 64))
	_, err := NewClient(srv.URL, "tok").ListApps(context.Background())
	var untrusted *tlspin.UntrustedError
	if !errors.As(err, &untrusted) {
		t.Fatalf("wrong fingerprint: err = %v, want UntrustedError", err)
	}
}

func TestFetchInstanceInfoHonorsEnvPin(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	t.Setenv(EnvTLSFingerprint, strings.Repeat("0", 64))
	_, err := FetchInstanceInfo(context.Background(), nil, srv.URL)
	var untrusted *tlspin.UntrustedError
	if !errors.As(err, &untrusted) || hits.Load() != 0 {
		t.Fatalf("err = %v, hits = %d, want UntrustedError and no request", err, hits.Load())
	}
}
