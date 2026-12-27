package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestGrafanaBundle(t *testing.T) {
	files, err := grafanaBundle("https://panel.example.com/")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(files["levelrail-datasources.yaml"], `"https://panel.example.com/api/v1/loki"`) {
		t.Errorf("loki url: %s", files["levelrail-datasources.yaml"])
	}
	if !json.Valid([]byte(files["levelrail-dashboard.json"])) {
		t.Error("dashboard is not JSON")
	}
	if _, err := grafanaBundle("panel"); err == nil {
		t.Error("a bare name must be refused")
	}
}
