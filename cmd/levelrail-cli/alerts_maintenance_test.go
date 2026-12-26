package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestAlertsMaintenanceListEmptyShowsNextCommand(t *testing.T) {
	srv, _ := newRecordingServer(t, `[]`)
	args := []string{"alerts", "maintenance", "list", "--api-url", srv.URL, "--token", "t"}
	var out, errb bytes.Buffer
	if code := run("levelrail-cli-test", args, &out, &errb, envMap()); code != exitOK || !strings.Contains(out.String(), "levelrail-cli-test alerts maintenance create --name") {
		t.Fatalf("exit %d out %q err %q", code, out.String(), errb.String())
	}
	out.Reset()
	if code := run("levelrail-cli-test", append(args, "--json"), &out, &errb, envMap()); code != exitOK || strings.TrimSpace(out.String()) != "[]" {
		t.Fatalf("json: exit %d out %q", code, out.String())
	}
}
