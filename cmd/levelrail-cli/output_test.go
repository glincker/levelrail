package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestWriteJSONValue(t *testing.T) {
	var buf bytes.Buffer
	app := appResource{Name: "web", Image: "levelrail/web:1", Port: 3000}
	if err := writeJSONValue(&buf, app); err != nil {
		t.Fatalf("writeJSONValue() error = %v", err)
	}

	var got appResource
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("output is not valid JSON: %v; got: %s", err, buf.String())
	}
	if !reflect.DeepEqual(got, app) {
		t.Errorf("decoded = %+v, want %+v", got, app)
	}
}

func TestWriteJSONError(t *testing.T) {
	var buf bytes.Buffer
	if err := writeJSONError(&buf, errors.New("boom")); err != nil {
		t.Fatalf("writeJSONError() error = %v", err)
	}

	var got map[string]any
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("output is not valid JSON: %v; got: %s", err, buf.String())
	}
	if got["error"] != "boom" {
		t.Errorf("error field = %v, want %q", got["error"], "boom")
	}
}

func TestExitCodeForError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want int
	}{
		{name: "api error", err: &apiError{StatusCode: 400, Message: "bad"}, want: exitAPIError},
		{name: "wrapped api error", err: fmt.Errorf("create app: %w", &apiError{StatusCode: 404, Message: "not found"}), want: exitAPIError},
		{name: "validation error", err: newValidationError("missing --name"), want: exitValidation},
		{name: "wrapped validation error", err: fmt.Errorf("plan: %w", newValidationError("missing --name")), want: exitValidation},
		{name: "network error", err: errors.New("connection refused"), want: exitNetwork},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := exitCodeForError(tt.err); got != tt.want {
				t.Errorf("exitCodeForError(%v) = %d, want %d", tt.err, got, tt.want)
			}
		})
	}
}

func TestPrintAppNetworkHuman(t *testing.T) {
	var buf bytes.Buffer
	printAppNetworkHuman(&buf, networkResource{ContainerPort: 3000, HostPort: 52308, Running: true})
	out := buf.String()
	for _, want := range []string{"container port:  3000", "host port:       52308", "running:         true"} {
		if !strings.Contains(out, want) {
			t.Errorf("running output missing %q; got:\n%s", want, out)
		}
	}

	buf.Reset()
	printAppNetworkHuman(&buf, networkResource{ContainerPort: 3000, FallbackEnabled: true, PublicHost: "203.0.113.5"})
	out = buf.String()
	if !strings.Contains(out, "not running") {
		t.Errorf("stopped output = %q, want it to mention \"not running\"", out)
	}
	if strings.Contains(out, "host port:       0") {
		t.Errorf("stopped output = %q, must not print a zero host port as if it were real", out)
	}
	if strings.Contains(out, "fallback url:") {
		t.Errorf("output = %q, must not print a fallback url line when FallbackURL is empty", out)
	}

	buf.Reset()
	printAppNetworkHuman(&buf, networkResource{ContainerPort: 3000})
	if !strings.Contains(buf.String(), "automatic hostnames are off") {
		t.Errorf("disabled toggle should be explained; got:\n%s", buf.String())
	}
	buf.Reset()
	printAppNetworkHuman(&buf, networkResource{ContainerPort: 3000, FallbackEnabled: true})
	if !strings.Contains(buf.String(), "APP_PUBLIC_HOST") {
		t.Errorf("missing public host should be explained; got:\n%s", buf.String())
	}

	buf.Reset()
	printAppNetworkHuman(&buf, networkResource{ContainerPort: 3000, FallbackURL: "https://web.203-0-113-5.sslip.io"})
	out = buf.String()
	if !strings.Contains(out, "fallback url:    https://web.203-0-113-5.sslip.io") {
		t.Errorf("output missing fallback url line; got:\n%s", out)
	}
}

func TestPrintAppHuman_CommandAndVolumesAndBindMounts(t *testing.T) {
	var buf bytes.Buffer
	printAppHuman(&buf, appResource{
		Name:       "web",
		Image:      "levelrail/web:1",
		Port:       3000,
		Command:    []string{"node", "server.js"},
		Volumes:    []appVolumeResource{{Name: "data", ContainerPath: "/var/lib/data"}},
		BindMounts: []appBindMountResource{{HostPath: "/srv/web/uploads", ContainerPath: "/uploads", ReadOnly: true}},
	})
	out := buf.String()
	for _, want := range []string{
		"command:  [node server.js]",
		"volume:   data -> /var/lib/data",
		"bind mount: /srv/web/uploads -> /uploads (read-only)",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q; got:\n%s", want, out)
		}
	}
}

