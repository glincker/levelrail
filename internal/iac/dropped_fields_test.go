package iac

import (
	"fmt"
	"strings"
	"testing"
)

func TestUpdateKeepsLimitsADocumentCannotExpress(t *testing.T) {
	f := newFake()
	applyAll(t, f, fixture, Options{Secrets: map[string]string{"API_KEY": "k", "DB_PASSWORD": "p"}})
	f.apps["web"]["resources"] = map[string]any{"shm_size_bytes": 268435456, "io_read_bps": 1000, "io_write_bps": 2000, "net_mbit": 100}
	f.apps["web"]["health"] = map[string]any{"self_heal_off": true}

	applyAll(t, f, strings.Replace(fixture, "1.2.3", "1.3.0", 1), Options{})

	res, _ := f.apps["web"]["resources"].(map[string]any)
	for _, k := range []string{"shm_size_bytes", "io_read_bps", "io_write_bps", "net_mbit"} {
		if res[k] == nil {
			t.Errorf("update dropped resources.%s: %v", k, res)
		}
	}
	health, _ := f.apps["web"]["health"].(map[string]any)
	if fmt.Sprint(health["self_heal_off"]) != "true" {
		t.Errorf("update dropped the self-heal choice: %v", health)
	}
}

func TestIgnoredServiceKeysWarnAndStillApply(t *testing.T) {
	head := "version: 1\nkind: App\nmetadata: {name: web}\nspec:\n  service:\n    build: {type: image, image: x}\n    port: 80\n"
	for key, line := range map[string]string{
		"user":            "    user: \"1000\"\n",
		"working_dir":     "    working_dir: /srv\n",
		"dependsOn":       "    dependsOn: [db]\n",
		"health.selfHeal": "    health: {selfHeal: false}\n",
	} {
		f := newFake()
		p := planFor(t, f, head+line, Options{})
		if p.Summary.Error != 0 || p.Summary.Create != 1 {
			t.Fatalf("%s: plan = %+v", key, p)
		}
		if note := IgnoredFieldsNote(p); !strings.Contains(note, key) {
			t.Errorf("%s is not named in the warning: %q", key, note)
		}
		applyAll(t, f, head+line, Options{})
		if note := IgnoredFieldsNote(planFor(t, f, head+line, Options{})); !strings.Contains(note, key) {
			t.Errorf("%s warning is lost once nothing changes: %q", key, note)
		}
	}
}
