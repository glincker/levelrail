package diagbundle

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"
)

// A bundle must never carry a secret env var, a bearer token in a log line or a DSN password.
func TestWrite_RedactsEnvBearerAndDSN(t *testing.T) {
	env := RedactEnv([]string{"APP_SMTP_PASSWORD=hunter2", "APP_LOG_LEVEL=debug", "HOME=/root"}, map[string]bool{"APP_LOG_LEVEL": true}, "APP_")
	log := "GET /x Authorization: Bearer abcdef123456\nretry bearer tok-9999 failed\ndb postgres://app:s3cretpw@db:5432/app ok\n-----BEGIN PRIVATE KEY-----\nMIIBVQ\n-----END PRIVATE KEY-----\n" //nolint:gosec // synthetic test values
	var buf bytes.Buffer
	err := Write(&buf, Options{
		Files: []File{
			{Name: "env.json", Data: env},
			{Name: "log.txt", Text: log},
			{Name: "settings.json", Data: map[string]any{"settings": []any{map[string]any{"key": "smtp.password", "value": "hunter3"}}, "dsn_note": "mysql://u:pw0rd@h/db"}}, //nolint:gosec // synthetic test values
		},
		Failures: []string{"nodes: GET https://u:fail-pw@host/x"},
		Token:    "tok-9999",
		Now:      time.Unix(0, 0),
	})
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var all strings.Builder
	got := map[string]string{}
	for _, f := range zr.File {
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		_ = rc.Close()
		got[f.Name] = string(b)
		all.Write(b)
	}
	for _, leak := range []string{"hunter2", "hunter3", "abcdef123456", "tok-9999", "s3cretpw", "pw0rd", "fail-pw", "MIIBVQ"} {
		if strings.Contains(all.String(), leak) {
			t.Errorf("bundle leaks %q: %v", leak, got)
		}
	}
	if !strings.Contains(got["env.json"], "APP_LOG_LEVEL") || strings.Contains(got["env.json"], "HOME") {
		t.Errorf("env filtering wrong: %s", got["env.json"])
	}
	if !strings.Contains(got["log.txt"], "postgres://app:"+Redacted+"@db:5432/app") {
		t.Errorf("DSN host lost: %s", got["log.txt"])
	}
}

func TestWrite_SizeCap(t *testing.T) {
	err := Write(io.Discard, Options{Files: []File{{Name: "a.txt", Text: strings.Repeat("x", 100)}}, MaxBytes: 10})
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err = %v", err)
	}
}

// Only allowlisted env names, setting kinds and log attributes may carry a value into the bundle.
func TestAllowlists(t *testing.T) {
	env := RedactEnv([]string{"APP_CUSTOM_PING=abc123", "APP_PLAIN=ok", "APP_API_TOKEN=t0k"}, map[string]bool{"APP_PLAIN": true, "APP_API_TOKEN": true}, "APP_")
	if env["APP_CUSTOM_PING"] != NotShown || env["APP_API_TOKEN"] != NotShown || env["APP_PLAIN"] != "ok" {
		t.Errorf("env allowlist wrong: %v", env)
	}
	got, err := ScrubSettings(map[string]any{"settings": []any{
		map[string]any{"kind": "string", "value": "https://hc.example.com/ping/uuid"},
		map[string]any{"kind": "int", "value": 5},
	}})
	if err != nil {
		t.Fatal(err)
	}
	list := got.(map[string]any)["settings"].([]any)
	if list[0].(map[string]any)["value"] != NotShown || list[1].(map[string]any)["value"] != float64(5) {
		t.Errorf("settings allowlist wrong: %v", list)
	}
	ring := NewLogRing(2)
	log := slog.New(ring.Handler(slog.NewTextHandler(io.Discard, nil)))
	log.Info("dropped")
	log.With("app", "web").Info("boot", "value", "rawvalue")
	log.Error("db", "error", "dial postgres://u:dbpw@h/x")
	text := ring.Text()
	if strings.Contains(text, "rawvalue") || strings.Contains(text, "dbpw") || strings.Contains(text, "dropped") || !strings.Contains(text, `"app":"web"`) {
		t.Errorf("log ring wrong: %s", text)
	}
}

func TestScrubNodes(t *testing.T) {
	type node struct {
		Name    string `json:"name"`
		Address string `json:"address"`
		Cert    string `json:"cert_fingerprint"`
	}
	got, err := ScrubNodes([]node{{Name: "n1", Address: "10.0.0.1:9443", Cert: "ab:cd"}})
	if err != nil {
		t.Fatal(err)
	}
	m := got.([]any)[0].(map[string]any)
	if _, ok := m["address"]; ok || m["cert_fingerprint"] != nil || m["name"] != "n1" {
		t.Errorf("scrub wrong: %v", m)
	}
}

func TestRedactTextShapes(t *testing.T) {
	cases := []struct{ name, in, leak, keep string }{
		{"bearer header", "Authorization: Bearer fake-abc123", "fake-abc123", "Authorization:"},
		{"basic header", "Proxy-Authorization: Basic ZmFrZTpmYWtl", "ZmFrZTpmYWtl", "Authorization:"},
		{"header map", "map[Authorization:[Bearer fake-abc123]]", "fake-abc123", "map["},
		{"url password with at", "https://user:fake@pass@host.example/repo", "pass@", "host.example/repo"},
		{"url token only", "clone https://faketoken123@git.example/r", "faketoken123", "git.example/r"},
		{"env assign", "MYSQL_PWD=fakevalue1", "fakevalue1", "MYSQL_PWD="},
		{"access key", "AWS_ACCESS_KEY_ID=FAKEKEYID", "FAKEKEYID", "AWS_ACCESS_KEY_ID="},
		{"json field", `{"password":"fake\"value"}`, "value", `{"password":"[redacted]"}`},
		{"flag space", "login --password fakevalue1 -u bob", "fakevalue1", "-u bob"},
		{"flag quoted", "run --api-key 'fake value' x", "fake value", " x"},
		{"flag equals", "run --token=fakevalue1", "fakevalue1", "--token="},
		{"stdin flag", "login --password-stdin registry.example", "", "registry.example"},
		{"pem", "a\n-----BEGIN RSA PRIVATE KEY-----\nRkFLRQ==\n-----END RSA PRIVATE KEY-----\nb", "RkFLRQ", "b"},
		{"pem head cut", "RkFLRUxJTkU=\nRkFLRQ==\n-----END PRIVATE KEY-----\ndone", "RkFLR", "done"},
		{"pem tail cut", "-----BEGIN PRIVATE KEY-----\nRkFLRQ==", "RkFLRQ", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := RedactText(c.in)
			if c.leak != "" && strings.Contains(got, c.leak) {
				t.Errorf("RedactText(%q) leaks: %q", c.in, got)
			}
			if !strings.Contains(got, c.keep) {
				t.Errorf("RedactText(%q) = %q, lost %q", c.in, got, c.keep)
			}
		})
	}
}

func TestRedactTextKeepsAuthProse(t *testing.T) {
	for _, s := range []string{"no basic auth credentials", "Basic authentication required"} {
		if got := RedactText(s); got != s {
			t.Errorf("RedactText(%q) = %q", s, got)
		}
	}
	if got := RedactText("Basic dXNlcjpwYXNz"); strings.Contains(got, "dXNlcjpwYXNz") {
		t.Errorf("credential not masked: %q", got)
	}
}
