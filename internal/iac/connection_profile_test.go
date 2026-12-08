package iac

import (
	"strings"
	"testing"
)

const profileDoc = "version: 1\nkind: ConnectionProfile\nmetadata: {name: edge-1}\nspec:\n  host: 203.0.113.9\n  provider: hostinger\n  accountId: acc1\n  machineId: \"42\"\n  credentialName: hostinger-main\n  labels: {pool: edge}\n"

func addProfiles(f *fakeCP) map[string]map[string]any {
	live := map[string]map[string]any{}
	f.route("GET", `/api/v1/connection-profiles`, func(_ []string, _ map[string]any) (any, error) { return list(live), nil })
	f.route("POST", `/api/v1/connection-profiles`, func(_ []string, b map[string]any) (any, error) {
		b["id"] = f.id("cpf")
		live[b["name"].(string)] = b
		return b, nil
	})
	f.route("PATCH", `/api/v1/connection-profiles/([^/]+)`, func(m []string, b map[string]any) (any, error) {
		for _, p := range live {
			if p["id"] == m[1] {
				for k, v := range b {
					p[k] = v
				}
			}
		}
		return b, nil
	})
	return live
}

func TestConnectionProfileApplyCreatesThenUpdatesAndNeverDeletes(t *testing.T) {
	f := newFake()
	live := addProfiles(f)
	opts := Options{Source: "git"}
	if out := applyAll(t, f, profileDoc, opts); out.Applied != 1 || out.Failed != 0 {
		t.Fatalf("apply: %+v", out)
	}
	if live["edge-1"]["host"] != "203.0.113.9" {
		t.Fatalf("profile not created: %+v", live)
	}
	if p := planFor(t, f, profileDoc, opts); quiet(p) != 0 {
		t.Fatalf("replan not empty: %+v", p.Changes)
	}
	changed := strings.Replace(profileDoc, "203.0.113.9", "203.0.113.10", 1)
	if out := applyAll(t, f, changed, opts); out.Applied != 1 {
		t.Fatalf("update: %+v", out)
	}
	if live["edge-1"]["host"] != "203.0.113.10" {
		t.Fatalf("profile not updated: %+v", live["edge-1"])
	}
}

func TestConnectionProfileRejectsSecretShapedValues(t *testing.T) {
	bad := strings.Replace(profileDoc, "pool: edge", "note: \"password=hunter2\"", 1)
	docs, issues := ParseDocuments([]Source{{Name: "t.yaml", Data: []byte(bad)}})
	if len(issues) == 0 {
		_, issues = Build(docs, Options{})
	}
	if len(issues) == 0 || !strings.Contains(issues[0].Message, "secret") {
		t.Fatalf("a secret shaped label must be refused: %+v", issues)
	}
}
