package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// grafanaPanels are the dashboard charts, by stored metric name.
var grafanaPanels = []struct{ title, metric, unit string }{
	{"CPU", "cpu_percent", "percent"},
	{"Memory", "memory_usage_bytes", "bytes"},
	{"Network received", "network_rx_bytes", "bytes"},
	{"Network sent", "network_tx_bytes", "bytes"},
	{"Restarts", "container_restart_count", "short"},
}

// grafanaBundle builds the files that connect Grafana to this server. No token is written.
func grafanaBundle(server string) (map[string]string, error) {
	// ref: b6462f86e6e4
	u, err := url.Parse(server)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, newValidationError("server address %q must be an http or https URL", server)
	}
	base := strings.TrimRight(server, "/")
	datasources := fmt.Sprintf(`# Grafana provisioning/datasources. Set LEVELRAIL_TOKEN (read ability) in Grafana's environment.
apiVersion: 1
datasources:
  - name: Levelrail logs
    type: loki
    access: proxy
    url: %q
    basicAuth: true
    basicAuthUser: levelrail
    secureJsonData:
      basicAuthPassword: ${LEVELRAIL_TOKEN}
  - name: Levelrail metrics
    type: prometheus
    access: proxy
    url: http://prometheus:9090
`, base+"/api/v1/loki")
	prometheus := fmt.Sprintf(`# Add to prometheus.yml. Put a token with the read ability in the credentials file.
remote_read:
  - url: %q
    read_recent: true
    authorization:
      credentials_file: /etc/prometheus/levelrail.token
`, base+"/api/v1/prometheus/read")
	panels := make([]map[string]any, 0, len(grafanaPanels))
	for i, p := range grafanaPanels {
		panels = append(panels, map[string]any{
			"id": i + 1, "type": "timeseries", "title": p.title,
			"gridPos":     map[string]int{"h": 8, "w": 12, "x": (i % 2) * 12, "y": (i / 2) * 8},
			"datasource":  "Levelrail metrics",
			"fieldConfig": map[string]any{"defaults": map[string]any{"unit": p.unit}},
			"targets":     []map[string]string{{"refId": "A", "expr": fmt.Sprintf(`levelrail_%s{service="$service"}`, p.metric)}},
		})
	}
	dashboard, err := json.MarshalIndent(map[string]any{
		"title": "Levelrail app", "uid": "levelrail-app", "schemaVersion": 39,
		"time":       map[string]string{"from": "now-6h", "to": "now"},
		"templating": map[string]any{"list": []map[string]any{{"name": "service", "type": "textbox", "label": "App name"}}},
		"panels":     panels,
	}, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode dashboard: %w", err)
	}
	return map[string]string{
		"levelrail-datasources.yaml": datasources,
		"levelrail-prometheus.yml":   prometheus,
		"levelrail-dashboard.json":   string(dashboard) + "\n",
	}, nil
}

func metricsGrafanaCommand() apiCmd {
	var out string
	return apiCmd{
		label: "metrics grafana",
		usage: metricsUsage,
		args:  0,
		setup: func(fs *flag.FlagSet) {
			fs.StringVar(&out, "out", "grafana", "directory to write the files to")
		},
		run: func(_ context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			files, err := grafanaBundle(c.BaseURL())
			if err != nil {
				return nil, nil, err
			}
			if err := os.MkdirAll(out, 0o750); err != nil {
				return nil, nil, fmt.Errorf("create %s: %w", out, err)
			}
			written := make([]string, 0, len(files))
			for _, name := range slices.Sorted(maps.Keys(files)) {
				path := filepath.Join(out, name)
				if err := os.WriteFile(path, []byte(files[name]), 0o600); err != nil {
					return nil, nil, fmt.Errorf("write %s: %w", path, err)
				}
				written = append(written, path)
			}
			return map[string][]string{"files": written}, func(w io.Writer) {
				for _, p := range written {
					_, _ = fmt.Fprintln(w, p)
				}
			}, nil
		},
	}
}
