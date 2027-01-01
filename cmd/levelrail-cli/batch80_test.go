package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/spec"
)

func batch80Run(t *testing.T, routes map[string]string, args ...string) (int, string, string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := routes[r.Method+" "+r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			body = `{"error":"not found"}`
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	var out, errb bytes.Buffer
	code := run("cli", append(args, "--api-url", srv.URL, "--token", "x"), &out, &errb, envMap())
	return code, out.String(), errb.String()
}

func batch80Want(t *testing.T, got string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Errorf("output = %q, want %q", got, w)
		}
	}
}

func TestBatch80WaitNext(t *testing.T) {
	next := waitNext{history: "h-cmd", retry: "r-cmd"}
	for code, want := range map[int][2]bool{exitOK: {false, false}, exitDeployFailed: {true, true}, exitDeployTimeout: {true, false}} {
		var b bytes.Buffer
		printWaitNext(&b, code, next)
		if strings.Contains(b.String(), "h-cmd") != want[0] || strings.Contains(b.String(), "r-cmd") != want[1] {
			t.Errorf("code %d: output = %q", code, b.String())
		}
	}
}

func batch80JoinTokenBody(value string) string {
	return `{"token":"` + value + `","expires_at":"2026-01-01T00:00:00Z"}`
}

func TestBatch80JoinTokenStepsKeepTokenOnce(t *testing.T) {
	_, out, _ := batch80Run(t, map[string]string{"POST /api/v1/nodes/join-tokens": batch80JoinTokenBody("njtok_x")},
		"nodes", "join-token")
	batch80Want(t, out, "install-agent.sh", "<JOIN_TOKEN>", "nodes wait <name> --for online")
	if n := strings.Count(out, "njtok_x"); n != 1 {
		t.Errorf("token printed %d times in %q", n, out)
	}
}

func TestBatch80NodeWaitNext(t *testing.T) {
	var b bytes.Buffer
	printNodeWaitNext(&b, "cli", apiclient.NodeResource{ID: "n1"})
	batch80Want(t, b.String(), "journalctl -u")
	if strings.Contains(b.String(), "reenroll-token") {
		t.Errorf("output = %q, want no join command", b.String())
	}
	b.Reset()
	printNodeWaitNext(&b, "cli", apiclient.NodeResource{ID: "n1", StatusReason: nodeReasonEnrolledNeverConnected})
	batch80Want(t, b.String(), "journalctl -u", "cli nodes reenroll-token n1")
}

func TestBatch80FailedCertificate(t *testing.T) {
	var b bytes.Buffer
	printCertResult(&b, certResult{Status: &apiclient.DomainCertStatus{Domain: "a.test", State: certFailed}})
	batch80Want(t, b.String(), "domains diagnose a.test", "domains cert a.test --wait")
}

func TestBatch80ProvisionWaitFails(t *testing.T) {
	code, out, errb := batch80Run(t, map[string]string{
		"POST /api/v1/nodes/provision":    `{"id":"p1","status":"creating"}`,
		"GET /api/v1/nodes/provisions/p1": `{"id":"p1","status":"failed","failure_reason":"quota exceeded"}`,
	}, "nodes", "provision", "--provider", "hetzner", "--region", "r", "--size", "s", "--name", "n", "--control-plane-addr", "cp:9443", "--wait", "--poll-interval", "1ms")
	if code != exitDeployFailed {
		t.Fatalf("exit = %d stderr %s", code, errb)
	}
	batch80Want(t, out, "quota exceeded", "cli nodes provisions show p1")
}

func TestBatch80ProvisionListReason(t *testing.T) {
	var b bytes.Buffer
	printNodeProvisionsTable(&b, []nodeProvisionResource{{ID: "p1", Status: "failed", FailureReason: "quota exceeded"}})
	batch80Want(t, b.String(), "p1: quota exceeded", "nodes provisions show p1")
}

func TestBatch80CreateFinishingCommands(t *testing.T) {
	got := strings.Join([]string{
		createBuildCommand("cli", "web", &buildTriggerRequest{RepoURL: (&url.URL{Scheme: "https", User: url.UserPassword("u", "secretpw"), Host: "git.test", Path: "/r"}).String(), Ref: "main"}),
		createDatabaseCommand("cli", "web", setAppDatabaseRequest{DatabaseName: "db1", EnvVar: "DB"}),
		createVolumeCommands("cli", "web", []spec.Volume{{Name: "data", Path: "/data"}})[0],
		createRolloutCommand("cli", "web", apiclient.PutRolloutRequest{MaxSurge: "1"}),
	}, "\n")
	batch80Want(t, got, "cli apps builds trigger web --repo URL --ref main", "cli apps database set web --database-name db1 --env-var DB",
		"cli apps volumes attach web --name data --path /data", "cli rollout set web --max-surge 1")
	if strings.Contains(got, "secretpw") {
		t.Errorf("output = %q, repeats the repository credential", got)
	}
}

func TestBatch80FailedProbeNamesDrill(t *testing.T) {
	code, out, errb := batch80Run(t, map[string]string{"POST /api/v1/backup-targets/bt_1/probe": `{"ok":false}`},
		"backup-targets", "probe", "bt_1")
	if code != exitCheckFailed {
		t.Fatalf("exit = %d stderr %s", code, errb)
	}
	batch80Want(t, out, "cli backup-targets drill bt_1")
}
