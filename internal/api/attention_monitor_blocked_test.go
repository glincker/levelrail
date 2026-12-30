package api

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/monitor"
	"github.com/glincker/levelrail/kit/netguard"
)

type blockedMonitorStub struct {
	pausedMonitorStub
	reasons map[string]string
}

func (s blockedMonitorStub) Results(_ context.Context, id string, _ time.Duration, _ int) (monitor.History, error) {
	return monitor.History{Raw: []monitor.Result{{MonitorID: id, Reason: s.reasons[id]}}}, nil
}

func TestBlockedMonitorAttentionItems(t *testing.T) {
	rt, db := newTestRouter(t)
	r := authedRequest(t, loginTestSession(t, rt, db), "GET", "/api/v1/attention/feed", "")
	if items := rt.blockedMonitorAttentionItems(r, []string{AbilityRead}); len(items) != 0 {
		t.Fatalf("items with monitors off = %+v", items)
	}
	dns := func(id string, enabled bool) monitor.Monitor {
		return monitor.Monitor{ID: id, Name: id, Kind: monitor.KindDNS, Enabled: enabled, Spec: monitor.Spec{Host: id + ".internal"}}
	}
	rt.SetMonitors(blockedMonitorStub{
		pausedMonitorStub: pausedMonitorStub{monitors: []monitor.Monitor{dns("blocked", true), dns("fine", true), dns("paused", false)}},
		reasons:           map[string]string{"blocked": monitor.ReasonBlocked, "paused": monitor.ReasonBlocked},
	})
	items := rt.blockedMonitorAttentionItems(r, []string{AbilityRead})
	if len(items) != 1 || items[0].Subject != "blocked" || !strings.Contains(items[0].Detail, netguard.AllowPrivateEnv) {
		t.Fatalf("items = %+v, want the blocked monitor once with the fix", items)
	}
}
