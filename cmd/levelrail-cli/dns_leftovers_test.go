package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestRun_DNSLeftoversDeleteNeedsYes(t *testing.T) {
	var calls []dnsCall
	srv := dnsTestServer(t, &calls, `{"zone":"example.com","records":[{"name":"old","fqdn":"old.example.com","type":"A","values":["203.0.113.1"],"reason":"nothing_serves","deletable":true}]}`)
	var stdout, stderr bytes.Buffer
	got := run("levelrail-cli-test", []string{"dns", "leftovers", "delete", "example.com", "--all", "--api-url", srv.URL}, &stdout, &stderr, envMap())
	if got != exitUsage || len(calls) != 1 || calls[0].method != "GET" {
		t.Fatalf("exit %d calls %+v stderr %q", got, calls, stderr.String())
	}
}

func TestRun_DNSLeftoversStopsWhenBackupFails(t *testing.T) {
	posted := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost:
			posted = true
		case strings.HasSuffix(r.URL.Path, "/export"):
			w.WriteHeader(http.StatusBadGateway)
		default:
			_, _ = io.WriteString(w, `{"zone":"example.com","records":[{"name":"old","fqdn":"old.example.com","type":"A","values":["203.0.113.1"],"deletable":true}]}`)
		}
	}))
	defer srv.Close()
	var stdout, stderr bytes.Buffer
	backup := filepath.Join(t.TempDir(), "z.json")
	got := run("levelrail-cli-test", []string{"dns", "leftovers", "delete", "example.com", "--all", "--yes", "--backup", backup, "--api-url", srv.URL}, &stdout, &stderr, envMap())
	if got == exitOK || posted {
		t.Fatalf("exit %d posted %v stderr %q", got, posted, stderr.String())
	}
}

func TestRun_DNSLeftoversUsesEachZoneProvider(t *testing.T) {
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/zones") {
			_, _ = io.WriteString(w, `{"zones":[{"name":"a.test","provider":"cloudflare"},{"name":"b.test","provider":"route53"}]}`)
			return
		}
		queries = append(queries, r.URL.RawQuery)
		_, _ = io.WriteString(w, `{}`)
	}))
	defer srv.Close()
	var stdout, stderr bytes.Buffer
	if got := run("levelrail-cli-test", []string{"dns", "leftovers", "--api-url", srv.URL}, &stdout, &stderr, envMap()); got != exitOK {
		t.Fatalf("exit %d stderr %q", got, stderr.String())
	}
	if len(queries) != 2 || queries[0] != "provider=cloudflare" || queries[1] != "provider=route53" {
		t.Fatalf("queries = %v", queries)
	}
}
