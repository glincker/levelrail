package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestBatch78PrintersShowReturnedFields(t *testing.T) {
	at := time.Date(2026, 3, 4, 5, 6, 0, 0, time.UTC)
	no := false
	cases := []struct {
		name  string
		print func(*bytes.Buffer)
		want  []string
	}{
		{"paused sleep schedule", func(b *bytes.Buffer) { printSleepSchedule(b, apiclient.SleepSchedule{}) }, []string{"paused"}},
		{"active sleep schedule", func(b *bytes.Buffer) {
			printSleepSchedule(b, apiclient.SleepSchedule{Enabled: true, NextSleep: "s-next", NextWake: "w-next"})
		}, []string{"next sleep s-next, next wake w-next"}},
		{"failed renewal", func(b *bytes.Buffer) {
			printCertificatesTable(b, []certificateResource{{Domain: "a.test", LastRenewal: &apiclient.CertRenewal{At: at, Result: "failed", Error: "rate limited"}}})
		}, []string{"renewal failed", "rate limited"}},
		{"builder failures", func(b *bytes.Buffer) {
			renderBuildersTable(b, []apiclient.BuilderResource{{Name: "b1", RecentFailed: 7}})
		}, []string{"FAILED", "7"}},
		{"registry refresh times", func(b *bytes.Buffer) {
			printRegistryCredentialHuman(b, registryCredentialResource{LastRefreshedAt: &at, NextRefreshAt: &at})
		}, []string{"last refresh:   2026-03-04T05:06:00Z", "next refresh:   2026-03-04T05:06:00Z"}},
		{"attention send error", func(b *bytes.Buffer) {
			printAttentionHistory(b, []apiclient.AttentionHistoryEntry{{SendError: "smtp refused"}})
		}, []string{"smtp refused"}},
		{"watch next check", func(b *bytes.Buffer) {
			printDomainWatches(b, []apiclient.DomainWatch{{Domain: "a.test", NextCheck: at}})
		}, []string{"NEXT", "2026-03-04T05:06:00Z"}},
		{"rule never evaluated", func(b *bytes.Buffer) {
			printAlertRulesTable(b, "cli", "web", []alertRuleResource{{ID: "r1"}})
		}, []string{"EVALUATED", "never"}},
		{"failed provider test", func(b *bytes.Buffer) {
			printNodeProvidersTable(b, []nodeProviderResource{{Provider: "p1", LastTestedAt: &at, LastTestOK: &no, LastTestDetail: "bad token"}})
		}, []string{"05:06 failed", "connection test failed: bad token"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var b bytes.Buffer
			tc.print(&b)
			for _, w := range tc.want {
				if !strings.Contains(b.String(), w) {
					t.Errorf("output = %q, want %q", b.String(), w)
				}
			}
		})
	}
}

func TestBatch78RegistryRefreshTimesOmittedWhenUnset(t *testing.T) {
	var b bytes.Buffer
	printRegistryCredentialHuman(&b, registryCredentialResource{})
	if strings.Contains(b.String(), "refresh:") {
		t.Errorf("output = %q, want no refresh lines", b.String())
	}
}

func TestBatch78VolumeBackupScheduleShow(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"service_name":"web","volume_name":"data","continuous":true,"continuous_last_error":"disk full"}`))
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"app-volume-backups", "schedule", "show", "web", "data", "--api-url", srv.URL})
	if !strings.Contains(stdout, "last copy error: disk full") {
		t.Errorf("stdout = %q, want the copy error", stdout)
	}
}

func TestBatch78EventDeliveriesShowNextRetry(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"id":"d1","state":"pending","next_attempt_at":"retry-at"},{"id":"d2","state":"dead","next_attempt_at":"stale-at"}]`))
	}))
	defer srv.Close()

	stdout, _ := runCLIExpectOK(t, []string{"event-webhooks", "deliveries", "wh1", "--api-url", srv.URL})
	if !strings.Contains(stdout, "retry-at") || strings.Contains(stdout, "stale-at") {
		t.Errorf("stdout = %q, want only the pending retry time", stdout)
	}
}
