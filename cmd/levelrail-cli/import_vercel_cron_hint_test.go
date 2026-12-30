package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestVercelCronSecretHintNamesSecretsSetCommand(t *testing.T) {
	var out bytes.Buffer
	g := &guidedRun{prog: "levelrail-cli", out: &out, f: guidedImportFlags{name: "web", dryRun: true}, lookupEnv: func(string) (string, bool) { return "", false }}
	v, err := parseVercelExtras([]byte(`{"crons":[{"path":"/api/tick","schedule":"0 0 * * *"}]}`))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	g.extrasCrons(v)
	if !strings.Contains(out.String(), "levelrail-cli apps secrets set web CRON_SECRET <value>") {
		t.Fatalf("output = %q, want the apps secrets set command", out.String())
	}
}
