package agent

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/agent/agentpb"
	"github.com/glincker/levelrail/internal/runtimesettings/registrymirror"
)

func TestImageMirrorWire(t *testing.T) {
	ctx := registrymirror.WithOverride(context.Background(),
		registrymirror.Mirror{Rules: []string{"docker.io=art.example.com/hub"}},
		func(context.Context, string) (string, string, bool) { return "u", "p", true })
	pull := func() *agentpb.AgentRequest {
		return &agentpb.AgentRequest{Op: &agentpb.AgentRequest_PullImage{PullImage: &agentpb.PullImageRequest{Ref: "nginx"}}}
	}

	old := pull()
	(&GRPCTransport{caps: &capSet{}}).attachImageMirror(ctx, old)
	if old.GetImageMirror() != nil {
		t.Fatal("an older agent must not be sent the policy")
	}

	current := &GRPCTransport{caps: &capSet{set: map[string]bool{CapImageMirror: true}}}
	list := &agentpb.AgentRequest{Op: &agentpb.AgentRequest_ListByPrefix{ListByPrefix: &agentpb.ListByPrefixRequest{}}}
	current.attachImageMirror(ctx, list)
	if list.GetImageMirror() == nil || list.GetImageMirror().GetPassword() != "" {
		t.Fatal("a read gets the rules and no login")
	}

	req := pull()
	current.attachImageMirror(ctx, req)
	got := withRequestMirror(context.Background(), req.GetImageMirror())
	if ref := registrymirror.Image(got, "nginx"); ref != "art.example.com/hub/library/nginx:latest" {
		t.Errorf("agent rewrite = %q", ref)
	}
	if user, password, ok := registrymirror.Credential(got, "art.example.com"); !ok || user != "u" || password != "p" {
		t.Error("agent did not get the login")
	}
	if _, _, ok := registrymirror.Credential(got, "other.example.com"); ok {
		t.Error("login offered to another host")
	}
}
