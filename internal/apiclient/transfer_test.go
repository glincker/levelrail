package apiclient

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTransfersOutliveTheCallTimeout(t *testing.T) {
	const callTimeout = 100 * time.Millisecond
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		_, _ = io.WriteString(w, "{")
		w.(http.Flusher).Flush()
		time.Sleep(3 * callTimeout)
		_, _ = io.WriteString(w, "}")
	}))
	defer srv.Close()

	ctx := context.Background()
	c := NewClient(srv.URL, "tok")
	c.hc.Timeout = callTimeout // stands in for the default, without marking it explicit

	transfers := map[string]func() error{
		"download": func() error { _, err := c.DownloadBackupTo(ctx, "db", "1", io.Discard); return err },
		"volume file": func() error {
			_, err := c.DownloadVolumeFile(ctx, "app", "data", "/a", io.Discard)
			return err
		},
		"upload": func() error {
			_, err := c.UploadImage(ctx, strings.NewReader("tar"), "", false)
			return err
		},
		"evidence pack": func() error { return c.DownloadEvidencePack(ctx, "p", &bytes.Buffer{}) },
	}
	for name, run := range transfers {
		if err := run(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}

	bounded := NewClient(srv.URL, "tok", WithTimeout(callTimeout))
	if _, err := bounded.DownloadBackupTo(ctx, "db", "1", io.Discard); err == nil {
		t.Error("an explicit timeout must still bound a download")
	}
}
