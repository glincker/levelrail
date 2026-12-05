package api

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/telemetry"
)

func TestServiceMapScopedCaller(t *testing.T) {
	f := newVisibilityFixture(t)
	ctx := context.Background()
	tel, err := telemetry.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Close() })
	WithTraceStore(tel)(f.rt)
	now := time.Now()
	var spans []telemetry.Span
	call := func(trace, from, to string) {
		for _, s := range []telemetry.Span{{SpanID: "c" + trace, ResourceID: "service:" + from, Kind: 3},
			{SpanID: "s" + trace, ParentID: "c" + trace, ResourceID: "service:" + to, Kind: 2}} {
			s.TraceID, s.Name, s.StartNs, s.EndNs = trace, "n", now.Add(-time.Minute).UnixNano(), now.UnixNano()
			spans = append(spans, s)
		}
	}
	call("1", "dev-web", "prod-web")
	call("2", "prod-web", "dev-web")
	call("3", "loose-web", "prod-web")
	if err := tel.WriteSpans(ctx, spans); err != nil {
		t.Fatal(err)
	}
	for _, p := range unrestrictedPrincipals {
		rec := f.do(t, p.as, http.MethodGet, "/api/v1/service-map", "")
		var got serviceMapResource
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil || len(got.Edges) != 3 {
			t.Fatalf("%s: %d %s", p.name, rec.Code, rec.Body.String())
		}
	}
	for _, p := range restrictedPrincipals {
		rec := f.do(t, p.as, http.MethodGet, "/api/v1/service-map", "")
		var got serviceMapResource
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil {
			t.Fatalf("%s: %d %s", p.name, rec.Code, rec.Body.String())
		}
		if len(got.Edges) != 0 || got.Truncated || strings.Contains(rec.Body.String(), "prod-web") {
			t.Fatalf("%s leaked a hidden peer: %s", p.name, rec.Body.String())
		}
	}
	for _, q := range []string{"nope", "1s", "100000h"} {
		if rec := f.do(t, asOperator, http.MethodGet, "/api/v1/service-map?window="+q, ""); rec.Code != http.StatusBadRequest {
			t.Fatalf("window=%s: %d", q, rec.Code)
		}
	}
}
