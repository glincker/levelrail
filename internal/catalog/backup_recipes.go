package catalog

import (
	_ "embed"
	"encoding/json"
	"sync"
)

//go:embed backup_recipes.json
var backupRecipesJSON []byte

// BackupExclude is one path a volume's backups can leave out. Kind is a stable
// code the dashboard maps to translated copy.
type BackupExclude struct {
	Path string `json:"path"`
	Kind string `json:"kind"`
}

// BackupRecipe is what a template knows about backing up one of its volumes.
// It is only ever offered: the hooks run inside the app container, so a person applies it.
type BackupRecipe struct {
	Excludes []BackupExclude `json:"excludes,omitempty"`
	// SqlitePath names the database Pause protects. It is shown, never saved as the
	// schedule's own sqlite_path, which would back up that one file only.
	SqlitePath string `json:"sqlite_path,omitempty"`
	PreHook    string `json:"pre_hook,omitempty"`
	PostHook   string `json:"post_hook,omitempty"`
	Pause      bool   `json:"pause,omitempty"`
	// AfterRestore lists codes for steps the app needs after a restore.
	AfterRestore []string `json:"after_restore,omitempty"`
}

var backupRecipes = sync.OnceValue(func() map[string]map[string]BackupRecipe {
	var m map[string]map[string]BackupRecipe
	if err := json.Unmarshal(backupRecipesJSON, &m); err != nil {
		panic("catalog: backup_recipes.json: " + err.Error())
	}
	return m
})

// BackupRecipeFor returns the recipe of one volume of a template, by the volume's name in its compose file.
func BackupRecipeFor(templateID, volume string) (BackupRecipe, bool) {
	// ref: 29622c30ec13
	r, ok := backupRecipes()[templateID][volume]
	return r, ok
}
