package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAppsAlertsCreateFrom_CopiesRuleNotWebhook(t *testing.T) {
	var posted map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`[{"id":"r1","name":"cpu","kind":"threshold","metric":"cpu_percent","comparator":">","threshold":80,"severity":"critical","labels":{"team":"a","disabled_reason":"x"},"notify_url":"https://hooks.example/secret","enabled":false,"own_enabled":true}]`))
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&posted); err != nil {
			t.Errorf("decode: %v", err)
		}
		_, _ = w.Write([]byte(`{"id":"r2","name":"cpu (copy)","kind":"threshold"}`))
	}))
	defer srv.Close()

	_, stderr := runCLIExpectOK(t, []string{"apps", "alerts", "create", "web", "--from", "cpu", "--threshold", "90", "--api-url", srv.URL, "--token", "t"})

	want := map[string]any{"name": "cpu (copy)", "metric": "cpu_percent", "threshold": float64(90), "severity": "critical", "enabled": true, "notify_url": nil}
	for k, v := range want {
		if posted[k] != v {
			t.Errorf("%s = %v, want %v", k, posted[k], v)
		}
	}
	if labels, _ := posted["labels"].(map[string]any); len(labels) != 1 || labels["team"] != "a" {
		t.Errorf("labels = %v", posted["labels"])
	}
	if !strings.Contains(stderr, "not copied") {
		t.Errorf("stderr = %q, want a webhook warning", stderr)
	}
}
