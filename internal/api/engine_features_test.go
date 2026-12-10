package api

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func TestEngineFeatureWarnings_ZoneLabels(t *testing.T) {
	rt, db, cookie := newMultiNodeRouter(t)
	if got := rt.EngineFeatureWarnings(context.Background()); len(got) != 0 {
		t.Fatalf("warnings with nothing configured: %v", got)
	}
	seedMNNode(t, db, "n1", map[string]string{"zone": "a"})
	if got := rt.EngineFeatureWarnings(context.Background()); !slices.Contains(got, warnZonesNeedEngine) {
		t.Fatalf("warnings = %v", got)
	}
	rec := mnDo(t, rt, cookie, "GET", "/api/v1/system/core", "")
	if body := rec.Body.String(); !strings.Contains(body, warnZonesNeedEngine) {
		t.Fatalf("status body lacks the warning: %s", body)
	}
}
