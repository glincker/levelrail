package iac

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func extrasFake() (*fakeCP, map[string]any) {
	f := newFake()
	snap := map[string]any{"mode": "off", "target_id": ""}
	f.route("GET", `/api/v1/apps/web/predeploy-snapshot`, func([]string, map[string]any) (any, error) { return snap, nil })
	f.route("PUT", `/api/v1/apps/web/predeploy-snapshot`, func(_ []string, b map[string]any) (any, error) {
		snap["mode"], snap["target_id"] = b["mode"], b["target_id"]
		return b, nil
	})
	f.route("GET", `/api/v1/backup-targets`, func([]string, map[string]any) (any, error) {
		return []any{map[string]any{"id": "bt1", "name": "offsite"}}, nil
	})
	f.route("PUT", `/api/v1/apps/([^/]+)/vault-env/([^/]+)`, func(m []string, b map[string]any) (any, error) {
		env, _ := f.apps[m[1]]["vault_env"].(map[string]any)
		if env == nil {
			env = map[string]any{}
		}
		env[m[2]] = b
		f.apps[m[1]]["vault_env"] = env
		return nil, nil
	})
	return f, snap
}

const extrasDoc = `version: 1
kind: App
metadata: {name: web}
spec:
  preDeploySnapshot: {mode: "require", target: offsite}
  service:
    build: {type: image, image: "ghcr.io/acme/web:1"}
    port: 3000
    resources: {gpu: all}
    env:
      HF_KEY: {vault: {path: kv/web, key: hf}}
`

func TestAppExtrasApplyExportAndReplan(t *testing.T) {
	f, snap := extrasFake()
	if out := applyAll(t, f, extrasDoc, Options{}); !out.OK() {
		t.Fatalf("apply = %+v", out.Results)
	}
	if snap["mode"] != "require" || snap["target_id"] != "bt1" {
		t.Fatalf("snapshot = %v", snap)
	}
	ref, _ := f.apps["web"]["vault_env"].(map[string]any)["HF_KEY"].(map[string]any)
	if ref["path"] != "kv/web" || ref["key"] != "hf" || ref["ref"] != nil {
		t.Fatalf("vault reference = %v", ref)
	}
	exp, err := Export(context.Background(), f, ExportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, doc := range []string{extrasDoc, exp.Join()} {
		if p := planFor(t, f, doc, Options{}); p.Pending() || p.Summary.Error > 0 {
			t.Fatalf("replan = %+v\n%s", p.Changes, doc)
		}
	}
	lower := onlyChange(t, planFor(t, f, strings.Replace(extrasDoc, `"require"`, `"off"`, 1), Options{}))
	if !strings.Contains(lower.Reason, "lowers the pre-deploy snapshot") {
		t.Fatalf("change = %+v", lower)
	}
}

func TestPruneKeepsUndeclaredVaultReference(t *testing.T) {
	f, _ := extrasFake()
	opts := Options{Prune: true, Source: "git"}
	doc := vaultOrderHead + "      A: b\n"
	applyAll(t, f, doc, opts)
	f.apps["web"]["vault_env"] = map[string]any{"OLD": map[string]any{"path": "kv/old", "key": "k"}}
	f.writes = nil
	out := applyAll(t, f, strings.Replace(doc, "A: b", "A: c", 1), opts)
	if !out.OK() {
		t.Fatalf("apply = %+v", out.Results)
	}
	for _, w := range f.writes {
		if strings.HasPrefix(w, "DELETE") {
			t.Fatalf("prune removed a reference the files never declared: %v", f.writes)
		}
	}
}

func TestDatabasePlacement(t *testing.T) {
	const doc = "version: 1\nkind: Database\nmetadata: {name: main-db}\nspec: {engine: postgres, version: \"16\", placement: {node: worker-2}}\n"
	f := newFake()
	addNodes(f, "worker-1", "worker-2")
	if out := applyAll(t, f, doc, Options{}); !out.OK() || f.dbs["main-db"]["node_id"] != "n2" {
		t.Fatalf("db = %v", f.dbs["main-db"])
	}
	exp, err := Export(context.Background(), f, ExportOptions{})
	if err != nil || !strings.Contains(exp.Join(), "node: worker-2") {
		t.Fatalf("export: %v\n%s", err, exp.Join())
	}
	if p := planFor(t, f, exp.Join(), Options{}); p.Pending() || p.Summary.Error > 0 {
		t.Fatalf("plan of the export = %+v", p.Changes)
	}
	if c := onlyChange(t, planFor(t, f, strings.Replace(doc, "worker-2", "worker-1", 1), Options{})); c.Code != CodeImmutableField {
		t.Fatalf("move = %+v", c)
	}
	if c := onlyChange(t, planFor(t, f, strings.Replace(doc, "worker-2", "nope", 1), Options{})); c.Code != CodeInvalidDocument {
		t.Fatalf("unknown node = %+v", c)
	}
}

func TestSnapshotTargetSwapIsMarked(t *testing.T) {
	f, snap := extrasFake()
	applyAll(t, f, extrasDoc, Options{})
	snap["target_id"] = "bt0"
	out := applyAll(t, f, extrasDoc, Options{})
	const want = "moves the pre-deploy snapshot from backup target bt0 to offsite"
	if c := onlyChange(t, out.Plan); !out.OK() || !strings.Contains(c.Reason, want) || strings.Join(out.Results[0].Weakened, "") != want {
		t.Fatalf("results = %+v", out.Results)
	}
}

func TestSnapshotRefusedBeforeAnyWrite(t *testing.T) {
	f, _ := extrasFake()
	out := applyAll(t, f, extrasDoc, Options{SnapshotAccess: func(AppTarget) error { return errors.New("no right") }})
	if c := onlyChange(t, out.Plan); c.Code != CodePermissionDenied || !c.Denied || f.writeCount() != 0 {
		t.Fatalf("change = %+v writes = %v", c, f.writes)
	}
}
