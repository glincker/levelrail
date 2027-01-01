package main

import (
	"context"
	"errors"
	"io"
	"testing"

	cerrdefs "github.com/containerd/errdefs"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/proxyroutes"
)

type failingExecRuntime struct {
	docker.Runtime
	err error
}

func (r failingExecRuntime) Exec(context.Context, string, []string) (io.ReadCloser, error) {
	return nil, r.err
}

func TestProxyContainerExecReportsMissingContainer(t *testing.T) {
	for err, want := range map[error]bool{cerrdefs.ErrNotFound: true, cerrdefs.ErrConflict: false} {
		_, got := proxyContainerExec{rt: failingExecRuntime{err: err}}.Exec(context.Background(), "edge-nginx", nil)
		if errors.Is(got, proxyroutes.ErrContainerNotFound) != want || !errors.Is(got, err) {
			t.Errorf("%v: got %v, want not found %v", err, got, want)
		}
	}
}
