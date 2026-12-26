package iac

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestExportNamesWhatItLeftOut(t *testing.T) {
	f := newFake()
	f.route("GET", `/api/v1/users`, func(_ []string, _ map[string]any) (any, error) {
		return []map[string]any{{"email": "a@example.com"}, {"email": "b@example.com"}}, nil
	})
	f.route("GET", `/api/v1/external-apps`, func(_ []string, _ map[string]any) (any, error) {
		return []map[string]any{{"name": "blog"}}, nil
	})
	f.route("GET", `/api/v1/dns/zones`, func(_ []string, _ map[string]any) (any, error) {
		return map[string]any{"zones": []any{}, "provider_errors": map[string]string{"x": "timeout"}}, nil
	})
	f.route("GET", `/api/v1/status-page/components`, func(_ []string, _ map[string]any) (any, error) {
		return []any{}, nil
	})
	f.deny = func(_, path string) bool { return path == "/api/v1/backup-targets" }

	out, err := Export(context.Background(), f, ExportOptions{})
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	got := strings.Join(out.Warnings, "\n")
	for _, want := range []string{
		"users are not exported: 2 on this install",
		"external apps are not exported: 1 on this install",
		"DNS zones are not exported; how many exist is unknown",
		"backup targets are not exported; how many exist is unknown",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("warnings %q lack %q", got, want)
		}
	}
	if strings.Contains(got, "status page") || strings.Contains(got, "blog") || strings.Contains(got, "example.com") {
		t.Errorf("warnings name an empty list or a value: %q", got)
	}

	f.deny = func(method, path string) bool { return method == http.MethodGet && path == "/api/v1/nodes" }
	out, err = Export(context.Background(), f, ExportOptions{})
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if !strings.Contains(strings.Join(out.Warnings, "\n"), "users are not exported; how many exist is unknown") {
		t.Errorf("a caller that sees only itself must not get a count: %q", out.Warnings)
	}
}
