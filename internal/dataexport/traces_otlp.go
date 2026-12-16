package dataexport

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/telemetry"
)

// OTLPTracesURL appends the standard traces path when the endpoint has none.
func OTLPTracesURL(endpoint string) string {
	// ref: 5c9b36f4f569
	trimmed := strings.TrimRight(endpoint, "/")
	idx := strings.Index(trimmed, "://")
	if idx >= 0 && !strings.Contains(trimmed[idx+3:], "/") {
		return trimmed + "/v1/traces"
	}
	return endpoint
}

type otlpSpanStatus struct {
	Code    int    `json:"code"`
	Message string `json:"message,omitempty"`
}

type otlpSpan struct {
	TraceID           string         `json:"traceId"`
	SpanID            string         `json:"spanId"`
	ParentSpanID      string         `json:"parentSpanId,omitempty"`
	Name              string         `json:"name"`
	Kind              int            `json:"kind"`
	StartTimeUnixNano string         `json:"startTimeUnixNano"`
	EndTimeUnixNano   string         `json:"endTimeUnixNano"`
	Attributes        []otlpKV       `json:"attributes,omitempty"`
	Status            otlpSpanStatus `json:"status"`
}

type otlpScopeSpans struct {
	Scope map[string]string `json:"scope"`
	Spans []otlpSpan        `json:"spans"`
}

type otlpResourceSpans struct {
	Resource   map[string][]otlpKV `json:"resource"`
	ScopeSpans []otlpScopeSpans    `json:"scopeSpans"`
}

// spanSize approximates the encoded size for the byte cap on a batch.
func spanSize(s telemetry.Span) int { return len(s.Name) + len(s.Attrs) + len(s.StatusMessage) + 160 }

// otlpTraceSender posts OTLP/HTTP JSON ExportTraceServiceRequest bodies. The
// stored resource id (service:<app>) becomes service.name so the backend
// groups spans the same way the dashboard does.
type otlpTraceSender struct {
	url     string
	client  *http.Client
	headers map[string]string
	static  map[string]string
	scope   string
}

func spanService(resourceID string) string {
	_, name, ok := strings.Cut(resourceID, ":")
	if !ok {
		return resourceID
	}
	return name
}

func (s *otlpTraceSender) payload(spans []telemetry.Span) ([]byte, error) {
	groups := map[string]*otlpScopeSpans{}
	var order []string
	for _, sp := range spans {
		svc := spanService(sp.ResourceID)
		g, ok := groups[svc]
		if !ok {
			g = &otlpScopeSpans{Scope: map[string]string{"name": s.scope}}
			groups[svc] = g
			order = append(order, svc)
		}
		o := otlpSpan{
			TraceID: sp.TraceID, SpanID: sp.SpanID, ParentSpanID: sp.ParentID, Name: sp.Name, Kind: sp.Kind,
			StartTimeUnixNano: strconv.FormatInt(sp.StartNs, 10), EndTimeUnixNano: strconv.FormatInt(sp.EndNs, 10),
			Status: otlpSpanStatus{Code: sp.StatusCode, Message: sp.StatusMessage},
		}
		o.Attributes = spanAttributes(sp.Attrs)
		g.Spans = append(g.Spans, o)
	}
	staticKeys := make([]string, 0, len(s.static))
	for k := range s.static {
		staticKeys = append(staticKeys, k)
	}
	sort.Strings(staticKeys)
	out := make([]otlpResourceSpans, 0, len(order))
	for _, svc := range order {
		attrs := []otlpKV{{Key: "service.name", Value: otlpValue{svc}}}
		for _, k := range staticKeys {
			attrs = append(attrs, otlpKV{Key: k, Value: otlpValue{s.static[k]}})
		}
		out = append(out, otlpResourceSpans{
			Resource:   map[string][]otlpKV{"attributes": attrs},
			ScopeSpans: []otlpScopeSpans{*groups[svc]},
		})
	}
	return json.Marshal(map[string]any{"resourceSpans": out})
}

// spanAttributes flattens the stored JSON attribute map into string pairs;
// service.name is carried on the resource instead.
func spanAttributes(raw string) []otlpKV {
	if raw == "" {
		return nil
	}
	var m map[string]any
	if json.Unmarshal([]byte(raw), &m) != nil {
		return nil
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		if k != "service.name" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	out := make([]otlpKV, 0, len(keys))
	for _, k := range keys {
		v, ok := m[k].(string)
		if !ok {
			v = fmt.Sprint(m[k])
		}
		out = append(out, otlpKV{Key: k, Value: otlpValue{v}})
	}
	return out
}

func (s *otlpTraceSender) send(ctx context.Context, spans []telemetry.Span) error {
	body, err := s.payload(spans)
	if err != nil {
		return permanent(fmt.Errorf("encode otlp traces payload: %w", err))
	}
	return postBody(ctx, s.client, s.url, "application/json", s.headers, body, "otlp traces")
}
