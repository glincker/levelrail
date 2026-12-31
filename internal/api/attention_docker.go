package api

import (
	"context"
	"net/http"
	"runtime"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/localmode"
)

// dockerDownAttentionItems names Docker as the cause when the engine stops answering.
func (rt *Router) dockerDownAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: 460e7a38c15d
	if rt.dockerPinger == nil || !rt.isInstanceAdmin(r, abilities) {
		return nil
	}
	ctx, cancel := context.WithTimeout(r.Context(), dockerPingTimeout)
	defer cancel()
	// A caller who went away says nothing about Docker.
	if rt.pingDocker(ctx) == nil || r.Context().Err() != nil {
		return nil
	}
	// The ping error stays out: it can carry the socket path.
	fix := localmode.DockerFix(runtime.GOOS, nil)
	if vm, _ := managedVM(); vm {
		fix = macVMRestartHint
	}
	it := feedItem(attention.Critical, attention.KindDockerDown, "docker",
		"Docker is not reachable, so apps cannot be started or checked: "+fix, map[string]string{"fix": fix})
	it.Link = "/settings/control-plane-health"
	return []attention.Item{it}
}
