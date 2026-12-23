package otlpingest

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/telemetry"
)

func callSpan(from, to, trace, parent string, ms int64, parentStatus, status int) telemetry.CallSpan {
	s := telemetry.CallSpan{TraceID: trace, ParentID: parent, ResourceID: "service:" + to, StatusCode: status,
		ParentStatusCode: parentStatus, ParentEndNs: ms * 1e6}
	if from != "" {
		s.ParentResourceID = "service:" + from
	}
	return s
}

func TestServiceMapBuild(t *testing.T) {
	tests := []struct {
		name      string
		spans     []telemetry.CallSpan
		truncated bool
		want      []MapEdge
	}{
		{"empty", nil, false, []MapEdge{}},
		{"no stored parent and self calls make no edge",
			[]telemetry.CallSpan{callSpan("", "b", "t", "p", 1, 0, 2), callSpan("c", "c", "t", "q", 1, 0, 2)}, false, []MapEdge{}},
		{"repeated parent id counts once, any failure fails it",
			[]telemetry.CallSpan{callSpan("a", "b", "t", "p", 10, 0, 0), callSpan("a", "b", "t", "p", 10, 0, 2), callSpan("a", "b", "u", "p", 30, 0, 1)}, false,
			[]MapEdge{{From: "a", To: "b", Calls: 2, Errors: 1, ErrorShare: 0.5, P50Ms: 10, P95Ms: 30, State: EdgeErrors}}},
		{"caller error counts",
			[]telemetry.CallSpan{callSpan("a", "b", "t", "p", 5, 2, 0)}, false,
			[]MapEdge{{From: "a", To: "b", Calls: 1, Errors: 1, ErrorShare: 1, P50Ms: 5, P95Ms: 5, State: EdgeErrors}}},
		{"clean but truncated is unknown",
			[]telemetry.CallSpan{callSpan("a", "b", "t", "p", 5, 0, 0)}, true,
			[]MapEdge{{From: "a", To: "b", Calls: 1, P50Ms: 5, P95Ms: 5, State: EdgeUnknown}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := BuildServiceMap(tt.spans, tt.truncated); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %+v want %+v", got, tt.want)
			}
		})
	}
}

func TestServiceMapStoredSpansScope(t *testing.T) {
	ctx := context.Background()
	db, err := telemetry.Open(ctx, filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	now := time.Now()
	span := func(id, parent, app string, kind int) telemetry.Span {
		return telemetry.Span{TraceID: "t", SpanID: id, ParentID: parent, ResourceID: "service:" + app, Name: "n", Kind: kind,
			StartNs: now.Add(-time.Minute).UnixNano(), EndNs: now.UnixNano(), Attrs: `{"service.name":"secret"}`}
	}
	if err := db.WriteSpans(ctx, []telemetry.Span{
		span("1", "", "a", 3), span("2", "1", "b", 2),
		span("3", "", "hidden", 3), span("4", "3", "b", 2),
		span("5", "", "a", 1), span("6", "5", "b", 2),
	}); err != nil {
		t.Fatal(err)
	}
	read := func(limit int, apps ...string) ([]MapEdge, bool) {
		ids := make([]string, len(apps))
		for i, a := range apps {
			ids[i] = "service:" + a
		}
		spans, cut, err := db.ListCallSpans(ctx, ids, now.Add(-time.Hour), now, limit)
		if err != nil {
			t.Fatal(err)
		}
		return BuildServiceMap(spans, cut), cut
	}
	edges, cut := read(10, "a", "b")
	if cut || len(edges) != 1 || edges[0].From != "a" || edges[0].To != "b" || edges[0].Calls != 1 {
		t.Fatalf("scoped read: %+v truncated=%v", edges, cut)
	}
	if _, cut := read(3, "a", "b"); cut {
		t.Fatal("a hidden app's spans must not count toward truncation")
	}
	if _, cut := read(2, "a", "b"); !cut {
		t.Fatal("want truncated at the cap")
	}
}

func TestServiceMapEdgePercentiles(t *testing.T) {
	var spans []telemetry.CallSpan
	for i := int64(1); i <= 20; i++ {
		spans = append(spans, callSpan("a", "b", "t"+string(rune('a'+i)), "p", i*10, 0, 0))
	}
	e := BuildServiceMap(spans, false)[0]
	if e.P50Ms != 100 || e.P95Ms != 190 {
		t.Fatalf("p50 %v p95 %v, want 100 and 190", e.P50Ms, e.P95Ms)
	}
}
