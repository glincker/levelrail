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

type countingFlags struct {
	*store.DB
	all, perApp int
}

func (c *countingFlags) ListFeatureFlags(ctx context.Context) ([]store.FeatureFlag, error) {
	c.all++
	return c.DB.ListFeatureFlags(ctx)
}

func (c *countingFlags) ListFeatureFlagsForService(ctx context.Context, name string) ([]store.FeatureFlag, error) {
	c.perApp++
	return c.DB.ListFeatureFlagsForService(ctx, name)
}

func TestOFREPBulkReadsFlagsOnce(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	now := time.Now().UTC()
	for i := range 8 {
		app := fmt.Sprintf("app%d", i)
		seedScheduledTaskApp(t, db, app)
		f := store.FeatureFlag{ID: "ff_" + app, Key: app + "-flag", Name: app, ServiceName: app, Enabled: true, RolloutPercentage: 100, CreatedAt: now, UpdatedAt: now}
		if err := db.SaveFeatureFlag(t.Context(), f); err != nil {
			t.Fatal(err)
		}
	}
	counter := &countingFlags{DB: db}
	rt.featureFlags = counter
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/ofrep/v1/evaluate/flags", `{"context":{}}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("bulk = %d %s", rec.Code, rec.Body)
	}
	if counter.all != 1 || counter.perApp != 0 {
		t.Fatalf("flag reads = %d bulk, %d per app", counter.all, counter.perApp)
	}
}
