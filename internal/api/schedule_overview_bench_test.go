package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func BenchmarkScheduleOverviewPipelines200(b *testing.B) {
	rt, db := newTestRouter(b)
	rt.SetPipelines(db, nil)
	cookie, err := loginTestSessionSlow(rt, db)
	if err != nil {
		b.Fatalf("login: %v", err)
	}
	ctx := context.Background()
	now := time.Now().UTC()
	for i := range 200 {
		project := fmt.Sprintf("proj_%d", i%10)
		if i < 10 {
			if err := db.SaveProject(ctx, store.Project{ID: project, Name: project, CreatedAt: now.Format(time.RFC3339)}); err != nil {
				b.Fatalf("seed project: %v", err)
			}
		}
		_, err := db.CreatePipeline(ctx, store.Pipeline{ID: fmt.Sprintf("pipe-%03d", i), AppName: store.ProjectPipelineOwner(project),
			Name: fmt.Sprintf("p%03d", i), Enabled: true, CreatedAt: now, UpdatedAt: now,
			YAML: "version: 1\non:\n  schedule: [\"0 3 * * *\"]\njobs:\n  a:\n    image: alpine\n    steps:\n      - run: echo hi\n"})
		if err != nil {
			b.Fatalf("seed pipeline: %v", err)
		}
	}
	h := rt.Handler()
	b.ReportAllocs()
	for b.Loop() {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/schedules", nil)
		req.AddCookie(cookie)
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || rec.Body.Len() < 10000 {
			b.Fatalf("status = %d, len = %d, body = %.200s", rec.Code, rec.Body.Len(), rec.Body.String())
		}
	}
}
