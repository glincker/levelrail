package selfupgrade

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFetchWalksOrderedMirrorsAndRefusesUnsigned(t *testing.T) {
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) }))
	t.Cleanup(down.Close)
	unsigned, signed := releaseServer(t, false), releaseServer(t, true)

	f := Fetcher{BaseURL: down.URL, AllowHTTP: true, FallbackURL: unsigned.URL, FallbackURLs: []string{signed.URL}}
	got, err := f.Fetch(t.Context(), "v1.0.0", "levelrail-linux-amd64", t.TempDir())
	if err != nil || got.BundlePath == "" {
		t.Fatalf("primary down, mirror 1 unsigned, mirror 2 signed: got %+v, err %v", got, err)
	}

	f = Fetcher{BaseURL: down.URL, AllowHTTP: true, FallbackURL: down.URL, FallbackURLs: []string{unsigned.URL}}
	if _, err := f.Fetch(t.Context(), "v1.0.0", "levelrail-linux-amd64", t.TempDir()); !errors.Is(err, ErrFallbackUnsigned) {
		t.Fatalf("err = %v, want ErrFallbackUnsigned", err)
	}
}
