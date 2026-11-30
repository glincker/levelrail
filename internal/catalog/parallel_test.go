package catalog

import (
	"io/fs"
	"sort"
	"testing"

	"github.com/glincker/levelrail/registry"
)

func TestForEachParallelVisitsEveryIndexOnce(t *testing.T) {
	const n = 500
	hits := make([]int, n)
	forEachParallel(n, func(i int) { hits[i]++ })
	for i, h := range hits {
		if h != 1 {
			t.Fatalf("index %d visited %d times", i, h)
		}
	}
	forEachParallel(0, func(int) { t.Fatal("no work expected") })
}

// The parallel decode must still surface every manifest and every
// registry-only entry, in the same sorted order a serial read gives.
func TestParallelCatalogLoadKeepsEveryTemplate(t *testing.T) {
	ms, err := LoadManifests(manifestFS, manifestDir)
	if err != nil {
		t.Fatal(err)
	}
	if !sort.SliceIsSorted(ms, func(i, j int) bool { return ms[i].ID < ms[j].ID }) {
		t.Fatal("manifests not sorted")
	}
	if len(manifestTemplates) != len(ms) {
		t.Fatalf("manifestTemplates %d, manifests %d", len(manifestTemplates), len(ms))
	}
	for i := range ms {
		if manifestTemplates[i].ID != ms[i].ID {
			t.Fatalf("manifestTemplates[%d] is %s, want %s", i, manifestTemplates[i].ID, ms[i].ID)
		}
	}
	sub, err := fs.Sub(registry.Templates, "templates")
	if err != nil {
		t.Fatal(err)
	}
	dirs, err := fs.ReadDir(sub, ".")
	if err != nil {
		t.Fatal(err)
	}
	var want int
	for _, d := range dirs {
		if d.IsDir() {
			want++
		}
	}
	got, err := LoadRegistryEntriesFS(sub)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != want {
		t.Fatalf("registry entries %d, folders %d", len(got), want)
	}
	have := map[string]bool{}
	for _, tpl := range Templates {
		have[tpl.ID] = true
	}
	for _, e := range got {
		if !have[e.Template.ID] {
			t.Fatalf("registry template %s missing from Templates", e.Template.ID)
		}
	}
	for _, tpl := range manifestTemplates {
		if !have[tpl.ID] {
			t.Fatalf("manifest template %s missing from Templates", tpl.ID)
		}
	}
}