func TestPrintAppsTable(t *testing.T) {
	var buf bytes.Buffer
	printAppsTable(&buf, nil)
	if !strings.Contains(buf.String(), "no apps") {
		t.Errorf("empty list output = %q, want it to mention \"no apps\"", buf.String())
	}

	buf.Reset()
	printAppsTable(&buf, []appResource{
		{Name: "web", Image: "levelrail/web:1", Port: 3000},
		{Name: "worker", Image: "levelrail/worker:1", Port: 4000, NodeID: "node-1", Status: &appStatusSummary{Label: "Not deployed", Variant: "muted"}},
	})
	out := buf.String()
	for _, want := range []string{"NAME", "STATUS", "Not deployed", "web", "levelrail/web:1", "3000", "(local)", "worker", "node-1"} {
		if !strings.Contains(out, want) {
			t.Errorf("table output missing %q; got:\n%s", want, out)
		}
	}
}

func TestFormatSecretAge(t *testing.T) {
	tests := []struct {
		name string
		iso  string
		want string
	}{
		{"empty", "", "-"},
		{"unparseable", "not-a-timestamp", "-"},
		{"just now", time.Now().Add(-30 * time.Second).Format(time.RFC3339), "just now"},
		{"minutes", time.Now().Add(-5 * time.Minute).Format(time.RFC3339), "5 minutes ago"},
		{"one minute", time.Now().Add(-1 * time.Minute).Format(time.RFC3339), "1 minute ago"},
		{"hours", time.Now().Add(-3 * time.Hour).Format(time.RFC3339), "3 hours ago"},
		{"days", time.Now().Add(-5 * 24 * time.Hour).Format(time.RFC3339), "5 days ago"},
		{"one day", time.Now().Add(-25 * time.Hour).Format(time.RFC3339), "1 day ago"},
		{"months", time.Now().Add(-100 * 24 * time.Hour).Format(time.RFC3339), "3 months ago"},
		{"years", time.Now().Add(-400 * 24 * time.Hour).Format(time.RFC3339), "1 year ago"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := formatSecretAge(tt.iso); got != tt.want {
				t.Errorf("formatSecretAge(%q) = %q, want %q", tt.iso, got, tt.want)
			}
		})
	}
}

func TestPrintDeployAttemptsHuman(t *testing.T) {
	var buf bytes.Buffer
	started := time.Date(2026, 9, 23, 12, 0, 0, 0, time.UTC)
	printDeployAttemptsHuman(&buf, []deployAttemptResource{
		{
			ID: "dep_1", Image: "levelrail/web:abc1234", Source: "manual",
			Status: "succeeded", StartedAt: started,
			DetectedFramework: "Node.js",
		},
		{
			ID: "dep_2", Image: "levelrail/web:def5678", Source: "webhook",
			Status: "failed", StartedAt: started, Error: "build failed",
		},
	})

	out := buf.String()
	if !strings.Contains(out, "FRAMEWORK") {
		t.Errorf("output missing FRAMEWORK header: %q", out)
	}
	if !strings.Contains(out, "Node.js") {
		t.Errorf("output missing detected framework for dep_1: %q", out)
	}
	// dep_2 never went through the wizard's pre-flight detection: the
	// column falls back to "-", not a blank cell that could be mistaken
	// for a rendering bug.
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("got %d lines, want a header plus two rows: %q", len(lines), out)
	}
	// tabwriter renders columns as space-padded, not literal tabs, so
	// compare by field position rather than substring.
	fields := strings.Fields(lines[2])
	const frameworkColumn = 7 // ID IMAGE DIGEST SOURCE STATUS ROLLOUT REASON FRAMEWORK ...
	if len(fields) <= frameworkColumn || fields[frameworkColumn] != "-" {
		t.Errorf("dep_2 row = %q, want the FRAMEWORK column to read '-'", lines[2])
	}
}

func TestPrintDeployAttemptsHuman_Empty(t *testing.T) {
	var buf bytes.Buffer
	printDeployAttemptsHuman(&buf, nil)
	if !strings.Contains(buf.String(), "no deploy attempts recorded yet") {
		t.Errorf("output = %q, want the empty-state message", buf.String())
	}
}

func TestPrintAppHumanReplicasShareServer(t *testing.T) {
	var one, many bytes.Buffer
	printAppHuman(&one, appResource{Name: "web", Replicas: 1})
	printAppHuman(&many, appResource{Name: "web", Replicas: 3})
	if strings.Contains(one.String(), "same server") {
		t.Fatalf("single replica should not carry the notice: %q", one.String())
	}
	if !strings.Contains(many.String(), "replicas: 3, all on the same server") {
		t.Fatalf("missing notice: %q", many.String())
	}
}

func TestPrintAppHumanReplicaSpreadNote(t *testing.T) {
	var out bytes.Buffer
	printAppHuman(&out, appResource{Name: "web", Replicas: 2, ReplicaSpread: &apiclient.ReplicaSpreadNote{Reason: "why it stays", Fix: "what to do"}})
	for _, want := range []string{"why:    why it stays", "fix:    what to do"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %q: %q", want, out.String())
		}
	}
}
