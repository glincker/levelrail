package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseComposePort(t *testing.T) {
	for raw, want := range map[string]string{
		"web:80=domain:app.example.com": "--port web:80=domain:app.example.com",
		"web:80=domain":                 "--port web:80=domain",
		"db:5432=keep:5432":             "--port db:5432=keep:5432",
		"dns:53/udp=keep:53:public":     "--port dns:53/udp=keep:53:public",
		"x:9000=skip":                   "--port x:9000=skip",
		"x:9000=file":                   "--port x:9000=file",
	} {
		c, err := parseComposePort(raw)
		if err != nil || composePortFlag(c) != want {
			t.Errorf("%s: %q, %v", raw, composePortFlag(c), err)
		}
	}
	for _, raw := range []string{"", "web=skip", "web:80", "web:0=skip", "web:80/sctp=skip", ":80=skip", "web:80=keep",
		"web:80=keep:x", "web:80=keep:80:world", "web:80=skip:1", "web:80=open"} {
		if _, err := parseComposePort(raw); err == nil {
			t.Errorf("%q: accepted", raw)
		}
	}
}

func TestComposeChoiceFlagsRead(t *testing.T) {
	file := filepath.Join(t.TempDir(), "choices.json")
	body := `{"choices":[{"service":"web","container_port":80,"mode":"skip"}]}`
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := composeChoiceFlags{file: file, ports: stringList{"db:5432=keep:5432"}}.read()
	if err != nil || len(got) != 2 || got[0].Protocol != "tcp" {
		t.Fatalf("%+v, %v", got, err)
	}
	if _, err := (composeChoiceFlags{file: file, ports: stringList{"web:80=file"}}).read(); err == nil || !strings.Contains(err.Error(), "answered twice") {
		t.Fatalf("same port twice: %v", err)
	}
}

const composeChoicePreview = `{"valid":true,"services":[],"verdict":"choice","items":[{"id":"port:db/5432/tcp","status":"choice","service":"db","message":"host port 5432 is taken","fix":{"summary":"use another port","options":[{"label":"Use 5433","choice":{"service":"db","container_port":5432,"protocol":"tcp","mode":"keep","host_port":5433,"bind":"private"}}]}}]}`

func TestComposeDeployChoices(t *testing.T) {
	file := filepath.Join(t.TempDir(), "compose.yaml")
	if err := os.WriteFile(file, []byte("services: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	type route = struct {
		status int
		body   string
	}
	const preview, deploy = "POST /api/v1/compose/preview", "POST /api/v1/apps/shop/compose"
	tests := []struct {
		name     string
		preview  string
		status   int
		terminal string
		args     []string
		exit     int
		sent     string
		want     string
	}{
		{"no terminal prints the flags", composeChoicePreview, 201, "", nil, exitOK, "services: {}", "--port db:5432=keep:5433"},
		{"terminal answer is sent", composeChoicePreview, 201, "1\n", nil, exitOK, `"host_port":5433`, "Use 5433"},
		{"bad answer deploys nothing", composeChoicePreview, 201, "9\n", nil, exitValidation, "", "nothing deployed"},
		{"older server without answers", `{"valid":true,"services":[]}`, 201, "", nil, exitOK, "services: {}", ""},
		{"older server refuses answers", `{"valid":true,"services":[]}`, 201, "", []string{"--port", "db:5432=skip"}, exitValidation, "", "does not support port choices"},
		{"refused public choice", composeChoicePreview, 403, "", []string{"--port", "db:5432=keep:5432:public"}, exitAPIError, `"bind":"public"`, "a person makes this choice"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reply := `{"app_id":"shop","services":[],"revision":1}`
			if tt.status == 403 {
				reply = `{"error":"a person makes this choice"}`
			}
			srv, seen, bodies := fakeRouteServer(t, map[string]route{preview: {200, tt.preview}, deploy: {tt.status, reply}})
			oldAsk, oldStdin := composePrompts, stdinSource
			t.Cleanup(func() { composePrompts, stdinSource = oldAsk, oldStdin })
			composePrompts = func(io.Reader) bool { return tt.terminal != "" }
			stdinSource = strings.NewReader(tt.terminal)

			var stdout, stderr bytes.Buffer
			args := append([]string{"compose", "deploy", "shop", "-f", file, "--api-url", srv.URL}, tt.args...)
			code := run("lr", args, &stdout, &stderr, envMap())
			if code != tt.exit {
				t.Fatalf("exit %d, stderr %q", code, stderr.String())
			}
			if !strings.Contains(stderr.String(), tt.want) {
				t.Fatalf("stderr %q", stderr.String())
			}
			var sent string
			for i, key := range seen() {
				if key == deploy {
					sent = bodies()[i]
				}
			}
			if (tt.sent == "") != (sent == "") || !strings.Contains(sent, tt.sent) {
				t.Fatalf("deploy body %q", sent)
			}
			if code != exitOK && strings.Contains(stdout.String(), "revision") {
				t.Fatalf("claimed success: %q", stdout.String())
			}
		})
	}
}
