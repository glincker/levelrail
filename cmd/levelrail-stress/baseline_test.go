package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestReadDBCountersAndDelta(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"db":{"wait_count":9,"wait_ms":30.5,"read_pool_enabled":true,"read_wait_count":4,"read_wait_ms":6}}`))
	}))
	defer srv.Close()
	after, err := readDBCounters(context.Background(), srv.Client(), srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	got := queueDelta(dbCounters{WaitCount: 2, WaitMS: 10, ReadWaitCount: 1, ReadWaitMS: 2}, after)
	want := DBQueue{WriteWaits: 7, WriteWaitMs: 20.5, ReadPoolEnabled: true, ReadWaits: 3, ReadWaitMs: 4}
	if *got != want {
		t.Fatalf("delta = %+v, want %+v", *got, want)
	}
}

func TestReadDBCountersWithoutMetrics(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	if _, err := readDBCounters(context.Background(), srv.Client(), srv.URL); err == nil {
		t.Fatal("want error when the response has no db metrics")
	}
}

func TestCaptureCPUProfile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(r.URL.Query().Get("seconds"))
		_, _ = fmt.Fprintf(w, "seconds=%d", n)
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "cpu.pprof")
	if err := captureCPUProfile(context.Background(), srv.URL, path, cpuProfileSeconds(30*time.Second)); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path) //nolint:gosec // test temp path
	if err != nil || string(data) != "seconds=28" {
		t.Fatalf("profile = %q, %v", data, err)
	}
}
