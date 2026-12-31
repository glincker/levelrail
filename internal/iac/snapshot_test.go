package iac

import (
	"strings"
	"testing"
)

func snapshotApp(image, env string) []ExportFile {
	return []ExportFile{{Name: "app-web.yaml", Kind: KindApp, Content: "version: 1\nkind: App\nmetadata:\n  name: web\nspec:\n  image: " + image + "\n" + env}}
}

func TestSnapshotDiffFiles(t *testing.T) {
	t.Parallel()
	diff, err := DiffFiles(snapshotApp("a:1", ""), snapshotApp("a:2", ""), nil)
	if err != nil || len(diff) != 1 || diff[0].Op != DiffChanged || diff[0].Name != "web" || len(diff[0].Fields) != 1 {
		t.Fatalf("changed: %+v %v", diff, err)
	}
	diff, err = DiffFiles(snapshotApp("a:1", ""), nil, nil)
	if err != nil || len(diff) != 1 || diff[0].Op != DiffRemoved {
		t.Fatalf("removed: %+v %v", diff, err)
	}
}

func TestSnapshotEnvPlaceholders(t *testing.T) {
	t.Parallel()
	then := snapshotApp("a:1", "  env:\n    GONE: ${{ env.GONE }}\n    KEPT: ${{ env.KEPT }}\n    REF:\n      secretRef: REF\n")
	now := snapshotApp("a:2", "  env:\n    KEPT: ${{ env.KEPT }}\n")
	stripped, err := StripEnvPlaceholders(then)
	if err != nil || strings.Contains(stripped[0].Content, "${{") || !strings.Contains(stripped[0].Content, "secretRef: REF") {
		t.Fatalf("stripped: %v %s", err, stripped[0].Content)
	}
	missing, err := MissingEnv(then, now)
	got := missing[ResourceRef{Kind: KindApp, Name: "web"}]
	if err != nil || len(got) != 1 || got[0] != "GONE" {
		t.Fatalf("missing env: %v %v", missing, err)
	}
}
