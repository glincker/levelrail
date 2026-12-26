package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func seedJobList(tb testing.TB, db *store.DB, n int) {
	tb.Helper()
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "levelrail/web:1", Port: 3000}); err != nil {
		tb.Fatalf("seed app: %v", err)
	}
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range n {
		id := fmt.Sprintf("job-%03d", i)
		task := store.ScheduledTask{ID: id, ServiceName: "web", Name: id, Command: []string{"echo"}, Schedule: "0 3 * * *",
			Enabled: true, CreatedAt: base.Add(time.Duration(i) * time.Second), UpdatedAt: base}
		if i%3 == 1 {
			task.Mode = store.ScheduledTaskModeHTTP
		}
		if err := db.SaveScheduledTask(ctx, task); err != nil {
			tb.Fatalf("seed job: %v", err)
		}
		var err error
		switch {
		case i%3 == 1:
			err = db.SetScheduledTaskHTTP(ctx, store.ScheduledTaskHTTP{TaskID: id, Method: "POST", Path: "/run",
				Headers: []store.ScheduledTaskHeader{{Name: "X-A", Value: "b"}}})
		case i%5 == 0 && i > 0:
			err = db.SetScheduledTaskChain(ctx, id, fmt.Sprintf("job-%03d", i-1))
		case i%2 == 0:
			err = db.SetScheduledTaskGuards(ctx, id, store.ScheduledTaskGuards{AlertOnFailure: true, KeepRuns: i, KeepDays: 7})
		}
		if err != nil {
			tb.Fatalf("seed job %s extras: %v", id, err)
		}
	}
}

// The batched list must equal the per-job path used by the single job routes.
func TestListScheduledTasks_MatchesPerJobResources(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedJobList(t, db, 20)

	req := authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/jobs", "")
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	tasks, err := db.ListScheduledTasksForService(context.Background(), "web")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	want := make([]scheduledTaskResource, 0, len(tasks))
	for _, task := range tasks {
		want = append(want, rt.jobResource(context.Background(), task))
	}
	raw, err := json.Marshal(want)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	if got := rec.Body.String(); got != string(raw)+"\n" {
		t.Fatalf("list differs\n got %s\nwant %s", got, raw)
	}
}

func BenchmarkListScheduledTasks100(b *testing.B) {
	rt, db := newTestRouter(b)
	cookie, err := loginTestSessionSlow(rt, db)
	if err != nil {
		b.Fatalf("login: %v", err)
	}
	seedJobList(b, db, 100)
	h := rt.Handler()
	b.ReportAllocs()
	for b.Loop() {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/apps/web/jobs", nil)
		req.AddCookie(cookie)
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("status = %d", rec.Code)
		}
	}
}
