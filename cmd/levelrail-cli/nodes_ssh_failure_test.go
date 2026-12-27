package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestSSHProvisionFixOutput(t *testing.T) {
	failed := sshNodeProvisionResource{
		ID:            "sshp_1",
		Status:        "failed",
		FailureReason: "sshprovision: authenticate to h:22: ssh: handshake failed: host key mismatch",
	}
	want := "fingerprint the server shows now"

	var show, list bytes.Buffer
	printSSHNodeProvisionHuman(&show, failed)
	printSSHNodeProvisionsTable(&list, []sshNodeProvisionResource{failed, {ID: "sshp_2", Status: "ready"}})
	for name, out := range map[string]string{"show": show.String(), "list": list.String()} {
		if !strings.Contains(out, want) {
			t.Errorf("%s output = %q, want the fix line", name, out)
		}
	}
	if strings.Contains(list.String(), "fix for sshp_2") {
		t.Errorf("list output = %q, want no fix for a healthy run", list.String())
	}
}
