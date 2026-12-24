package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/staticroutes"
)

type brokenLinkFake struct {
	broken          []string
	files           []string
	rules           []staticroutes.UIRedirect
	gets, puts      int
	changeOnSecond  bool
	putStatus       int
	saveBeforeError bool
}

func (f *brokenLinkFake) rulesBody() apiclient.StaticSiteRules {
	out := apiclient.StaticSiteRules{Published: true, UI: apiclient.StaticSiteRulesBody{Redirects: f.rules}}
	for _, r := range f.rules {
		out.Redirects = append(out.Redirects, apiclient.StaticSiteRuleRow{From: r.From, To: r.To, Status: r.Status, Source: "ui"})
	}
	return out
}

func (f *brokenLinkFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case strings.HasSuffix(r.URL.Path, "/traffic"):
		parts := []string{}
		for _, p := range f.broken {
			b, _ := json.Marshal(p)
			parts = append(parts, `{"label":`+string(b)+`,"count":3}`)
		}
		_, _ = w.Write([]byte(`{"broken_links":[` + strings.Join(parts, ",") + `],"top_pages":[]}`))
	case strings.HasSuffix(r.URL.Path, "/test"):
		var req apiclient.StaticRoutesTestRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		d := staticroutes.Decision{Kind: staticroutes.KindNotFound, Status: 404}
		rel := strings.Trim(req.Path, "/")
		for _, file := range f.files {
			if (file == rel && !strings.HasSuffix(req.Path, "/")) || file == rel+"/index.html" {
				d = staticroutes.Decision{Kind: staticroutes.KindServe, Status: 200, File: file}
			}
		}
		if slices.ContainsFunc(f.rules, func(u staticroutes.UIRedirect) bool { return u.From == req.Path }) {
			d = staticroutes.Decision{Kind: staticroutes.KindRedirect, Status: 302}
		}
		_ = json.NewEncoder(w).Encode(d)
	case r.Method == http.MethodPut:
		f.puts++
		var body apiclient.StaticSiteRulesBody
		_ = json.NewDecoder(r.Body).Decode(&body)
		if f.putStatus == 0 || f.saveBeforeError {
			f.rules = body.Redirects
		}
		if f.putStatus != 0 {
			w.WriteHeader(f.putStatus)
			_, _ = w.Write([]byte(`{"error":"boom"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(f.rulesBody())
	default:
		f.gets++
		if f.changeOnSecond && f.gets == 2 {
			f.rules = append(f.rules, staticroutes.UIRedirect{From: "/other", To: "/x", Status: 301})
		}
		_ = json.NewEncoder(w).Encode(f.rulesBody())
	}
}

func brokenLinkRun(t *testing.T, f *brokenLinkFake, extra ...string) (brokenLinksResult, int) {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	dir := t.TempDir()
	for _, file := range f.files {
		full := filepath.Join(dir, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	args := append([]string{"pages", "broken-links", "docs", "--api-url", srv.URL, "--dir", dir, "--json"}, extra...)
	var out, errBuf bytes.Buffer
	code := run("levelrail-cli-test", args, &out, &errBuf, envMap())
	var res brokenLinksResult
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatalf("stdout is not one JSON document: %v\n%s\n%s", err, out.String(), errBuf.String())
	}
	return res, code
}

func TestPagesBrokenLinks_Suggestions(t *testing.T) {
	tests := []struct {
		name, path, state, target string
		rules                     []staticroutes.UIRedirect
		files                     []string
	}{
		{name: "moved file", path: "/old/setup.html", files: []string{"guides/setup.html"}, state: brokenLinkSuggested, target: "/guides/setup.html"},
		{name: "case only", path: "/Guides/Setup.html", files: []string{"guides/setup.html"}, state: brokenLinkUnusable},
		{name: "trailing slash only", path: "/guides/setup.html/", files: []string{"guides/setup.html"}, state: brokenLinkUnusable},
		{name: "two candidates", path: "/old/setup.html", files: []string{"a/setup.html", "b/setup.html"}, state: brokenLinkAmbiguous},
		{name: "existing rule", path: "/old/setup.html", files: []string{"guides/setup.html"}, rules: []staticroutes.UIRedirect{{From: "/old/*", To: "/x", Status: 301}}, state: brokenLinkCovered},
		{name: "chain", path: "/old/setup.html", files: []string{"guides/setup.html"}, rules: []staticroutes.UIRedirect{{From: "/older", To: "/old/setup.html", Status: 301}}, state: brokenLinkCovered},
		{name: "front page only", path: "/home", files: []string{"index.html"}, state: brokenLinkNoMatch},
		{name: "scanner", path: "/wp-admin/setup.html", files: []string{"guides/setup.html"}, state: brokenLinkNoise},
		{name: "env file", path: "/.env", state: brokenLinkNoise},
		{name: "splat", path: "/*", state: brokenLinkUnusable},
		{name: "other host", path: "//evil.example/setup.html", state: brokenLinkUnusable},
		{name: "terminal escape", path: "/a\x1b[2J/setup.html", files: []string{"guides/setup.html"}, state: brokenLinkUnusable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &brokenLinkFake{broken: []string{tt.path}, files: tt.files, rules: tt.rules}
			res, code := brokenLinkRun(t, f)
			if code != exitOK || len(res.Links) != 1 {
				t.Fatalf("code=%d res=%+v", code, res)
			}
			got := res.Links[0]
			if got.State != tt.state || got.Target != tt.target || strings.Contains(got.Path, "\x1b") {
				t.Errorf("got %+v, want state %s target %q", got, tt.state, tt.target)
			}
			if f.puts != 0 {
				t.Errorf("listing wrote %d times", f.puts)
			}
		})
	}
}

func TestPagesBrokenLinks_Fix(t *testing.T) {
	keep := staticroutes.UIRedirect{From: "/keep", To: "/x", Status: 301}
	fake := func() *brokenLinkFake {
		return &brokenLinkFake{broken: []string{"/old/setup.html"}, files: []string{"guides/setup.html"}, rules: []staticroutes.UIRedirect{keep}}
	}

	f := fake()
	res, code := brokenLinkRun(t, f, "--fix", "--yes")
	want := []staticroutes.UIRedirect{keep, {From: "/old/setup.html", To: "/guides/setup.html", Status: http.StatusFound}}
	if code != exitOK || res.Status != brokenLinksAdded || !slices.Equal(f.rules, want) {
		t.Fatalf("add: code=%d status=%s rules=%+v", code, res.Status, f.rules)
	}
	res, code = brokenLinkRun(t, f, "--fix", "--yes")
	if code != exitOK || res.Status != brokenLinksNothing || f.puts != 1 {
		t.Errorf("second run: code=%d status=%s puts=%d", code, res.Status, f.puts)
	}

	f = fake()
	res, _ = brokenLinkRun(t, f, "--fix", "--permanent", "--dry-run")
	if res.Status != brokenLinksPlanned || f.puts != 0 || len(res.Plan) != 1 || res.Plan[0].Status != http.StatusMovedPermanently {
		t.Errorf("dry run: %+v puts=%d", res, f.puts)
	}

	f = fake()
	f.changeOnSecond = true
	res, code = brokenLinkRun(t, f, "--fix", "--yes")
	if code != exitCheckFailed || res.Status != brokenLinksStopped || f.puts != 0 {
		t.Errorf("changed meanwhile: code=%d status=%s puts=%d", code, res.Status, f.puts)
	}

	f = fake()
	f.putStatus = http.StatusBadGateway
	res, code = brokenLinkRun(t, f, "--fix", "--yes")
	if code != exitAPIError || res.Status != brokenLinksUnclear || f.puts != 1 {
		t.Errorf("5xx not saved: code=%d status=%s puts=%d", code, res.Status, f.puts)
	}

	f = fake()
	f.putStatus, f.saveBeforeError = http.StatusBadGateway, true
	res, code = brokenLinkRun(t, f, "--fix", "--yes")
	if code != exitOK || res.Status != brokenLinksAdded || f.puts != 1 {
		t.Errorf("5xx but saved: code=%d status=%s puts=%d", code, res.Status, f.puts)
	}
}

func TestPagesBrokenLinks_NoTrafficAndNoConfirmation(t *testing.T) {
	f := &brokenLinkFake{}
	res, code := brokenLinkRun(t, f, "--fix", "--yes")
	if code != exitOK || res.Status != brokenLinksNothing || len(res.Links) != 0 || f.puts != 0 {
		t.Errorf("no traffic: code=%d res=%+v", code, res)
	}

	f = &brokenLinkFake{broken: []string{"/old/setup.html"}, files: []string{"guides/setup.html"}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "setup.html"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.files = []string{"setup.html"}
	runCLIExpectValidationError(t, []string{"pages", "broken-links", "docs", "--api-url", srv.URL, "--dir", dir, "--fix"})
	if f.puts != 0 {
		t.Errorf("wrote without confirmation")
	}
}
