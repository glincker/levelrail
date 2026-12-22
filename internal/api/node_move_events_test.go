package api

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/eventhook/eventtypes"
	"github.com/glincker/levelrail/internal/nodemove"
	"github.com/glincker/levelrail/internal/store"
)

func TestMoveEvent_ReachesChangeStreamWithoutErrorText(t *testing.T) {
	rt, _ := newTestRouter(t)
	sub, _ := rt.changes.subscribe("token:t1", 8, 1)
	ev := nodemove.Event{Type: eventtypes.MoveFinished, Move: &store.NodeMove{
		ID: "mv_1", Kind: store.NodeMoveKindApp, Resource: "web", Status: store.NodeMoveStatusFailed, Error: "hunter2",
	}}
	(&moveExecutor{rt: rt}).notify(ev)
	got := <-sub.ch
	if got.topic != changeApps || got.name != "web" || got.detail == nil || got.detail.Type != eventtypes.MoveFinished {
		t.Fatalf("change event = %+v detail=%+v", got, got.detail)
	}
	for k, v := range ev.Data() {
		if s, ok := v.(string); ok && strings.Contains(s, "hunter2") {
			t.Fatalf("payload %s carries the error text", k)
		}
	}
}
