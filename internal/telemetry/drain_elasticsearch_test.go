package telemetry

import (
	"bufio"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestElasticsearchSink_BulkBodyAndAPIKey(t *testing.T) {
	var path, auth, ctype string
	var lines []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, auth, ctype = r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("Content-Type")
		sc := bufio.NewScanner(r.Body)
		for sc.Scan() {
			var m map[string]any
			if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
				t.Errorf("bad ndjson line: %v", err)
			}
			lines = append(lines, m)
		}
		_, _ = w.Write([]byte(`{"errors":false}`))
	}))
	defer srv.Close()

	sink := NewElasticsearchSink(srv.URL, "app-logs-{date}", "", "key-1", 1, time.Millisecond, srv.Client())
	err := sink.Send(t.Context(), []LogEntry{
		{ResourceID: "service:web", Stream: "stdout", Message: "hello", Timestamp: time.Date(2026, 12, 15, 23, 0, 0, 0, time.UTC)},
		{ResourceID: "service:web", Stream: "stderr", Message: "{}", FieldsJSON: `{"a":1}`, Timestamp: time.Date(2026, 12, 16, 0, 0, 1, 0, time.UTC)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if path != "/_bulk" || auth != "ApiKey key-1" || ctype != "application/x-ndjson" {
		t.Fatalf("path=%q auth=%q type=%q", path, auth, ctype)
	}
	if len(lines) != 4 {
		t.Fatalf("lines = %d", len(lines))
	}
	first := lines[0]["create"].(map[string]any)["_index"]
	second := lines[2]["create"].(map[string]any)["_index"]
	if first != "app-logs-2026.12.15" || second != "app-logs-2026.12.16" {
		t.Fatalf("indices = %v, %v", first, second)
	}
	if lines[1]["message"] != "hello" || lines[3]["fields"] == nil {
		t.Fatalf("docs = %+v %+v", lines[1], lines[3])
	}
}

func TestElasticsearchSink_BasicAuth(t *testing.T) {
	var user, pass string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, _ = r.BasicAuth()
		_, _ = w.Write([]byte(`{"errors":false}`))
	}))
	defer srv.Close()
	sink := NewElasticsearchSink(srv.URL, "logs", "elastic", "pw", 1, time.Millisecond, srv.Client())
	if err := sink.Send(t.Context(), []LogEntry{{Message: "x"}}); err != nil {
		t.Fatal(err)
	}
	if user != "elastic" || pass != "pw" {
		t.Fatalf("basic auth = %q/%q", user, pass)
	}
}

func TestElasticsearchSink_RetriesServerErrorsThenSucceeds(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(`{"errors":false}`))
	}))
	defer srv.Close()
	sink := NewElasticsearchSink(srv.URL, "logs", "", "k", 4, time.Millisecond, srv.Client())
	if err := sink.Send(t.Context(), []LogEntry{{Message: "x"}}); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 3 {
		t.Fatalf("calls = %d, want 3", calls.Load())
	}
}

func TestElasticsearchSink_NoRetryOnClientError(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	sink := NewElasticsearchSink(srv.URL, "logs", "", "bad", 4, time.Millisecond, srv.Client())
	if err := sink.Send(t.Context(), []LogEntry{{Message: "x"}}); err == nil {
		t.Fatal("want error on 401")
	}
	if calls.Load() != 1 {
		t.Fatalf("calls = %d, want 1", calls.Load())
	}
}

func TestElasticsearchSink_GivesUpAfterAttempts(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	sink := NewElasticsearchSink(srv.URL, "logs", "", "k", 3, time.Millisecond, srv.Client())
	if err := sink.Send(t.Context(), []LogEntry{{Message: "x"}}); err == nil {
		t.Fatal("want error after attempts")
	}
	if calls.Load() != 3 {
		t.Fatalf("calls = %d, want 3", calls.Load())
	}
}

func TestElasticsearchSink_BulkItemErrorIsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"errors":true,"items":[{"create":{"error":{"type":"mapper_parsing_exception"}}}]}`))
	}))
	defer srv.Close()
	sink := NewElasticsearchSink(srv.URL, "logs", "", "k", 3, time.Millisecond, srv.Client())
	err := sink.Send(t.Context(), []LogEntry{{Message: "x"}})
	if err == nil || !strings.Contains(err.Error(), "mapper_parsing_exception") {
		t.Fatalf("err = %v", err)
	}
}

func TestElasticRetryDelayDoubles(t *testing.T) {
	if ElasticRetryDelay(1, time.Second) != time.Second || ElasticRetryDelay(3, time.Second) != 4*time.Second || ElasticRetryDelay(0, time.Second) != 0 {
		t.Fatal("unexpected backoff")
	}
}

func TestValidElasticIndexAndBulkURL(t *testing.T) {
	for name, want := range map[string]bool{"logs-{date}": true, "Logs": false, "-x": false, "a b": false, "a,b": false, "": false} {
		if got := ValidElasticIndex(name); got != want {
			t.Errorf("ValidElasticIndex(%q) = %v", name, got)
		}
	}
	if ElasticBulkURL("https://h:9200/") != "https://h:9200/_bulk" || ElasticBulkURL("https://h/x/_bulk") != "https://h/x/_bulk" {
		t.Fatal("bulk url")
	}
}

func TestBuildDrainSink_ElasticsearchNeedsCredential(t *testing.T) {
	if _, err := buildDrainSink(DrainConfig{Type: DrainSinkElasticsearch, Target: "https://h:9200"}, nil, "p"); err == nil {
		t.Fatal("want error without credential")
	}
	s, err := buildDrainSink(DrainConfig{Type: DrainSinkElasticsearch, Target: "https://h:9200", Token: "t"}, nil, "Tag")
	if err != nil {
		t.Fatal(err)
	}
	if got := s.(*ElasticsearchSink).Index; got != "tag-logs-{date}" {
		t.Fatalf("default index = %q", got)
	}
}
