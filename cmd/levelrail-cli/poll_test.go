package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func droppedRead() error {
	return &url.Error{Op: "Get", URL: "http://x", Err: errors.New("connection reset")}
}

func TestPollUntil_RidesOutTwoDroppedReads(t *testing.T) {
	reads := 0
	got, err := pollUntil(context.Background(), time.Second, time.Millisecond, 0,
		func(context.Context) (int, error) {
			reads++
			switch reads {
			case 1:
				return 0, droppedRead()
			case 2:
				return 0, &apiclient.APIError{StatusCode: http.StatusBadGateway}
			}
			return 1, nil
		},
		func(v int) bool { return v == 1 })
	if err != nil || got != 1 {
		t.Fatalf("got %d, %v", got, err)
	}
}

func TestPollUntil_StopsOnRefusalAndAfterGrace(t *testing.T) {
	refused := &apiclient.APIError{StatusCode: http.StatusNotFound, Message: "gone"}
	never := func(int) bool { return false }
	_, err := pollUntil(context.Background(), time.Second, time.Millisecond, 0,
		func(context.Context) (int, error) { return 0, refused }, never)
	if !errors.Is(err, refused) {
		t.Fatalf("refusal: %v", err)
	}

	t.Setenv(envPollErrorGrace, "5ms")
	_, err = pollUntil(context.Background(), time.Second, time.Millisecond, 0,
		func(context.Context) (int, error) { return 0, droppedRead() }, never)
	msg := withResume(err, "cli apps wait web")
	if msg == nil || !strings.Contains(msg.Error(), "may still be running") || !strings.Contains(msg.Error(), "cli apps wait web") {
		t.Fatalf("lost contact: %v", msg)
	}
}

type flakyFetcher struct {
	deployAttemptFetcher
	drops int
}

func (f *flakyFetcher) ListDeployAttemptsPage(ctx context.Context, name string, filter apiclient.DeployAttemptFilter) ([]deployAttemptResource, string, error) {
	if f.drops > 0 {
		f.drops--
		return nil, "", droppedRead()
	}
	return f.deployAttemptFetcher.ListDeployAttemptsPage(ctx, name, filter)
}

func TestWaitForRollout_RidesOutTwoDroppedReads(t *testing.T) {
	fake := &flakyFetcher{deployAttemptFetcher: &fakeDeployAttemptFetcher{err: errors.New("reached the server")}, drops: 2}
	_, err := waitForRollout(context.Background(), fake, rolloutWaitConfig{Name: "web", PollInterval: time.Millisecond})
	if err == nil || !strings.Contains(err.Error(), "reached the server") {
		t.Fatalf("err = %v, want the read after two drops", err)
	}
}

func TestWaitForOperation_RidesOutTwoDroppedReads(t *testing.T) {
	reads := 0
	got, code, err := waitForOperation(context.Background(), time.Second, time.Millisecond, "running",
		func(v string) string { return v },
		func(context.Context) (string, bool, error) {
			if reads++; reads <= 2 {
				return "", false, droppedRead()
			}
			return "succeeded", true, nil
		})
	if err != nil || code != exitOK || got != "succeeded" {
		t.Fatalf("got %q, %d, %v", got, code, err)
	}
}

func TestWaitForCert_RidesOutTwoDroppedReads(t *testing.T) {
	old := certWaitPoll
	certWaitPoll = time.Millisecond
	t.Cleanup(func() { certWaitPoll = old })
	reads := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if reads++; reads <= 2 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(`{"state":"issued"}`))
	}))
	defer srv.Close()
	st, err := waitForCert(context.Background(), apiclient.NewClient(srv.URL, "t"), "a.example.com",
		apiclient.DomainCertStatus{State: certPending}, time.Minute)
	if err != nil || st.State != "issued" {
		t.Fatalf("state %q, %v", st.State, err)
	}
}
