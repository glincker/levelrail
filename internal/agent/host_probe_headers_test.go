package agent

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/agent/agentpb"
	"github.com/glincker/levelrail/kit/probe"
)

func TestExecuteProbe_Headers(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Forwarded-Proto") != "https" {
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	t.Cleanup(srv.Close)
	req := &agentpb.ProbeRequest{Addr: srv.Listener.Addr().String(), Path: "/", Headers: map[string]string{"X-Forwarded-Proto": "https"}}
	resp, err := executeProbe(context.Background(), req)
	if err != nil || resp.GetFailureReason() != "" {
		t.Fatalf("executeProbe() = %v, %v", resp, err)
	}
	req.Headers["X-Long"] = strings.Repeat("v", 2*probe.DefaultMaxHeaderBytes)
	if _, err := executeProbe(context.Background(), req); err != nil {
		t.Fatalf("the agent must leave size limits to the control plane: %v", err)
	}
	req.Headers = map[string]string{"Authorization": "Bearer x"}
	if _, err := executeProbe(context.Background(), req); err == nil {
		t.Fatal("a credential header must be refused by the agent too")
	}
}

func TestCheckRemote_OldAgentRefusesHeaders(t *testing.T) {
	t.Parallel()
	caps := &capSet{}
	caps.store([]string{CapHostProbe})
	tr := newGRPCTransportWithCaps(nil, caps)
	err := tr.CheckRemote(context.Background(), "127.0.0.1:1", probe.Config{Path: "/", Headers: map[string]string{"X-A": "1"}})
	if !errors.Is(err, ErrAgentLacksCapability) || errors.Is(err, probe.ErrRemoteUnsupported) {
		t.Fatalf("CheckRemote() = %v, want a capability error that does not fall back", err)
	}
}
