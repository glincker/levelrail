package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestNodeOSEOLAttentionItems(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	for id, version := range map[string]string{"old": "18.04", "silent": ""} {
		if err := db.SaveNode(ctx, store.Node{ID: id, Name: id, Status: store.NodeStatusOnline}); err != nil {
			t.Fatalf("seed node: %v", err)
		}
		if version == "" {
			continue
		}
		if err := db.SaveNodeFacts(ctx, id, store.NodeFacts{OSID: "ubuntu", OSVersion: version}, time.Now()); err != nil {
			t.Fatalf("seed facts: %v", err)
		}
	}
	req := asInstanceCaller(httptest.NewRequest(http.MethodGet, "/api/v1/attention", nil))

	if got := rt.nodeOSEOLAttentionItems(req, []string{AbilityRead}); got != nil {
		t.Fatalf("read only caller got %+v", got)
	}
	got := rt.nodeOSEOLAttentionItems(req, []string{AbilityRoot})
	if len(got) != 1 || got[0].Subject != "old" || got[0].Kind != kindNodeOSEOL || got[0].Link != "/nodes/inventory" {
		t.Fatalf("items = %+v, want one for the ended server", got)
	}
}
