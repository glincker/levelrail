package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type lockFake struct {
	hits   int
	bodies []map[string]any
	status int
	reply  string
}

func newLockFake(t *testing.T, f *lockFake) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.hits++
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		f.bodies = append(f.bodies, b)
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`{"locked":true,"reason":"leak\u001b[31m","locked_by":"root\u0007","locked_at":"2026-11-30T10:00:00Z"}`))
			return
		}
		w.WriteHeader(f.status)
		_, _ = w.Write([]byte(f.reply))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func lockRun(t *testing.T, srv *httptest.Server, tty bool, stdin string, args ...string) (int, string, string) {
	t.Helper()
	prevIn, prevTTY, prevPrompt := stdinSource, lockStdinIsTTY, promptHidden
	stdinSource = strings.NewReader(stdin)
	lockStdinIsTTY = func(io.Reader) bool { return tty }
	promptHidden = func(io.Writer, string) (string, error) { return "fake-pass", nil }
	t.Cleanup(func() { stdinSource, lockStdinIsTTY, promptHidden = prevIn, prevTTY, prevPrompt })
	var out, errb bytes.Buffer
	full := append(append([]string{"security"}, args...), "--api-url", srv.URL, "--token", "t")
	code := run("levelrail-cli-test", full, &out, &errb, envMap())
	return code, out.String(), errb.String()
}

const lockOK = `{"locked":true,"reason":"r","locked_by":"root","locked_at":"2026-11-30T10:00:00Z","sessions_revoked":3,"session_revoke_failures":0,"tokens_revoked":2,"token_revoke_failures":0,"internal_tokens_kept":1}`

func TestSecurityLock_RequiresReason(t *testing.T) {
	f := &lockFake{status: 200, reply: lockOK}
	srv := newLockFake(t, f)
	for _, r := range []string{"", "   ", "bad\x07reason"} {
		code, _, _ := lockRun(t, srv, false, "", "lock", "--reason", r, "--confirm", "LOCK")
		if code != exitUsage || f.hits != 0 {
			t.Fatalf("reason %q: exit %d hits %d", r, code, f.hits)
		}
	}
	if code, _, _ := lockRun(t, srv, false, "", "lock", "--reason", strings.Repeat("a", 501), "--confirm", "LOCK"); code != exitUsage || f.hits != 0 {
		t.Fatalf("long reason sent: exit %d hits %d", code, f.hits)
	}
}

func TestSecurityLock_TypedConfirmationRequired(t *testing.T) {
	f := &lockFake{status: 200, reply: lockOK}
	srv := newLockFake(t, f)
	if code, _, _ := lockRun(t, srv, false, "", "lock", "--reason", "x", "--confirm", "lock"); code != exitValidation {
		t.Fatalf("wrong word exit %d", code)
	}
	code, _, se := lockRun(t, srv, false, "", "lock", "--reason", "x")
	if code != exitValidation || !strings.Contains(se, "--confirm LOCK") {
		t.Fatalf("no tty: exit %d stderr %q", code, se)
	}
	if code, _, _ := lockRun(t, srv, false, "", "lock", "--reason", "x", "--yes"); code != exitValidation {
		t.Fatalf("--yes alone exit %d", code)
	}
	if code, _, _ := lockRun(t, srv, true, "nope\n", "lock", "--reason", "x"); code != exitValidation {
		t.Fatalf("wrong typed word exit %d", code)
	}
	if f.hits != 0 {
		t.Fatalf("a refused confirmation sent %d requests", f.hits)
	}
	if code, _, se := lockRun(t, srv, true, "LOCK\n", "lock", "--reason", "x"); code != exitOK || !strings.Contains(se, "freezes every deploy") {
		t.Fatalf("typed word: exit %d stderr %q", code, se)
	}
}

func TestSecurityLock_StepUpPasswordUsed(t *testing.T) {
	f := &lockFake{status: 200, reply: lockOK}
	srv := newLockFake(t, f)
	code, _, _ := lockRun(t, srv, false, "", "lock", "--reason", "x", "--confirm", "LOCK")
	su, _ := f.bodies[0]["step_up"].(map[string]any)
	if code != exitOK || su["password"] != "fake-pass" || f.bodies[0]["confirm"] != "LOCK" || f.bodies[0]["reason"] != "x" {
		t.Fatalf("body %v exit %d", f.bodies[0], code)
	}
}

func TestSecurityLock_SuccessCounts(t *testing.T) {
	srv := newLockFake(t, &lockFake{status: 200, reply: lockOK})
	code, out, _ := lockRun(t, srv, false, "", "lock", "--reason", "x", "--confirm", "LOCK")
	if code != exitOK || !strings.Contains(out, "3 revoked, 0 failed") || !strings.Contains(out, "2 revoked") {
		t.Fatalf("exit %d out %q", code, out)
	}
	_, js, _ := lockRun(t, srv, false, "", "lock", "--reason", "x", "--confirm", "LOCK", "--json")
	var m map[string]any
	if err := json.Unmarshal([]byte(js), &m); err != nil || m["sessions_revoked"] != float64(3) || m["partial"] != false {
		t.Fatalf("json %q %v", js, err)
	}
}

