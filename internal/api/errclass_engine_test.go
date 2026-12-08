package api

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestClassifyDockerSocketDialError(t *testing.T) {
	t.Setenv("DOCKER_HOST", "unix:///custom/docker.sock")
	err := fmt.Errorf("list containers: %w", errors.New("dial unix /custom/docker.sock: connect: no such file or directory"))
	got := classifyError(err)
	if got == nil || got.status != http.StatusServiceUnavailable || got.Code != errCodeDockerUnavailable {
		t.Fatalf("got %+v", got)
	}
	if got.Fix == nil || !strings.Contains(got.Message, "unix:///custom/docker.sock") {
		t.Fatalf("missing fix or socket: %+v", got)
	}
}
