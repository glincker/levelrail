package iac

import (
	"strings"
	"testing"
)

func TestAssignProjectFillsOnlyUnassignedResources(t *testing.T) {
	in := "kind: App\nmetadata:\n  name: web\nspec:\n  service: {}\n---\nkind: Database\nmetadata:\n  name: main\nspec:\n  project: other\n"
	out, changed, err := AssignProject([]byte(in), "shop", nil)
	if err != nil || !changed {
		t.Fatalf("changed = %v err = %v", changed, err)
	}
	if got := string(out); strings.Count(got, "project: shop") != 1 || !strings.Contains(got, "project: other") {
		t.Errorf("out = %s, want only the app assigned", got)
	}
	if again, changed, err := AssignProject(out, "shop", nil); err != nil || changed || string(again) != string(out) {
		t.Errorf("second pass changed = %v err = %v", changed, err)
	}
}