func TestSecurityLock_PartialResult207CountsAndExitCode(t *testing.T) {
	srv := newLockFake(t, &lockFake{status: 207, reply: strings.Replace(lockOK, `"token_revoke_failures":0`, `"token_revoke_failures":2`, 1)})
	code, out, _ := lockRun(t, srv, false, "", "lock", "--reason", "x", "--confirm", "LOCK")
	if code != exitPartial || !strings.Contains(out, "2 failed") || !strings.Contains(out, "run ") {
		t.Fatalf("exit %d out %q", code, out)
	}
	_, js, _ := lockRun(t, srv, false, "", "lock", "--reason", "x", "--confirm", "LOCK", "--json")
	if !strings.Contains(js, `"partial": true`) || !strings.Contains(js, `"exit_code": 9`) {
		t.Fatalf("json %q", js)
	}
}

func TestSecurityLock_Locked423ExplainHint(t *testing.T) {
	srv := newLockFake(t, &lockFake{status: 423, reply: `{"error":"deploys are locked","code":"emergency_locked"}`})
	code, out, _ := lockRun(t, srv, false, "", "lock", "--reason", "x", "--confirm", "LOCK")
	if code != exitOK || !strings.Contains(out, "Already locked") || !strings.Contains(out, "leak") {
		t.Fatalf("lock on a locked instance: exit %d out %q", code, out)
	}
	code, _, se := lockRun(t, srv, false, "", "unlock", "--reason", "x", "--confirm", "UNLOCK")
	if code != exitAPIError || !strings.Contains(se, "deploys are locked") || !strings.Contains(se, explainHintLine(cliProg, "emergency_locked")) {
		t.Fatalf("unlock 423: exit %d stderr %q", code, se)
	}
}

func TestSecurityUnlock_MirrorsLock(t *testing.T) {
	f := &lockFake{status: 200, reply: `{"locked":false,"note":"revoked stay revoked"}`}
	srv := newLockFake(t, f)
	if code, _, _ := lockRun(t, srv, false, "", "unlock", "--reason", " ", "--confirm", "UNLOCK"); code != exitUsage {
		t.Fatalf("blank reason exit %d", code)
	}
	if code, _, _ := lockRun(t, srv, false, "", "unlock", "--reason", "x", "--confirm", "LOCK"); code != exitValidation || f.hits != 0 {
		t.Fatalf("lock word on unlock exit %d hits %d", code, f.hits)
	}
	code, out, _ := lockRun(t, srv, false, "", "unlock", "--reason", "x", "--confirm", "UNLOCK")
	su, _ := f.bodies[0]["step_up"].(map[string]any)
	if code != exitOK || !strings.Contains(out, "lifted") || f.bodies[0]["confirm"] != "UNLOCK" || su["password"] != "fake-pass" {
		t.Fatalf("exit %d out %q body %v", code, out, f.bodies[0])
	}
}

func TestSecurityLockStatus_TableAndJSON(t *testing.T) {
	srv := newLockFake(t, &lockFake{})
	code, out, _ := lockRun(t, srv, false, "", "lock-status")
	if code != exitOK || !strings.HasPrefix(out, "locked") || !strings.Contains(out, "2026-11-30 10:00:00 UTC") {
		t.Fatalf("exit %d out %q", code, out)
	}
	_, js, _ := lockRun(t, srv, false, "", "lock-status", "--json")
	var m map[string]any
	if err := json.Unmarshal([]byte(js), &m); err != nil || m["locked"] != true {
		t.Fatalf("json %q %v", js, err)
	}
}

func TestSecurityLock_ProtectedContextGuarded(t *testing.T) {
	if !isGuardedInvocation([]string{"security", "lock", "--reason", "x"}) || !isGuardedInvocation([]string{"security", "unlock", "--reason", "x"}) {
		t.Fatal("lock and unlock must be guarded on a protected context")
	}
	// lock-status only reads, and during an incident it must work without a typed confirmation.
	if isGuardedInvocation([]string{"security", "lock-status"}) {
		t.Fatal("lock-status is a read and must not be guarded")
	}
}

func TestSecurityLock_ServerTextSanitized(t *testing.T) {
	srv := newLockFake(t, &lockFake{})
	_, out, _ := lockRun(t, srv, false, "", "lock-status")
	if strings.ContainsAny(out, "\x1b\x07") || strings.Contains(out, "[31m") {
		t.Fatalf("escape leaked: %q", out)
	}
}
