package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRunBackupTargetsCheck(t *testing.T) {
	setTestHome(t, t.TempDir())
	var answer string
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/backup-targets/check" {
			w.WriteHeader(http.StatusTeapot)
			return
		}
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
		_, _ = w.Write([]byte(answer))
	}))
	t.Cleanup(srv.Close)
	args := []string{"backup-targets", "check", "--provider", "custom", "--endpoint", "https://s3.example.com", "--region", "eu", "--bucket", "b",
		"--access-key-id", "AKID", "--secret-access-key", "k", "--api-url", srv.URL, "--token", "t"}

	for _, tc := range []struct {
		answer, want string
		code         int
	}{
		{`{"ok":true,"steps":[{"name":"delete","status":"ok"}]}`, "nothing was saved", exitOK},
		{`{"ok":false,"steps":[{"name":"sign_in","status":"failed"}],"message":"the secret key is wrong"}`, "sign_in: failed", exitCheckFailed},
	} {
		answer = tc.answer
		var out, errb bytes.Buffer
		if code := run("levelrail-cli-test", args, &out, &errb, envMap()); code != tc.code || !strings.Contains(out.String(), tc.want) {
			t.Errorf("code = %d, stdout = %q, stderr = %q", code, out.String(), errb.String())
		}
	}
	if len(bodies) != 2 || !strings.Contains(bodies[0], `"bucket":"b"`) {
		t.Fatalf("bodies = %v", bodies)
	}

	var out, errb bytes.Buffer
	code := run("levelrail-cli-test", []string{"backup-targets", "check", "--provider", "sftp", "--endpoint", "h.example.com", "--path", "d",
		"--access-key-id", "u", "--secret-access-key", "p", "--api-url", srv.URL, "--token", "t"}, &out, &errb, envMap())
	if code == exitOK || len(bodies) != 2 || !strings.Contains(errb.String()+out.String(), "--host-key") {
		t.Fatalf("code = %d, requests = %d, stderr = %q", code, len(bodies), errb.String())
	}
}
