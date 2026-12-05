package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestPrintSecurityHostPlan(t *testing.T) {
	var h apiclient.HostHardening
	raw := `{"available":true,"plan":{"lockout_risk":true,"warning":"keep a session","steps":[{"title":"Back up","commands":["sudo cp -a /etc/ssh /root/b"]}]}}`
	if err := json.Unmarshal([]byte(raw), &h); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	printHostPlan(&out, h)
	for _, want := range []string{"nothing is applied", "WARNING: keep a session", "1. Back up", "sudo cp -a"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in %s", want, out.String())
		}
	}
}
