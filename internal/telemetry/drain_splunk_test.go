package telemetry

import (
	"bufio"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSplunkSink_Send(t *testing.T) {
	var gotPath, gotAuth string
	var events []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotAuth = r.URL.Path, r.Header.Get("Authorization")
		sc := bufio.NewScanner(r.Body)
		for sc.Scan() {
			var ev map[string]any
			if err := json.Unmarshal(sc.Bytes(), &ev); err != nil {
				t.Errorf("bad event line: %v", err)
			}
			events = append(events, ev)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	sink := NewSplunkSink(srv.URL, "tok-1", "main", srv.Client())
	err := sink.Send(t.Context(), []LogEntry{
		{ResourceID: "service:web", Stream: "stdout", Message: "hello", Timestamp: time.Unix(10, 0)},
		{ResourceID: "service:web", Stream: "stderr", Message: "{}", FieldsJSON: `{"a":1}`, Timestamp: time.Unix(11, 0)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/services/collector/event" || gotAuth != "Splunk tok-1" {
		t.Fatalf("path=%q auth=%q", gotPath, gotAuth)
	}
	if len(events) != 2 || events[0]["index"] != "main" || events[0]["source"] != "service:web" {
		t.Fatalf("events = %+v", events)
	}
	if ev, _ := events[1]["event"].(map[string]any); ev["fields"] == nil || ev["stream"] != "stderr" {
		t.Fatalf("event = %+v", events[1]["event"])
	}
}

func TestSplunkSink_RejectedStatusIsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()
	sink := NewSplunkSink(srv.URL, "bad", "", srv.Client())
	if err := sink.Send(t.Context(), []LogEntry{{Message: "x"}}); err == nil {
		t.Fatal("want error on 403")
	}
}

func TestBuildDrainSink_SplunkNeedsTokenAndTarget(t *testing.T) {
	if _, err := buildDrainSink(DrainConfig{Type: DrainSinkSplunk, Target: "https://h:8088"}, nil, "p"); err == nil {
		t.Fatal("want error without token")
	}
	s, err := buildDrainSink(DrainConfig{Type: DrainSinkSplunk, Target: "https://h:8088", Token: "t"}, nil, "p")
	if err != nil {
		t.Fatal(err)
	}
	if got := s.(*SplunkSink).URL; got != "https://h:8088/services/collector/event" {
		t.Fatalf("url = %q", got)
	}
}
