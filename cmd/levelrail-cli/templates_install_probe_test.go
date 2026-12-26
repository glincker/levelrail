package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestProbeInstallURLs(t *testing.T) {
	var hits atomic.Int32
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if hits.Add(1) < 3 {
			w.WriteHeader(http.StatusBadGateway)
		}
	}))
	defer slow.Close()
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer down.Close()
	urls := []installURL{{App: "web", URL: slow.URL}, {App: "api", URL: down.URL}}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	probeInstallURLs(ctx, urls, time.Millisecond, time.Second)
	if !urls[0].Answering || urls[1].Answering {
		t.Fatalf("urls = %+v", urls)
	}
	var out strings.Builder
	printInstallURLs(&out, "lr", urls)
	for _, want := range []string{slow.URL + ": answering", "not yet, check: lr apps logs api"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
}

func TestInstallURLsSkipsServicesThatAreNotRunning(t *testing.T) {
	got := installURLs(
		[]apiclient.AppResource{{Name: "a", Domains: []string{"a.example.com"}}, {Name: "b", Domains: []string{"b.example.com"}}},
		[]appWaitResult{{App: "a", State: waitStateRunning}, {App: "b", State: waitStateFailed}},
	)
	if len(got) != 1 || got[0].URL != "https://a.example.com" {
		t.Fatalf("urls = %+v", got)
	}
}
