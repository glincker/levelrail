package api

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestEnvRevisionRestore_ShowsOnTimeline(t *testing.T) {
	f := newEnvFixture(t)
	f.do(t, f.cookie, http.MethodPut, "/api/v1/apps/web", `{"name":"web","image":"img:v1","port":3000,"env":{"PORT":"3000"}}`, http.StatusOK)
	f.do(t, f.cookie, http.MethodPut, "/api/v1/apps/web", `{"name":"web","image":"img:v1","port":3000,"env":{"PORT":"3001"}}`, http.StatusOK)
	f.do(t, f.cookie, http.MethodPost, "/api/v1/apps/web/env/revisions/1/restore", `{"confirm":"web"}`, http.StatusOK)

	events, err := f.db.ListAppEvents(context.Background(), "web", nil, time.Time{}, []string{store.AppEventEnvChange}, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := slices.ContainsFunc(events, func(e store.AppEvent) bool {
		return e.Title == "Restored env revision 1: PORT" && slices.Equal(e.Keys, []string{"PORT"})
	})
	if !found {
		t.Fatalf("no restore event in %+v", events)
	}
}
