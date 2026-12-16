package pipeline

import (
	"encoding/json"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestCertRenewedTriggerMatchesHostAndSetsEnv(t *testing.T) {
	def, issues := Validate([]byte("version: 1\nname: push-cert\non:\n  cert_renewed:\n    hosts: \"*.Example.com\"\njobs:\n  copy:\n    image: alpine\n    steps:\n      - run: \"true\"\n"))
	if len(issues) > 0 {
		t.Fatalf("issues: %v", issues)
	}
	if !def.On.CertRenewed.accepts("nas.example.com") || def.On.CertRenewed.accepts("nas.example.org") {
		t.Fatal("host glob did not match as expected")
	}
	if ownerSeesCert("web", CertRenewal{App: "other"}) {
		t.Fatal("an app pipeline must not see another app's host")
	}
	payload, err := json.Marshal(CertRenewal{Host: "nas.example.com", Source: "library", Fingerprint: "ab", ChainPEM: "pem"})
	if err != nil {
		t.Fatal(err)
	}
	env := map[string]string{}
	certEnv(env, store.PipelineRun{TriggerKind: TriggerCertRenewed, TriggerPayload: string(payload)})
	if env["CERT_HOST"] != "nas.example.com" || env["CERT_SOURCE"] != "library" || env["CERT_FINGERPRINT"] != "ab" || env["CERT_CHAIN_PEM"] != "pem" || env["CERT_NOT_AFTER"] == "" {
		t.Fatalf("env = %v", env)
	}
	forged := map[string]string{}
	certEnv(forged, store.PipelineRun{TriggerKind: TriggerWebhook, TriggerPayload: string(payload)})
	if len(forged) != 0 {
		t.Fatal("only renewal runs get certificate variables")
	}
}
