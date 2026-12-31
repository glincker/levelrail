package docker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSecretDirsDroppedByPruneAndSweep(t *testing.T) {
	root := t.TempDir()
	t.Setenv(EnvSecretFilesDir, root)
	mk := func(name string, age time.Duration) string {
		dir := filepath.Join(root, name)
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		when := time.Now().Add(-age)
		if err := os.Chtimes(dir, when, when); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	pruned := mk("web~00000000000000aa", time.Hour)
	used := mk("api~00000000000000bb", time.Hour)
	orphan := mk("old~00000000000000cc", time.Hour)
	fresh := mk("new~00000000000000dd", 0)
	foreign := mk("something-else", time.Hour)

	listFails := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if !strings.HasSuffix(r.URL.Path, "/containers/json") {
			_, _ = io.WriteString(w, `{}`)
			return
		}
		if listFails {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		item := `{"Id":"%s","Names":["/%s"],"State":"%s","Labels":{"` + secretDirLabel + `":"%s"}}`
		body := fmt.Sprintf(item, "u", "api", "running", used)
		if strings.Contains(r.URL.RawQuery, "status") {
			body = fmt.Sprintf(item, "p", "web", "exited", pruned)
		}
		_, _ = io.WriteString(w, "["+body+"]")
	}))
	t.Cleanup(srv.Close)
	t.Setenv("DOCKER_HOST", "tcp://"+strings.TrimPrefix(srv.URL, "http://"))
	c, err := NewClient()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	ctx := context.Background()
	exists := func(dir string) bool { _, err := os.Stat(dir); return err == nil }

	if _, err := c.PruneContainers(ctx, nil); err != nil {
		t.Fatalf("prune: %v", err)
	}
	if exists(pruned) {
		t.Error("pruned container kept its secret directory")
	}

	listFails = true
	if err := c.SweepSecretDirs(ctx, time.Minute); err == nil || !exists(orphan) {
		t.Fatalf("failed listing: err = %v, orphan kept = %v", err, exists(orphan))
	}
	listFails = false
	if err := c.SweepSecretDirs(ctx, time.Minute); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if exists(orphan) {
		t.Error("orphan kept")
	}
	for _, dir := range []string{used, fresh, foreign} {
		if !exists(dir) {
			t.Errorf("%s deleted", filepath.Base(dir))
		}
	}
}

func TestStartReportsMissingSecretFilesWhenRootIsGone(t *testing.T) {
	root := filepath.Join(t.TempDir(), "gone")
	t.Setenv(EnvSecretFilesDir, root)
	dir := filepath.Join(root, "web~00000000000000aa")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/start") {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `{"message":"bind source path does not exist"}`)
			return
		}
		_, _ = io.WriteString(w, `{"Id":"web","Name":"/web","Config":{"Labels":{"`+secretDirLabel+`":"`+dir+`"}}}`)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("DOCKER_HOST", "tcp://"+strings.TrimPrefix(srv.URL, "http://"))
	c, err := NewClient()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	if err := c.Start(context.Background(), "web"); !errors.Is(err, ErrSecretFilesMissing) {
		t.Fatalf("start: error = %v, want ErrSecretFilesMissing", err)
	}
}
