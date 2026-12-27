package iac

import (
	"context"
	"strings"
	"testing"
)

func TestLogSinkDocumentsValidate(t *testing.T) {
	validateYAML(t, "drain.yaml", []byte("version: 1\nkind: LogDrain\nmetadata: {name: web}\nspec: {type: splunk, target: \"https://splunk.example.com\", token: {secretRef: T}}\n"))
	validateYAML(t, "sink.yaml", []byte("version: 1\nkind: ExportDestination\nmetadata: {name: loki}\nspec: {type: logs_loki, endpoint: \"https://loki.example.com\", options: {labels: {env: prod}}}\n"))
}

func TestExportWritesSinksWithoutCredentials(t *testing.T) {
	f := newFake()
	f.route("GET", `/api/v1/export/destinations`, func(_ []string, _ map[string]any) (any, error) {
		return []map[string]any{
			{"id": "1", "name": "loki", "kind": "logs_loki", "endpoint": "https://loki.example.com", "enabled": true, "header_names": []string{"Authorization"}},
			{"id": "2", "name": "leaky", "kind": "logs_http", "endpoint": "https://x.example.com/in?token=abc", "enabled": true},
		}, nil
	})

	out, err := Export(context.Background(), f, ExportOptions{})
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	var all strings.Builder
	for _, file := range out.Files {
		all.WriteString(file.Content)
	}
	if !strings.Contains(all.String(), "EXPORT_LOKI_AUTHORIZATION") {
		t.Errorf("missing header reference:\n%s", all.String())
	}
	if strings.Contains(all.String(), "token=abc") || !strings.Contains(strings.Join(out.Warnings, "\n"), `"leaky" was not exported`) {
		t.Errorf("a credential in an endpoint must not be written: %q", out.Warnings)
	}
}

func TestSinkURLsThatCanCarryASecretAreRefused(t *testing.T) {
	for target, want := range map[string]bool{
		"https://logs.example.com":            false,
		"tcp://logs.example.com:514":          false,
		"logs.example.com:514":                false,
		"local":                               false,
		"":                                    false,
		"https://logs.example.com?token=abc":  true,
		"https://u:p@logs.example.com":        true,
		"https://logs.example.com/%zz?token=": true,
		"https://logs.example.com#abc":        true,
	} {
		if got := carriesCredential(target); got != want {
			t.Errorf("carriesCredential(%q) = %v, want %v", target, got, want)
		}
	}
	for _, target := range []string{"https://logs.example.com/in?token=abc", "https://logs.example.com/%zz", "https://u:p@logs.example.com"} {
		for kind, doc := range map[string]string{"LogDrain": "{type: http, target: \"" + target + "\"}", "ExportDestination": "{type: logs_http, endpoint: \"" + target + "\"}"} {
			docs, issues := ParseDocuments([]Source{{Name: "a.yaml", Data: []byte("version: 1\nkind: " + kind + "\nmetadata: {name: web}\nspec: " + doc + "\n")}})
			if len(issues) == 0 {
				_, issues = Build(docs, Options{})
			}
			if len(issues) == 0 || !strings.Contains(issues[0].Message, "URL") || strings.Contains(issues[0].Message, "abc") {
				t.Errorf("%s with %q: issues = %v", kind, target, issues)
			}
		}
	}
}

func TestExportOmitsDrainTargetWithPath(t *testing.T) {
	f := newFake()
	for app, target := range map[string]string{"hook": "https://in.example.com/v1/s3cr3t", "bad": "https://in.example.com/%zzs3cr3t", "plain": "https://logs.example.com/"} {
		f.route("GET", `/api/v1/apps/`+app+`/log-drain`, func([]string, map[string]any) (any, error) {
			return map[string]any{"type": "http", "target": target, "enabled": true}, nil
		})
	}
	e := &exporter{}
	e.drainDocs(context.Background(), loader{d: f, st: &State{}}, []wireApp{{Name: "hook"}, {Name: "bad"}, {Name: "plain"}})
	if len(e.docs) != 1 || e.docs[0].Metadata.Name != "plain" || len(e.warns) != 2 || strings.Contains(strings.Join(e.warns, ""), "s3cr3t") {
		t.Fatalf("docs = %+v warnings = %q", e.docs, e.warns)
	}
}

func TestExportKeepsOnlyKnownSinkPaths(t *testing.T) {
	for endpoint, want := range map[string]bool{
		"https://x.example.com":                       true,
		"https://x.example.com/v1/logs":               true,
		"https://x.example.com/loki/api/v1/push/":     true,
		"https://x.example.com/v1/ingest/web":         true,
		"https://x.example.com/v1/ingest/other":       false,
		"https://x.example.com/services/T0/B0/s3cr3t": false,
		"https://x.example.com/s3cr3t/v1/logs":        false,
		"https://x.example.com/v1/logs%2Fs3cr3t":      false,
		"":                                            true,
	} {
		f := newFake()
		f.route("GET", `/api/v1/export/destinations`, func([]string, map[string]any) (any, error) {
			return []map[string]any{{"id": "1", "name": "sink", "kind": "logs_http", "endpoint": endpoint, "enabled": true, "options": map[string]any{"dataset": "web"}}}, nil
		})
		e := &exporter{st: &State{}}
		if err := e.sinkDocs(context.Background(), loader{d: f, st: e.st}); err != nil {
			t.Fatal(err)
		}
		if got := len(e.docs) == 1; got != want || want == (len(e.warns) == 1) || strings.Contains(strings.Join(e.warns, ""), "s3cr3t") {
			t.Errorf("%q exported = %v, want %v, warnings %q", endpoint, got, want, e.warns)
		}
	}
}
