package agent

import (
	"context"
	"strings"

	"github.com/glincker/levelrail/internal/agent/agentpb"
	"github.com/glincker/levelrail/internal/runtimesettings/registrymirror"
)

// CapImageMirror means the agent honors the mirror policy carried on a request. An older
// agent is never sent one, so the login stays off its wire and it pulls as before.
const CapImageMirror = "image_mirror"

// attachImageMirror adds the policy in force to one outgoing request. The login goes only
// with requests that pull.
func (t *GRPCTransport) attachImageMirror(ctx context.Context, req *agentpb.AgentRequest) {
	// ref: cd9d7637cbe1
	if !t.caps.has(CapImageMirror) {
		return
	}
	m := registrymirror.Current(ctx)
	targets := m.Targets()
	if len(targets) == 0 {
		return
	}
	out := &agentpb.ImageMirror{Prefix: m.Prefix, Rules: m.Rules}
	if requestPulls(req) {
		for _, target := range targets {
			host, _, _ := strings.Cut(target, "/")
			if user, password, ok := registrymirror.Credential(ctx, host); ok {
				out.LoginHost, out.Username, out.Password = host, user, password
				break
			}
		}
	}
	req.ImageMirror = out
}

func requestPulls(req *agentpb.AgentRequest) bool {
	switch req.GetOp().(type) {
	case *agentpb.AgentRequest_Create, *agentpb.AgentRequest_PullImage, *agentpb.AgentRequest_EnsureVolume,
		*agentpb.AgentRequest_EnsureShareVolume, *agentpb.AgentRequest_Build:
		return true
	}
	return false
}

// withRequestMirror applies a received policy to this request only. It lives in memory and
// dies with ctx: nothing is written down or logged.
func withRequestMirror(ctx context.Context, in *agentpb.ImageMirror) context.Context {
	if in == nil {
		return ctx
	}
	var login registrymirror.Login
	if in.GetLoginHost() != "" {
		host, user, password := in.GetLoginHost(), in.GetUsername(), in.GetPassword()
		login = func(_ context.Context, h string) (string, string, bool) {
			if !strings.EqualFold(h, host) {
				return "", "", false
			}
			return user, password, true
		}
	}
	return registrymirror.WithOverride(ctx, registrymirror.Mirror{Prefix: in.GetPrefix(), Rules: in.GetRules()}, login)
}
