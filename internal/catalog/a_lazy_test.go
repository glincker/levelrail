package catalog

import (
	"sort"
	"testing"
)

// The file name sorts first so this runs before any test builds the catalog.
func TestPackageInitDoesNotBuildTemplates(t *testing.T) {
	if built {
		t.Skip("another test in this process already built the catalog")
	}
	if allTemplates != nil || compiledTemplates != nil {
		t.Fatal("catalog data exists before the first accessor call")
	}
	if built {
		t.Fatal("package init built the catalog")
	}
}

func TestTemplatesBuildOnFirstCall(t *testing.T) {
	first := Templates()
	if !built {
		t.Fatal("built probe not set after the first Templates call")
	}
	if len(first) < 600 {
		t.Fatalf("got %d templates, want at least 600 (compiled, manifests and registry)", len(first))
	}
	second := Templates()
	if &first[0] != &second[0] || len(first) != len(second) {
		t.Fatal("later calls must return the same backing data")
	}
	for _, id := range []string{"bytestash", "uptime-kuma"} {
		if _, ok := TemplateByID(id); !ok {
			t.Errorf("known id %q missing", id)
		}
	}
	if Count() != len(first) {
		t.Errorf("Count %d != len %d", Count(), len(first))
	}
}

func TestTemplatesOrderIsCompiledThenRegistryOnly(t *testing.T) {
	all := Templates()
	compiled := compiledTemplatesList()
	if len(all) < len(compiled) {
		t.Fatal("catalog shorter than its compiled part")
	}
	for i, c := range compiled {
		if all[i].ID != c.ID {
			t.Fatalf("position %d: %q, want compiled %q", i, all[i].ID, c.ID)
		}
	}
	tail := all[len(compiled):]
	if !sort.SliceIsSorted(tail, func(i, j int) bool { return tail[i].ID < tail[j].ID }) {
		t.Error("registry-only tail is not in registry load order")
	}
}
