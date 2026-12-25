package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// recipeStepText is the CLI copy for the after_restore codes of internal/catalog/backup_recipes.json.
var recipeStepText = map[string]string{
	"immich_jobs":           "run the thumbnail and video transcoding jobs for all assets on the Immich jobs page",
	"nextcloud_maintenance": "turn Nextcloud maintenance mode off, because the backup was taken while it was on",
	"nextcloud_previews":    "run occ files:scan-app-data so Nextcloud builds its previews again",
}

// parseRecipeFlag reads APP/VOLUME=FINGERPRINT.
func parseRecipeFlag(v string) (apiclient.BackupProtectRecipe, error) {
	// ref: 00b1b3648876
	resource, fingerprint, _ := strings.Cut(v, "=")
	app, volume, _ := strings.Cut(resource, "/")
	if app == "" || volume == "" || fingerprint == "" {
		return apiclient.BackupProtectRecipe{}, newValidationError("--recipe must be APP/VOLUME=FINGERPRINT, as --dry-run prints it")
	}
	return apiclient.BackupProtectRecipe{AppName: app, Name: volume, Fingerprint: fingerprint}, nil
}

// runBackupsVolumesRecipe implements "backups volumes recipe": show first, then apply what was shown.
func runBackupsVolumesRecipe(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c := newProtectionCmd(prog, "backups volumes recipe", backupsVolumesUsage(prog), stdout, stderr, lookupEnv)
	var apply string
	c.fs.StringVar(&apply, "apply", "", "apply the recipe with this fingerprint, as printed without the flag")
	rest, exit, ok := c.parse(args, 2)
	if !ok {
		return exit
	}
	ctx, name := context.Background(), rest[0]+"/"+rest[1]
	p, err := c.client.GetVolumeBackupPolicy(ctx, rest[0], rest[1])
	if err != nil {
		return c.fail(fmt.Errorf("backup recipe of %s: %w", name, err))
	}
	rec := p.Recipe
	if rec == nil {
		return c.fail(fmt.Errorf("backup recipe of %s: %w", name, errors.New("there is no recipe for this volume")))
	}
	if apply == "" {
		return c.render(rec, func() {
			printBackupRecipe(stdout, *rec)
			switch rec.State {
			case "available":
				_, _ = fmt.Fprintf(stdout, "\nnothing changed. To apply exactly this: %s backups volumes recipe %s %s --apply %s\n", prog, rest[0], rest[1], rec.Fingerprint)
			case "applied":
				_, _ = fmt.Fprintln(stdout, "\nalready applied")
			default:
				_, _ = fmt.Fprintln(stdout, "\napplying it needs the write:sensitive ability on this app")
			}
		})
	}
	if rec.Proposed == nil {
		return c.fail(fmt.Errorf("backup recipe of %s: %w", name, errors.New("applying it needs the write:sensitive ability on this app")))
	}
	if apply != rec.Fingerprint {
		return c.fail(newValidationError("the recipe or the backup policy changed since it was shown; run the command without --apply and review it again"))
	}
	p.Excludes, p.PreHook, p.PostHook, p.Quiesce, p.Recipe = &rec.Proposed.Excludes, rec.Proposed.PreHook, rec.Proposed.PostHook, rec.Proposed.Quiesce, nil
	out, err := c.client.SetVolumeBackupPolicy(ctx, rest[0], rest[1], p)
	if err != nil {
		return c.fail(fmt.Errorf("apply backup recipe of %s: %w", name, err))
	}
	return c.render(out, func() {
		_, _ = fmt.Fprintf(stdout, "applied the %s recipe to %s\n", rec.TemplateName, name)
		printBackupRecipe(stdout, *rec)
	})
}

func printBackupRecipe(out io.Writer, rec apiclient.BackupRecipe) {
	_, _ = fmt.Fprintf(out, "%s backup recipe\n", rec.TemplateName)
	for _, e := range rec.Excludes {
		_, _ = fmt.Fprintf(out, "  leaves out %s (%s)\n", e.Path, e.Kind)
	}
	if rec.HooksKept {
		_, _ = fmt.Fprintln(out, "  keeps your own hooks; the recipe's commands below are not used")
	}
	if rec.PreHook != "" {
		_, _ = fmt.Fprintf(out, "  runs in the app container before each backup: %s\n", rec.PreHook)
	}
	if rec.PostHook != "" {
		_, _ = fmt.Fprintf(out, "  runs in the app container after each backup:  %s\n", rec.PostHook)
	}
	if rec.Pause {
		_, _ = fmt.Fprintln(out, "  pauses the app while the archive streams")
	}
	if rec.SqlitePath != "" {
		_, _ = fmt.Fprintf(out, "  SQLite database kept consistent by the pause: %s\n", rec.SqlitePath)
	}
	for _, s := range rec.AfterRestore {
		text := recipeStepText[s]
		if text == "" {
			text = s
		}
		_, _ = fmt.Fprintf(out, "  after a restore: %s\n", text)
	}
}

// printProtectRecipes lists the recipes a protect plan offers, or what became of the requested ones.
func printProtectRecipes(out io.Writer, res apiclient.BackupProtectReport) {
	for _, it := range res.Items {
		who := it.AppName + "/" + it.Name
		switch {
		case it.RecipeStatus != "":
			detail := it.RecipeReason
			if it.RecipeApprovalID != "" {
				detail += " (approval " + it.RecipeApprovalID + ")"
			}
			_, _ = fmt.Fprintf(out, "recipe for %s: %s %s\n", who, it.RecipeStatus, detail)
		case it.Recipe != nil && !res.Applied:
			_, _ = fmt.Fprintf(out, "\n%s: ", who)
			printBackupRecipe(out, *it.Recipe)
			_, _ = fmt.Fprintf(out, "  to apply it, add: --recipe %s=%s\n", who, it.Recipe.Fingerprint)
		}
	}
}
