package agent

import (
	"context"
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/agent/agentpb"
	"github.com/glincker/levelrail/internal/docker"
)

func TestExecuteImagePull_UnsupportedRuntimeCannotPrePull(t *testing.T) {
	err := executeImagePull(context.Background(), nil, &agentpb.PullImageRequest{Ref: "redis:7"})
	if !errors.Is(err, ErrImagePullUnsupported) || !errors.Is(err, docker.ErrCannotPrePull) {
		t.Fatalf("error = %v, want both sentinels", err)
	}
}
