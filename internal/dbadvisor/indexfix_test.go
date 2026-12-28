package dbadvisor

import (
	"strings"
	"testing"
)

func TestIndexFixScripts(t *testing.T) {
	got := CreateIndexScript("public", `a"b`, "i", []string{"x", "y"})
	want := `CREATE INDEX CONCURRENTLY "i" ON "public"."a""b" ("x", "y");` + "\n"
	if got != want {
		t.Errorf("create = %q, want %q", got, want)
	}
	if s := IndexDefScript("public", "x' OR '1"); !strings.Contains(s, "'x'' OR ''1'") {
		t.Errorf("index name is not quoted: %q", s)
	}
	back, err := RecreateIndexScript("CREATE INDEX i ON public.t USING btree (x)")
	if err != nil || back != "CREATE INDEX CONCURRENTLY i ON public.t USING btree (x);\n" {
		t.Errorf("recreate = %q, %v", back, err)
	}
	if _, err := RecreateIndexScript("DROP TABLE t"); err == nil {
		t.Error("recreate accepted a statement that is not CREATE INDEX")
	}
	if n := IndexName(strings.Repeat("t", 80), []string{"c"}); len(n) != maxIdentifier {
		t.Errorf("name length = %d", len(n))
	}
}

func TestParseIndexInfo(t *testing.T) {
	info, ok := ParseIndexInfo("\"CREATE INDEX i ON t (a, b)\",0,1,1\n")
	if !ok || info.Protected || !info.Valid || !info.Used || info.Definition != "CREATE INDEX i ON t (a, b)" {
		t.Errorf("info = %+v, %v", info, ok)
	}
	if _, ok := ParseIndexInfo(""); ok {
		t.Error("empty output reported an index")
	}
}
