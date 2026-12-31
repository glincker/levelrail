package localmode

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
)

func TestReadEngineSizeAndWarning(t *testing.T) {
	// Unix socket paths are length limited, so not t.TempDir.
	dir, err := os.MkdirTemp("", "es")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	sock := filepath.Join(dir, "e.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Skipf("unix listener unavailable: %v", err)
	}
	srv := &http.Server{ReadHeaderTimeout: time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"MemTotal":2147483648,"NCPU":2}`))
	})}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })

	got, err := ReadEngineSize(context.Background(), sock)
	if err != nil || got != (EngineSize{MemoryMiB: 2048, CPUs: 2}) {
		t.Fatalf("got %+v, %v", got, err)
	}
	none := func(string) (string, bool) { return "", false }
	for kind, want := range map[docker.RuntimeKind]string{
		docker.RuntimeKindColima:        "colima start",
		docker.RuntimeKindPodman:        "podman machine set",
		docker.RuntimeKindDockerDesktop: "settings",
	} {
		if w := SizeWarning(got, kind, none); !strings.Contains(w, "2048 MiB") || !strings.Contains(w, want) {
			t.Errorf("%s: %q", kind, w)
		}
	}
	if w := SizeWarning(EngineSize{MemoryMiB: 8192, CPUs: 4}, docker.RuntimeKindColima, none); w != "" {
		t.Errorf("enough: %q", w)
	}
	if w := SizeWarning(EngineSize{}, docker.RuntimeKindColima, none); w != "" {
		t.Errorf("no value: %q", w)
	}
}
