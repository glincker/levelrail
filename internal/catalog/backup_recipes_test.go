package catalog

import (
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/compose"
)

func TestBackupRecipes_MatchTheirTemplates(t *testing.T) {
	kinds := []string{"cache", "thumbnails", "transcodes", "logs"}
	steps := []string{"immich_jobs", "nextcloud_maintenance", "nextcloud_previews"}
	for id, volumes := range backupRecipes() {
		tpl, ok := TemplateByID(id)
		if !ok {
			t.Errorf("recipe for %q: not in the catalog", id)
			continue
		}
		f, err := compose.Parse([]byte(tpl.Compose))
		if err != nil {
			t.Fatalf("%s: %v", id, err)
		}
		for volume, r := range volumes {
			// Hooks run in the container that owns the volume, so it must be exactly one.
			owners := 0
			for _, svc := range f.Services {
				for _, v := range svc.Volumes {
					if v.Name == volume {
						owners++
					}
				}
			}
			if owners != 1 {
				t.Errorf("%s/%s is mounted by %d services, want 1", id, volume, owners)
			}
			// A pre-hook without its counterpart would leave the app in the state it set.
			if (r.PreHook == "") != (r.PostHook == "") {
				t.Errorf("%s/%s: hooks must come as a pair", id, volume)
			}
			if r.SqlitePath != "" && !r.Pause {
				t.Errorf("%s/%s: a live SQLite file needs pause", id, volume)
			}
			for _, e := range r.Excludes {
				if !slices.Contains(kinds, e.Kind) {
					t.Errorf("%s/%s: unknown kind %q", id, volume, e.Kind)
				}
			}
			for _, s := range r.AfterRestore {
				if !slices.Contains(steps, s) {
					t.Errorf("%s/%s: unknown after_restore step %q", id, volume, s)
				}
			}
		}
	}
	if _, ok := BackupRecipeFor("immich", "immich_db_data"); ok {
		t.Error("a database volume must not have a recipe")
	}
}
