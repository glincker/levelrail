package levelrail

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func deployServer(t *testing.T, outcome string) *Client {
	t.Helper()
	var polls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/logs") {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w, ": connected\n\ndata: {\"line\":\"building\",\"stream\":\"stdout\"}\n\n")
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return
		}
		got := outcome
		if polls.Add(1) < 2 {
			got = OutcomeInProgress
		}
		_, _ = fmt.Fprintf(w, `{"id":"d1","outcome":%q,"failure":{"code":"x","cause":"boom"}}`, got)
	}))
	t.Cleanup(srv.Close)
	return New(srv.URL, "tok")
}

func TestDeployWait(t *testing.T) {
	fast := WaitOptions{Interval: time.Millisecond, Timeout: 5 * time.Second}
	if d, err := deployServer(t, OutcomeHealthy).WaitForDeploy(context.Background(), "web", "", fast); err != nil || d.ID != "d1" {
		t.Fatalf("healthy: %+v %v", d, err)
	}
	var de *DeployError
	_, err := deployServer(t, "failed").WaitForDeploy(context.Background(), "web", "", fast)
	if !errors.As(err, &de) || de.Reason() != "boom" {
		t.Fatalf("failed: %v", err)
	}
	var te *DeployTimeoutError
	_, err = deployServer(t, OutcomeInProgress).WaitForDeploy(context.Background(), "web", "", WaitOptions{Interval: time.Millisecond, Timeout: 30 * time.Millisecond})
	if !errors.As(err, &te) {
		t.Fatalf("timeout: %v", err)
	}
}

func TestDeployFollowLog(t *testing.T) {
	var lines []string
	for l, err := range deployServer(t, OutcomeHealthy).FollowDeployLog(context.Background(), "web", "", FollowOptions{Interval: 5 * time.Millisecond, Quiet: 20 * time.Millisecond}) {
		if err != nil {
			t.Fatal(err)
		}
		lines = append(lines, l.Line)
	}
	if len(lines) != 1 || lines[0] != "building" {
		t.Fatalf("lines = %v", lines)
	}
}

func TestDeployWaitAndFollowRideOutBlips(t *testing.T) {
	var polls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/logs") {
			w.Header().Set("Content-Type", "text/event-stream")
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return
		}
		switch polls.Add(1) {
		case 1:
			_, _ = fmt.Fprint(w, `{"id":"d1","outcome":"in_progress"}`)
		case 2:
			w.WriteHeader(http.StatusBadGateway)
		default:
			_, _ = fmt.Fprint(w, `{"id":"d1","outcome":"healthy"}`)
		}
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL, "tok", WithMaxRetries(0))

	d, err := c.WaitForDeploy(context.Background(), "web", "", WaitOptions{Interval: time.Millisecond, Timeout: 5 * time.Second})
	if err != nil || d.Outcome != OutcomeHealthy {
		t.Fatalf("wait: %+v %v", d, err)
	}
	polls.Store(0)
	for _, err := range c.FollowDeployLog(context.Background(), "web", "", FollowOptions{Interval: time.Millisecond, Quiet: 10 * time.Millisecond}) {
		if err != nil {
			t.Fatalf("follow: %v", err)
		}
	}
}
