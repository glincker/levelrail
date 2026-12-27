package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/localenv"
)

func TestDatabasesPull_InterruptRemovesContainerAndDump(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a process cannot send itself an interrupt on windows")
	}
	t.Setenv("TMPDIR", t.TempDir())
	backups := exportFake(t, "succeeded", new(int32), new(string))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/databases/mydb" {
			_, _ = io.WriteString(w, `{"name":"mydb","engine":"postgres","version":"16"}`)
			return
		}
		backups.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)

	var removed bool
	old := pullDocker
	t.Cleanup(func() { pullDocker = old })
	pullDocker = func() (localenv.DockerFunc, error) {
		return func(ctx context.Context, _ []string, stdin io.Reader, args ...string) (string, error) {
			if args[0] == "rm" {
				removed = ctx.Err() == nil
				return "", nil
			}
			if stdin == nil {
				return "", nil
			}
			self, err := os.FindProcess(os.Getpid())
			if err != nil {
				return "", err
			}
			if err := self.Signal(os.Interrupt); err != nil {
				return "", err
			}
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(10 * time.Second):
				return "", nil
			}
		}, nil
	}
	code, out, stderr := runDBCLI("databases", "pull", "mydb", "--raw", "--latest", "--api-url", srv.URL, "--token", "t")
	if code == exitOK || !removed {
		t.Fatalf("exit %d, container removed %v: %s%s", code, removed, out, stderr)
	}
	left, err := os.ReadDir(os.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range left {
		if strings.HasPrefix(f.Name(), ".pull-") {
			t.Errorf("the dump %s was left behind", f.Name())
		}
	}
}
