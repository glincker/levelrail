package dataexport

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/store/storetest"
	"github.com/glincker/levelrail/internal/telemetry"
)

func TestOTLPTracesURL(t *testing.T) {
	if got := OTLPTracesURL("https://api.honeycomb.io/"); got != "https://api.honeycomb.io/v1/traces" {
		t.Fatalf("got %q", got)
	}
	if got := OTLPTracesURL("https://x.example/otlp/v1/traces"); got != "https://x.example/otlp/v1/traces" {
		t.Fatalf("got %q", got)
	}
}

// TestTraceExportDeliversSpansWithHeadersAndHidesThem covers the whole path:
// published spans reach an OTLP server with the configured header, the test
// endpoint sends one span, and the header value never leaves through Get.
func TestTraceExportDeliversSpansWithHeadersAndHidesThem(t *testing.T) {
	db := storetest.Open(t)
	srv := &sink{}
	ts := httptest.NewServer(srv)
	defer ts.Close()
	t.Setenv(AllowPrivateEnv, "true")
	feed := telemetry.NewSpanBroadcaster()
	svc := NewService(Deps{Store: db, Secrets: &memSecrets{}, Spans: feed, Config: fastConfig(), Brand: "plat"})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	const secret = "trace-secret-value"
	d, err := svc.Create(ctx, Input{
		Name: "tempo", Kind: store.ExportKindTracesOTLP, Endpoint: ts.URL, Enabled: true,
		Headers: map[string]string{"x-honeycomb-team": secret},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	got, _ := svc.Get(ctx, d.ID)
	raw, _ := json.Marshal(got)
	if strings.Contains(string(raw), secret) || len(got.Options.HeaderNames) != 1 {
		t.Fatalf("destination exposes header values: %s", raw)
	}

	if err := svc.Test(ctx, d.ID); err != nil {
		t.Fatalf("Test: %v", err)
	}
	go svc.Run(ctx)
	waitFor(t, "worker subscribed", func() bool {
		feed.Publish([]telemetry.Span{
			{TraceID: "0af7651916cd43dd8448eb211c80319c", SpanID: "b7ad6b7169203331", ResourceID: "service:web", Name: "GET /", Kind: 2, StartNs: 1, EndNs: 2, StatusCode: 1, Attrs: `{"http.method":"GET","service.name":"web"}`},
			{TraceID: "0af7651916cd43dd8448eb211c80319c", SpanID: "b7ad6b7169203332", ParentID: "b7ad6b7169203331", ResourceID: "service:web", Name: "db", StartNs: 1, EndNs: 2},
		})
		return strings.Contains(strings.Join(srv.lines(), ""), "GET /")
	})

	srv.mu.Lock()
	defer srv.mu.Unlock()
	for _, h := range srv.heads {
		if h.Get("X-Honeycomb-Team") != secret {
			t.Fatalf("header missing on request: %v", h)
		}
	}
	var doc struct {
		ResourceSpans []struct {
			Resource struct {
				Attributes []struct{ Key string } `json:"attributes"`
			} `json:"resource"`
			ScopeSpans []struct {
				Spans []struct {
					Name         string `json:"name"`
					ParentSpanID string `json:"parentSpanId"`
				} `json:"spans"`
			} `json:"scopeSpans"`
		} `json:"resourceSpans"`
	}
	var web string
	for _, b := range srv.bodies {
		if strings.Contains(b, "GET /") {
			web = b
			break
		}
	}
	if err := json.Unmarshal([]byte(web), &doc); err != nil || len(doc.ResourceSpans) == 0 {
		t.Fatalf("bad payload %q: %v", web, err)
	}
	if n := len(doc.ResourceSpans[0].ScopeSpans[0].Spans); n < 2 {
		t.Fatalf("want both spans in one resource batch, got %d", n)
	}
}
