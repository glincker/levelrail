package telemetry

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDrainClientReportsRedirectAsFailure(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/ingest", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/login", http.StatusFound)
	})
	mux.HandleFunc("/login", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	srv := httptest.NewServer(mux)
	defer srv.Close()

	base := &http.Client{}
	client := drainClient(base)
	sink := NewHTTPSink(srv.URL+"/ingest", client)
	err := sink.Send(context.Background(), []LogEntry{{Message: "hello", Timestamp: time.Now()}})
	if err == nil {
		t.Fatal("Send reported a redirected POST as delivered")
	}
	if client.Timeout != httpSinkTimeout {
		t.Errorf("Timeout = %v, want %v", client.Timeout, httpSinkTimeout)
	}
	if base.Timeout != 0 || base.CheckRedirect != nil {
		t.Error("drainClient changed the shared client")
	}
}
