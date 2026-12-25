package registrycatalog

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTagInfo_ReadsIndexThroughItsImage(t *testing.T) {
	t.Parallel()
	const index = "application/vnd.oci.image.index.v1+json"
	bodies := map[string]string{
		"/v2/app/manifests/v1": `{"manifests":[{"digest":"sha256:att","platform":{"architecture":"unknown"}},` +
			`{"digest":"sha256:img","platform":{"architecture":"amd64"}}]}`,
		"/v2/app/manifests/sha256:img": `{"config":{"digest":"sha256:cfg"}}`,
		"/v2/app/blobs/sha256:cfg":     `{"created":"2026-01-02T03:04:05Z"}`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := bodies[r.URL.Path]
		// A registry answers 404 for a stored index the caller did not say it accepts.
		if !ok || (strings.HasSuffix(r.URL.Path, "/v1") && !strings.Contains(r.Header.Get("Accept"), index)) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Docker-Content-Digest", "sha256:index")
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	got, err := NewClient().TagInfo(context.Background(), srv.URL, "u", "p", "app", "v1")
	if err != nil || got.Digest != "sha256:index" || got.Created.Year() != 2026 {
		t.Fatalf("tag info = %+v, %v", got, err)
	}
}
