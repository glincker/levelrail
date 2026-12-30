package api

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/hostfacts"
	appspec "github.com/glincker/levelrail/internal/spec"
)

type zombieDocker struct {
	DockerPinger
	processLister
}

func TestZombieAdviceIgnoresUnsafeAppLabel(t *testing.T) {
	lister := processLister{states: []docker.ContainerState{
		{ID: "aaa", Name: "third-party", Labels: map[string]string{appspec.AppLabelKey: "x; reboot"}},
		{ID: "bbb", Name: "web-1", Labels: map[string]string{appspec.AppLabelKey: "web"}},
	}}
	rt := NewRouter(slog.New(slog.NewTextHandler(io.Discard, nil)), testBrand(), openTestDB(t), WithDockerPinger(zombieDocker{processLister: lister}))
	parents := []hostfacts.ZombieParent{{ContainerID: "aaa111"}, {ContainerID: "bbb222"}}
	rt.nameZombieParents(context.Background(), parents)
	if parents[0].App != "" || strings.Contains(parents[0].Advice, "reboot") {
		t.Errorf("unsafe label used: %+v", parents[0])
	}
	if parents[1].App != "web" || !strings.Contains(parents[1].Advice, "runtime set web --init") {
		t.Errorf("valid label lost: %+v", parents[1])
	}
}
