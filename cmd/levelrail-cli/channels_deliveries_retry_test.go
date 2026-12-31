package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestChannelsDeliveriesRetry(t *testing.T) {
	var hit string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hit = r.Method + " " + r.URL.Path
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	var stdout, stderr bytes.Buffer
	if code := run("levelrail-cli-test", []string{"channels", "deliveries", "retry", "ch1", "d1", "--api-url", srv.URL}, &stdout, &stderr, envMap()); code != exitOK {
		t.Fatalf("code %d, stderr %s", code, stderr.String())
	}
	if want := "POST /api/v1/notification-channels/ch1/deliveries/d1/retry"; hit != want {
		t.Errorf("hit %q, want %q", hit, want)
	}
	if !strings.Contains(stdout.String(), "d1 sent again") {
		t.Errorf("stdout = %s", stdout.String())
	}
}

func TestChannelsDeliveriesRetryFailed_ReportsFailuresOldestFirst(t *testing.T) {
	var hits []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"id":"d3","success":false},{"id":"ok","success":true},{"id":"held","trigger":"alert-held"},{"id":"d1","success":false}]`))
			return
		}
		hits = append(hits, r.URL.Path)
		if strings.Contains(r.URL.Path, "/d3/") {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	var stdout, stderr bytes.Buffer
	code := run("levelrail-cli-test", []string{"channels", "deliveries", "retry", "ch1", "--failed", "--api-url", srv.URL}, &stdout, &stderr, envMap())
	if code != exitCheckFailed || !strings.Contains(stdout.String(), "1 sent again, 1 failed again") {
		t.Fatalf("code %d, stdout %s, stderr %s", code, stdout.String(), stderr.String())
	}
	if len(hits) != 2 || !strings.Contains(hits[0], "/d1/") {
		t.Errorf("hits = %v", hits)
	}
}

func TestChannelsDeliveriesRetryFailed_SkipsRecoveredAndSendsEachEventOnce(t *testing.T) {
	var hits []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"id":"r2","success":false,"retry_of":"open"},{"id":"r1","success":true,"retry_of":"recovered"},{"id":"open","success":false},{"id":"recovered","success":false}]`))
			return
		}
		hits = append(hits, r.URL.Path)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	var stdout, stderr bytes.Buffer
	code := run("levelrail-cli-test", []string{"channels", "deliveries", "retry", "ch1", "--failed", "--api-url", srv.URL}, &stdout, &stderr, envMap())
	if code != exitOK || !strings.Contains(stdout.String(), "1 sent again, 0 failed again") {
		t.Fatalf("code %d, stdout %s, stderr %s", code, stdout.String(), stderr.String())
	}
	if len(hits) != 1 || !strings.Contains(hits[0], "/open/") {
		t.Errorf("hits = %v", hits)
	}
}

func TestDeliveredByRetrySupersedesTheOriginalFailure(t *testing.T) {
	rows := []notificationDeliveryResource{{ID: "d2", Success: true, RetryOf: "d1"}, {ID: "d1"}}
	if !deliveredByRetry(rows)[deliveryEvent(rows[1])] {
		t.Fatal("delivered retry did not supersede the failed send")
	}
}
