package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDomainsPublishWithoutAppMeansProxiedDomain(t *testing.T) {
	var owners []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			AppID string `json:"app_id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		owners = append(owners, body.AppID)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"app_id":"`+body.AppID+`","service":"https://localhost:443","dry_run":true,"changes":[]}`)
	}))
	defer srv.Close()

	out, _ := runCLIExpectOK(t, []string{"domains", "publish", "nas.example.com", "--dry-run", "--api-url", srv.URL})
	if !strings.Contains(out, "-> proxied domain") {
		t.Errorf("stdout = %q", out)
	}
	runCLIExpectOK(t, []string{"domains", "unpublish", "nas.example.com", "--dry-run", "--api-url", srv.URL})
	runCLIExpectOK(t, []string{"domains", "publish", "docs.example.com", "--app", "docs", "--dry-run", "--api-url", srv.URL})
	if got := strings.Join(owners, " "); got != "_standalone _standalone docs" {
		t.Errorf("owners sent = %q", got)
	}
}

func TestDomainsPublishSendsThePlanHash(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			DryRun   bool   `json:"dry_run"`
			PlanHash string `json:"plan_hash"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		got = append(got, fmt.Sprintf("%t:%s", body.DryRun, body.PlanHash))
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"app_id":"_standalone","hostname":"nas.example.com","service":"https://localhost:443","target":"127.0.0.1:3000","plan_hash":"h1","check_result":"ok","changes":[]}`)
	}))
	defer srv.Close()

	out, _ := runCLIExpectOK(t, []string{"domains", "publish", "nas.example.com", "--otp", "123456", "--api-url", srv.URL})
	if strings.Join(got, " ") != "true: false:h1" {
		t.Errorf("requests = %q, want a dry run and then its hash", got)
	}
	if !strings.Contains(out, "target: 127.0.0.1:3000") {
		t.Errorf("stdout = %q", out)
	}
}
