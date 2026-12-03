package api

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/secretsource"
	"github.com/glincker/levelrail/internal/store"
)

func TestCollectSecretRefsDedupesAndCaps(t *testing.T) {
	svcs := []store.DesiredService{
		{VaultEnv: map[string]store.VaultEnvRef{"A": {Conn: "c", Path: "p", Key: "k"}, "B": {Path: "legacy", Key: "k"}}},
		{VaultEnv: map[string]store.VaultEnvRef{"A": {Conn: "c", Path: "p", Key: "k"}, "Z": {Conn: "c", Path: "q", Key: "k"}}},
	}
	if got := collectSecretRefs(svcs, 10); len(got) != 2 {
		t.Fatalf("got %d refs, want 2 distinct connection refs", len(got))
	}
	if got := collectSecretRefs(svcs, 1); len(got) != 1 {
		t.Fatalf("cap not applied: %d", len(got))
	}
}

func TestSecretRefDoctorResultWarnsWithoutValues(t *testing.T) {
	ok := secretRefDoctorResult([]secretsource.RefHealth{{Ref: "secret://c/p#k", Status: secretsource.HealthOK}})
	if ok.Status != doctorStatusOK {
		t.Fatalf("ok row = %+v", ok)
	}
	res := secretRefDoctorResult([]secretsource.RefHealth{
		{Ref: "secret://c/p#k", Status: secretsource.HealthDenied},
		{Ref: "secret://c/q#k", Status: secretsource.HealthNotFound},
		{Ref: "secret://c/r#k", Status: secretsource.HealthUnavailable},
	})
	if res.Status != doctorStatusWarn || !strings.Contains(res.Message, "denied") || !strings.Contains(res.Message, "not found") || !strings.Contains(res.Message, "unavailable") {
		t.Fatalf("warn row = %+v", res)
	}
}
