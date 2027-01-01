package database

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
)

type hungRemoveRuntime struct{ docker.Runtime }

func (hungRemoveRuntime) Create(context.Context, docker.ContainerSpec) (string, error) {
	return "helper", nil
}

func (hungRemoveRuntime) Start(context.Context, string) error { return nil }

func (hungRemoveRuntime) ExecWithInput(context.Context, string, []string, io.Reader) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader("")), nil
}

func (hungRemoveRuntime) Remove(ctx context.Context, _ string, _ bool) error {
	<-ctx.Done()
	return ctx.Err()
}

func TestProvisionCertsReturnsWhenHelperRemoveHangs(t *testing.T) {
	t.Setenv("LEVELRAIL_HELPER_REMOVE_TIMEOUT_SECONDS", "1")
	c := &Controller{runtime: hungRemoveRuntime{}}
	if err := c.provisionCerts(context.Background(), "main", "postgres", "16", &TLSMaterial{}); err != nil {
		t.Fatal(err)
	}
}
