package bundle

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/selfupgrade"
)

// The verifier needs the release tag: only releases from before signing may lack a signature.
func TestCreateToleratesMissingSignatureOnlyBeforeSigning(t *testing.T) {
	files := map[string]string{BinaryAsset("amd64"): "binary", InstallName: "#!/bin/sh\n"}
	var sums strings.Builder
	for name, body := range files {
		sums.WriteString(sum([]byte(body)) + "  " + name + "\n")
	}
	files[ChecksumsName] = sums.String()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := files[path.Base(r.URL.Path)]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	errPull := errors.New("reached the image pull")
	for version, want := range map[string]error{"0.1.0": errPull, "0.2.0": selfupgrade.ErrSignatureRequired} {
		_, err := Create(context.Background(), Options{
			Version: version, AgentName: "levelrail-agent", Arch: []string{"amd64"}, Out: filepath.Join(t.TempDir(), "b.tar"),
			Fetcher: selfupgrade.Fetcher{BaseURL: srv.URL, AllowHTTP: true, Client: srv.Client()}, Signer: okSigner(),
			Run: func(context.Context, ...string) ([]byte, error) { return nil, errPull },
		})
		if !errors.Is(err, want) {
			t.Errorf("%s: err = %v, want %v", version, err, want)
		}
	}
}
