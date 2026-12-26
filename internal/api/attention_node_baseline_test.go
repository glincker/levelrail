package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestNodeBaselineAttentionItems(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	section := func(hash string) store.NodeBaselineSection {
		return store.NodeBaselineSection{Known: true, Data: json.RawMessage(`{"files":{"etc/x":"` + hash + `"}}`)}
	}
	save := func(id string, s store.NodeSnapshot) {
		if err := db.SaveNodeSnapshot(ctx, id, s, time.Now()); err != nil {
			t.Fatalf("save snapshot: %v", err)
		}
	}
	for _, id := range []string{"changed", "same", "unreadable", "never"} {
		if err := db.SaveNode(ctx, store.Node{ID: id, Name: id, Status: store.NodeStatusOnline}); err != nil {
			t.Fatalf("seed node: %v", err)
		}
		save(id, store.NodeSnapshot{"sshd": section("1"), "cron": section("1")})
		if id == "never" {
			continue
		}
		b, err := db.GetNodeBaseline(ctx, id)
		if err != nil {
			t.Fatalf("get baseline: %v", err)
		}
		if err := db.AcceptNodeBaseline(ctx, id, b.Revision, "root", time.Now()); err != nil {
			t.Fatalf("accept: %v", err)
		}
	}
	save("changed", store.NodeSnapshot{"sshd": section("2"), "cron": section("1")})
	save("unreadable", store.NodeSnapshot{"sshd": {}, "cron": section("1")})
	save("never", store.NodeSnapshot{"sshd": section("2")})
	req := asInstanceCaller(httptest.NewRequest(http.MethodGet, "/api/v1/attention", nil))

	if got := rt.nodeBaselineAttentionItems(req, []string{AbilityRead}); got != nil {
		t.Fatalf("read only caller got %+v", got)
	}
	got := rt.nodeBaselineAttentionItems(req, []string{AbilityRoot})
	if len(got) != 2 || got[0].Subject != "changed" || got[0].Params["sections"] != "sshd" {
		t.Fatalf("items = %+v, want changed with sshd first", got)
	}
	if got[1].Subject != "unreadable" || got[1].Params["unreadable"] != "sshd" || got[1].Params["sections"] != "" {
		t.Errorf("an accepted section that stopped being readable = %+v", got[1])
	}
	if items := rt.nodeBaselineAttentionItems(asTeamCaller(req), []string{AbilityRoot}); items != nil {
		t.Errorf("team scoped root saw %+v", items)
	}
}
