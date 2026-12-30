package api

import (
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/network"
	"github.com/glincker/levelrail/internal/store"
)

func TestBuildEgressProposalKeepsOnlyAnsweredExternalNames(t *testing.T) {
	now := time.Now().UTC()
	hit := func(name, reason string, age time.Duration) store.EgressDryRunName {
		return store.EgressDryRunName{QName: name, Reason: reason, Count: 1, FirstSeen: now.Add(-age), LastSeen: now}
	}
	out := egressProposalResponse{Days: 7, RetentionHours: 720}
	buildEgressProposal(&out, []store.EgressDryRunName{
		hit("api.example.com.", network.ReasonForwarded, 3*time.Hour),
		hit("db.internal.", network.ReasonLocalRecord, 3*time.Hour),
		hit("_srv.example.com.", network.ReasonForwarded, time.Hour),
		hit("down.example.com.", network.ReasonUpstreamFailed, time.Hour),
	}, nil, 10, now)
	if len(out.Hosts) != 1 || out.Hosts[0].Host != "api.example.com" || len(out.Skipped) != 2 || out.State != egressProposalWatching {
		t.Errorf("got %+v", out)
	}
}
