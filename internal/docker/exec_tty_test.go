package docker

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestTTYSessionExitCodeWaitsForTheCommandToStop(t *testing.T) {
	var inspects atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/exec/e1/json") {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if inspects.Add(1) == 1 {
			_, _ = w.Write([]byte(`{"ID":"e1","Running":true,"ExitCode":0}`))
			return
		}
		_, _ = w.Write([]byte(`{"ID":"e1","Running":false,"ExitCode":3}`))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("DOCKER_HOST", "tcp://"+strings.TrimPrefix(srv.URL, "http://"))
	c, err := NewClient()
	if err != nil {
		t.Fatalf("NewClient() error = %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })

	s := &ttySession{cli: c.cli, execID: "e1", container: "web", cmd: []string{"sh"}, closed: make(chan struct{})}
	err = s.resolve(io.EOF)

	var exit *ExecExitError
	if !errors.As(err, &exit) || exit.ExitCode != 3 {
		t.Fatalf("resolve() = %v, want exit code 3", err)
	}
}
