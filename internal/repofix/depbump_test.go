package repofix

import (
	"strings"
	"testing"
)

func TestPlanDepBumps(t *testing.T) {
	files := map[string]string{
		ManifestNPM: "{\n  \"dependencies\": {\n    \"lodash\": \"^4.17.1\",\n    \"odd\": \"git+https://x\"\n  }\n}\n",
		ManifestPip: "Flask==2.0.0 # web\nrequests>=2.1\n",
		ManifestGo:  "module x\n\nrequire (\n\tgolang.org/x/net v0.1.0\n\tgithub.com/a/b v1.0.0 // indirect\n)\n",
	}
	finding := func(pkg, version, fixed string) DepFinding {
		return DepFinding{ID: "CVE-" + pkg, Package: pkg, Version: version, Fixed: fixed, Severity: "high"}
	}
	got := PlanDepBumps(Source{}, "", files, []DepFinding{
		finding("lodash", "4.17.1", "5.0.0, 4.17.21"),
		finding("odd", "1.0.0", "1.0.1"),
		finding("flask", "2.0.0", "2.3.2"),
		finding("golang.org/x/net", "v0.1.0", "0.7.0"),
		finding("github.com/a/b", "v1.0.0", "1.0.1"),
	})
	want := map[string]string{"lodash": `"^4.17.21"`, "flask": "Flask==2.3.2 # web", "golang.org/x/net": "golang.org/x/net v0.7.0"}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for _, b := range got {
		if !strings.Contains(b.After, want[b.Package]) || b.Digest == "" {
			t.Errorf("%s: %q", b.Package, b.After)
		}
	}
}
