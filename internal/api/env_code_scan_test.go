package api

import (
	"testing"

	"github.com/glincker/levelrail/internal/importplan"
)

func TestEnvCodeCompare(t *testing.T) {
	defined := map[string]string{"USED": "plain", "OLD": "secret"}
	scan := importplan.EnvScan{
		Reads:     []importplan.EnvRead{{Key: "USED"}, {Key: "NEW_TOKEN", File: "a.js", Line: 2}, {Key: "PORT"}},
		Mentioned: map[string]bool{"USED": true},
	}
	got := envCodeCompare(defined, scan)
	if len(got.Missing) != 1 || got.Missing[0].Key != "NEW_TOKEN" || !got.Missing[0].Secret {
		t.Fatalf("missing = %+v", got.Missing)
	}
	if len(got.Unused) != 1 || got.Unused[0] != (envCodeUnused{Key: "OLD", Kind: "secret"}) {
		t.Fatalf("unused = %+v", got.Unused)
	}
	scan.Truncated = true
	if got := envCodeCompare(defined, scan); len(got.Unused) != 0 {
		t.Fatalf("a cut off scan must not call anything unused: %+v", got.Unused)
	}
}

func TestEnvCodeApplyInherited(t *testing.T) {
	res := envCodeCompare(map[string]string{}, importplan.EnvScan{Reads: []importplan.EnvRead{{Key: "SHARED"}, {Key: "OWN"}}})
	envCodeApplyInherited(&res, map[string]string{"SHARED": envSourceProject, "UNREAD": envSourceEnvironment})
	if len(res.Missing) != 1 || res.Missing[0].Key != "OWN" {
		t.Fatalf("missing = %+v", res.Missing)
	}
	if len(res.Inherited) != 1 || res.Inherited[0] != (envCodeInherited{Key: "SHARED", Source: envSourceProject}) {
		t.Fatalf("inherited = %+v", res.Inherited)
	}
}
