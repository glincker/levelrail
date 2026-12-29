package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestDownloadPackKeepsOldFileOnFailure(t *testing.T) {
	for name, tc := range map[string]struct {
		status  int
		cutOff  bool
		want    string
		wantErr bool
	}{
		"refused":  {status: http.StatusInternalServerError, want: "old pack", wantErr: true},
		"cut off":  {status: http.StatusOK, cutOff: true, want: "old pack", wantErr: true},
		"complete": {status: http.StatusOK, want: "new pack"},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				// A length longer than the body makes the client see a truncated download.
				if tc.cutOff {
					w.Header().Set("Content-Length", "1000")
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte("new pack"))
			}))
			defer srv.Close()
			dir := t.TempDir()
			out := filepath.Join(dir, "pack.zip")
			if err := os.WriteFile(out, []byte("old pack"), 0o600); err != nil {
				t.Fatal(err)
			}

			err := downloadPack(context.Background(), apiclient.NewClient(srv.URL, ""), "p1", out)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			got, err := os.ReadFile(out) //nolint:gosec // test temp file
			if err != nil || string(got) != tc.want {
				t.Fatalf("file = %q, %v, want %q", got, err, tc.want)
			}
			info, err := os.Stat(out)
			if err != nil {
				t.Fatal(err)
			}
			if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
				t.Fatalf("mode = %v, want 0600", info.Mode().Perm())
			}
			if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
				t.Fatalf("leftover files: %v, %v", entries, err)
			}
		})
	}
}
