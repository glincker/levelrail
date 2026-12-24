package main

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// pinnedTemplate is one starred or recent template. Missing marks an id no longer in the catalog.
type pinnedTemplate struct {
	ID       string `json:"id"`
	Name     string `json:"name,omitempty"`
	Category string `json:"category,omitempty"`
	Starred  bool   `json:"starred"`
	Missing  bool   `json:"missing,omitempty"`
}

func templatesFavoritesUsage(prog, verb string) string {
	// ref: f83f6c4774a5
	switch verb {
	case "star":
		return fmt.Sprintf("Usage:\n  %[1]s templates star <id>... [flags]\n\nStars templates for your account. The dashboard shows the same stars.\nSee them with \"%[1]s templates starred\".\n", prog)
	case "unstar":
		return fmt.Sprintf("Usage:\n  %[1]s templates unstar <id>... [flags]\n\nRemoves the star from templates. Nothing that is deployed changes.\n", prog)
	case "recent":
		return fmt.Sprintf("Usage:\n  %[1]s templates recent [flags]\n\nLists the templates you last deployed from the dashboard, newest first.\n", prog)
	default:
		return fmt.Sprintf("Usage:\n  %[1]s templates starred [flags]\n\nLists the templates you starred, here or in the dashboard.\n", prog)
	}
}

// runTemplatesStar handles star and unstar, which differ only in the direction of the change.
func runTemplatesStar(prog, verb string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "templates "+verb, "print the starred template ids as a JSON array", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, templatesFavoritesUsage(prog, verb))
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	ids := fs.Args()
	if len(ids) == 0 {
		_, _ = fmt.Fprint(stderr, templatesFavoritesUsage(prog, verb))
		return exitUsage
	}

	ctx := context.Background()
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	doc, err := client.GetTemplateFavorites(ctx)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("read starred templates: %w", err))
	}
	if verb == "star" {
		known, cerr := templateNames(ctx, client)
		if cerr != nil {
			return reportError(stdout, stderr, jsonOut, cerr)
		}
		for _, id := range ids {
			if _, found := known[id]; !found {
				return reportError(stdout, stderr, jsonOut, newValidationError("no template %q, find one with \"%s templates search\"", id, prog))
			}
			if !slices.Contains(doc.Favorites, id) {
				doc.Favorites = append(doc.Favorites, id)
			}
		}
	} else {
		for _, id := range ids {
			if !slices.Contains(doc.Favorites, id) {
				return reportError(stdout, stderr, jsonOut, newValidationError("template %q is not starred", id))
			}
		}
		doc.Favorites = slices.DeleteFunc(doc.Favorites, func(id string) bool { return slices.Contains(ids, id) })
	}
	saved, err := client.SetTemplateFavorites(ctx, doc)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("save starred templates: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, saved.Favorites, func() {
		_, _ = fmt.Fprintf(stdout, "%sred %s\n", verb, strings.Join(ids, ", "))
	})
}

// runTemplatesPinned lists the starred templates, or the recently used ones.
func runTemplatesPinned(prog, verb string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "templates "+verb, "print the result as a JSON array to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, templatesFavoritesUsage(prog, verb))
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if fs.NArg() > 0 {
		_, _ = fmt.Fprint(stderr, templatesFavoritesUsage(prog, verb))
		return exitUsage
	}

	ctx := context.Background()
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	doc, err := client.GetTemplateFavorites(ctx)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("read %s templates: %w", verb, err))
	}
	ids := doc.Favorites
	if verb == "recent" {
		ids = doc.Recent
	}
	rows := make([]pinnedTemplate, 0, len(ids))
	if len(ids) > 0 {
		known, cerr := templateNames(ctx, client)
		if cerr != nil {
			return reportError(stdout, stderr, jsonOut, cerr)
		}
		for _, id := range ids {
			row, found := known[id]
			row.ID, row.Missing = id, !found
			row.Starred = slices.Contains(doc.Favorites, id)
			rows = append(rows, row)
		}
	}
	return writeScheduledTaskResult(stdout, stderr, of, rows, func() {
		if len(rows) == 0 {
			if verb == "recent" {
				_, _ = fmt.Fprintln(stdout, "no recently used templates")
				return
			}
			_, _ = fmt.Fprintf(stdout, "no starred templates, add one with \"%s templates star <id>\"\n", prog)
			return
		}
		tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "ID\tNAME\tCATEGORY\tSTARRED")
		for _, r := range rows {
			name, star := r.Name, "no"
			if r.Missing {
				name = "(no longer in the catalog)"
			}
			if r.Starred {
				star = "yes"
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", r.ID, name, dashIfEmpty(r.Category), star)
		}
		_ = tw.Flush()
	})
}

// templateNames maps every built-in and saved template id to its display fields.
func templateNames(ctx context.Context, client *apiclient.Client) (map[string]pinnedTemplate, error) {
	built, err := client.ListServiceTemplatesFiltered(ctx, apiclient.TemplateListFilter{})
	if err != nil {
		return nil, fmt.Errorf("list service templates: %w", err)
	}
	custom, err := client.ListCustomTemplates(ctx)
	if err != nil {
		return nil, fmt.Errorf("list custom templates: %w", err)
	}
	out := make(map[string]pinnedTemplate, len(built)+len(custom))
	for _, t := range built {
		out[t.ID] = pinnedTemplate{Name: t.Name, Category: t.Category}
	}
	for _, t := range custom {
		out[t.ID] = pinnedTemplate{Name: t.Name, Category: "custom"}
	}
	return out, nil
}
