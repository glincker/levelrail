package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestNodeRebootAttentionItems(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	done := time.Now().Add(-time.Hour)
	boots := map[string]int64{
		"waiting":  done.Add(-time.Hour).Unix(),
		"silent":   0,
		"rebooted": done.Add(time.Minute).Unix(),
		"clean":    0,
	}
	p := rt.buildPatcher()
	for id, boot := range boots {
		if err := db.SaveNode(ctx, store.Node{ID: id, Name: id, Status: store.NodeStatusOnline}); err != nil {
			t.Fatalf("seed node: %v", err)
		}
		if err := db.SaveNodeFacts(ctx, id, store.NodeFacts{BootUnixSeconds: boot}, time.Now()); err != nil {
			t.Fatalf("seed facts: %v", err)
		}
		p.record(nodePatchRun{ID: id + "-1", NodeID: id, Status: patchRunSucceeded, FinishedAt: &done, RebootRequired: true}, 0)
	}
	// A later run that needs no reboot clears it; a later failed one does not.
	p.record(nodePatchRun{ID: "clean-2", NodeID: "clean", Status: patchRunSucceeded, FinishedAt: &done}, 0)
	p.record(nodePatchRun{ID: "silent-2", NodeID: "silent", Status: patchRunFailed, FinishedAt: &done}, 0)
	req := asInstanceCaller(httptest.NewRequest(http.MethodGet, "/api/v1/attention", nil))

	if got := rt.nodeRebootAttentionItems(req, []string{AbilityRead}); got != nil {
		t.Fatalf("read only caller got %+v", got)
	}
	got := map[string]bool{}
	for _, it := range rt.nodeRebootAttentionItems(req, []string{AbilityRoot}) {
		got[it.Subject] = true
	}
	if len(got) != 2 || !got["waiting"] || !got["silent"] {
		t.Fatalf("subjects = %v, want waiting and silent", got)
	}

	rt.localNodeID = "silent"
	for _, it := range rt.nodeRebootAttentionItems(req, []string{AbilityRoot}) {
		wantLink, wantCommand := "/nodes/"+it.Subject, false
		if it.Subject == "silent" {
			wantLink, wantCommand = "/security", true
		}
		if it.Link != wantLink || strings.Contains(it.Action, "levelrail-cli host-actions reboot") != wantCommand {
			t.Errorf("%s: link = %q, action = %q", it.Subject, it.Link, it.Action)
		}
	}
}
