package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// deploy is a thin wrapper over the compose deploy call, pre-filled from the catalog entry.
// It is its own command, not an apps create flag, to keep apps create's flag surface small.
func runTemplates(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, templatesUsage(prog))
		return exitUsage
	}

	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, templatesUsage(prog))
		return exitOK
	case "list", "ls":
		return runTemplatesList(prog, args[1:], stdout, stderr, lookupEnv)
	case "proof":
		return runTemplatesProof(prog, args[1:], stdout, stderr, lookupEnv)
	case "compat":
		return runTemplatesCompat(prog, args[1:], stdout, stderr, lookupEnv)
	case "sources":
		return runTemplatesSources(prog, args[1:], stdout, stderr, lookupEnv)
	case "search":
		return runTemplatesSearch(prog, args[1:], stdout, stderr, lookupEnv)
	case "validate":
		return runTemplatesValidate(prog, args[1:], stdout, stderr)
	case "get":
		return runTemplatesGet(prog, args[1:], stdout, stderr, lookupEnv)
	case "show":
		return runTemplatesShow(prog, args[1:], stdout, stderr, lookupEnv)
	case "deploy":
		return runTemplatesDeploy(prog, args[1:], stdout, stderr, lookupEnv)
	case "bind":
		return runTemplatesBind(prog, args[1:], stdout, stderr, lookupEnv)
	case "reconfigure":
		return runTemplatesReconfigure(prog, args[1:], stdout, stderr, lookupEnv)
	case "install":
		return runTemplatesInstall(prog, args[1:], stdout, stderr, lookupEnv)
	case "login":
		return runTemplatesLogin(prog, args[1:], stdout, stderr, lookupEnv)
	case "import":
		return runTemplatesImport(prog, args[1:], stdout, stderr, lookupEnv)
	case "delete":
		return runTemplatesDelete(prog, args[1:], stdout, stderr, lookupEnv)
	case "star", "unstar":
		return runTemplatesStar(prog, args[0], args[1:], stdout, stderr, lookupEnv)
	case "starred", "recent":
		return runTemplatesPinned(prog, args[0], args[1:], stdout, stderr, lookupEnv)
	case "service":
		return runTemplatesService(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown templates subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, templatesUsage(prog))
		return exitUsage
	}
}

func templatesUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s templates list [--custom] [flags]               browse the curated service catalog, or --custom for your own saved templates
  %[1]s templates compat [flags]                       templates that could not install on this host, and what unlocks them
  %[1]s templates sources add|ls|sync|rm               private git sources of templates (root, off by default)
  %[1]s templates proof [--status proven|stale|failed|none]   dated live proof state of every template
  %[1]s templates search <term>... [flags]               find catalog entries by id, name, category or slogan
  %[1]s templates validate <template.yaml | dir>         check a community submission offline against the catalog rules
  %[1]s templates get <id> [flags]                     show one entry (built-in or custom), including its full compose.yaml
  %[1]s templates show <id> [flags]                      what a template needs (privileges, ports, secrets) and what Levelrail adds
  %[1]s templates deploy <id> [--name NAME] [flags]     deploy a template's compose.yaml as an app, built-in or custom
  %[1]s templates bind <id> --database NAME [--name NAME]   install with its own login and database on a running database
  %[1]s templates reconfigure <app> [--env K=V] [--domain SVC=HOST] [--dry-run]   change an installed template's settings
  %[1]s templates install <id|source/name> [--name NAME] [--env K=V] [--domain SVC=HOST]   install a manifest template with its settings (--protect schedules backups, --dry-run lists them)
  %[1]s templates login <app> [--reveal] [--key NAME] [--release]   address, health and sign-in of an installed template, and whether it is still closed for setup
  %[1]s templates import <file | -> [--id ID] [--name NAME] [--description TEXT] [flags]   save a compose file as a custom template
  %[1]s templates delete <id> [flags]                    delete a custom template (see "apps save-as-template")
  %[1]s templates star|unstar <id>... [flags]            star templates for your account, or remove the star
  %[1]s templates starred | recent [flags]               list your starred templates, or the ones you last used
  %[1]s templates service <list|show|validate|install|deploy>   server side catalog verbs; "templates service -h" for details

"deploy" defaults the app name to <id>; pass --name to deploy under a
different name (e.g. deploying the same template twice). A custom
template id works with every one of these the same as a built-in one,
except "delete": only a custom template can be deleted, the built-in
catalog is read-only.

Run "%[1]s templates <subcommand> -h" for a subcommand's own flags.
`, prog)
}

func runTemplatesList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "templates list", "print the result as a JSON array to stdout and nothing else", stderr)
	var custom bool
	fs.BoolVar(&custom, "custom", false, "list your own saved templates (apps save-as-template) instead of the built-in catalog")
	var verifiedOnly bool
	fs.BoolVar(&verifiedOnly, "verified", false, "only list templates that passed the last live smoke run")
	var licenseClass, arch string
	fs.StringVar(&licenseClass, "license-class", "", "only templates with this license class: permissive, copyleft, network-copyleft, source-available or proprietary")
	fs.StringVar(&arch, "arch", "", "only templates whose images support this architecture: amd64 or arm64")
	var category string
	fs.StringVar(&category, "category", "", "only templates in this category (case-insensitive, see the CATEGORY column)")
	var tag string
	fs.StringVar(&tag, "tag", "", "only templates carrying this tag (a lowercase slug, see \"templates get\")")
	var needsDomain string
	fs.StringVar(&needsDomain, "needs-domain", "", "true: only templates that need a domain; false: only templates that work on a bare IP")
	var hideDeprecated bool
	fs.BoolVar(&hideDeprecated, "hide-deprecated", false, "leave out deprecated templates (they are listed, marked, by default)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s templates list [--custom] [--verified] [--license-class C] [--arch A] [--category NAME] [--tag TAG] [--hide-deprecated] [--needs-domain true|false] [flags]\n\nLists every entry in the curated service catalog, without each entry's\ncompose body (see \"templates get\"). --custom lists your own saved\ntemplates instead.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	if custom {
		result, err := client.ListCustomTemplates(context.Background())
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("list custom templates: %w", err))
		}
		return writeScheduledTaskResult(stdout, stderr, of, result, func() { printCustomTemplatesTable(stdout, result) })
	}

	result, err := client.ListServiceTemplatesFiltered(context.Background(), apiclient.TemplateListFilter{LicenseClass: licenseClass, Arch: arch, HideDeprecated: hideDeprecated, NeedsDomain: needsDomain, Tag: tag})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list service templates: %w", err))
	}
	if verifiedOnly {
		kept := result[:0]
		for _, t := range result {
			if t.Verified {
				kept = append(kept, t)
			}
		}
		result = kept
	}
	if category != "" {
		kept := result[:0]
		for _, t := range result {
			if strings.EqualFold(t.Category, category) {
				kept = append(kept, t)
			}
		}
		result = kept
	}
	sourceOf := map[string]string{}
	if category == "" && !verifiedOnly {
		result, sourceOf = withSourceTemplates(context.Background(), client, result)
	}
	return writeScheduledTaskResult(stdout, stderr, of, result, func() { printTemplatesTableWithSource(stdout, result, sourceOf) })
}

// withSourceTemplates appends approved private-source entries. It is best effort:
// sources are root only, so a caller without root just sees the built-ins.
func withSourceTemplates(ctx context.Context, client *apiclient.Client, built []serviceTemplateListItem) ([]serviceTemplateListItem, map[string]string) {
	sourceOf := map[string]string{}
	srcs, err := client.ListTemplateSources(ctx)
	if err != nil {
		return built, sourceOf
	}
	for _, s := range srcs {
		entries, err := client.ListTemplateSourceEntries(ctx, s.Name)
		if err != nil {
			continue
		}
		for _, e := range entries {
			name := e.Name
			if e.Review == "needs_review" {
				name += " [needs review]"
			}
			built = append(built, serviceTemplateListItem{ID: e.ID, Name: name})
			sourceOf[e.ID] = s.Name
		}
	}
	return built, sourceOf
}

func printTemplatesTable(out io.Writer, templates []serviceTemplateListItem) {
	printTemplatesTableWithSource(out, templates, nil)
}

// printTemplatesTableWithSource adds a SOURCE column only when a private source contributed rows.
func printTemplatesTableWithSource(out io.Writer, templates []serviceTemplateListItem, sourceOf map[string]string) {
	if len(templates) == 0 {
		_, _ = fmt.Fprintln(out, "no templates")
		return
	}
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	prefix, head := func(string) string { return "" }, ""
	if len(sourceOf) > 0 {
		head = "SOURCE\t"
		prefix = func(id string) string {
			if s, ok := sourceOf[id]; ok {
				return s + "\t"
			}
			return "built-in\t"
		}
	}
	_, _ = fmt.Fprintln(tw, head+"ID\tNAME\tCATEGORY\tLICENSE\tTRUST\tRAM\tGPU\tVERIFIED\tDOMAIN\tUPDATED\tSLOGAN")
	for _, t := range templates {
		_, _ = fmt.Fprintf(tw, prefix(t.ID)+"%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", t.ID, t.Name+deprecatedMark(t.TemplateFacts)+previewMark(t.TemplateFacts), t.Category, licenseColumn(t.License), trustColumn(t.Trust), formatRecommendedMemory(t.RecommendedMemoryBytes), gpuColumn(t.RequiresGPU), verifiedColumn(t.Verified), domainColumn(t.NeedsDomain), dashIfEmpty(t.UpdatedAt), t.Slogan)
	}
	_ = tw.Flush()
}

func deprecatedMark(f apiclient.TemplateFacts) string {
	if f.Status == "deprecated" || f.Status == "yanked" {
		return " [" + f.Status + "]"
	}
	return ""
}

// previewMark flags an entry with no real-engine pass yet; it stays installable.
func previewMark(f apiclient.TemplateFacts) string {
	if f.Preview {
		return " [preview]"
	}
	return ""
}

// An unknown license prints nothing, never a guess.
func licenseColumn(l *apiclient.TemplateLicense) string {
	if l == nil || l.Class == "" {
		return "-"
	}
	return l.Class
}

func trustColumn(t *apiclient.TemplateTrust) string {
	if t == nil || t.Level == "" {
		return "-"
	}
	return t.Level
}

func domainColumn(needs bool) string {
	if needs {
		return "required"
	}
	return "-"
}

func verifiedColumn(v bool) string {
	if v {
		return "yes"
	}
	return "-"
}

func gpuColumn(requires bool) string {
	if requires {
		return "nvidia"
	}
	return "-"
}

// The recommended memory is a static pre-deploy advisory, not checked against any node's free memory.
func formatRecommendedMemory(bytes int64) string {
	if bytes <= 0 {
		return "-"
	}
	const gib = 1024 * 1024 * 1024
	if bytes < gib {
		return fmt.Sprintf("~%d MiB", (bytes+1<<19)>>20)
	}
	return fmt.Sprintf("~%.0f GiB", float64(bytes)/gib)
}

func runTemplatesGet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "templates get", "print the template as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s templates get <id> [flags]\n\nShows one catalog entry, including its full compose.yaml body.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}

	client, id, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "templates get", "template id"}, lookupEnv)
	if !ok {
		return exitCode
	}

	template, err := client.GetServiceTemplate(context.Background(), id)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get service template %q: %w", id, err))
	}

	return writeScheduledTaskResult(stdout, stderr, of, template, func() { printTemplateDetailHuman(stdout, template) })
}

func printTemplateDetailHuman(out io.Writer, t serviceTemplateDetail) {
	_, _ = fmt.Fprintf(out, "id:                %s\n", t.ID)
	_, _ = fmt.Fprintf(out, "name:              %s\n", t.Name)
	_, _ = fmt.Fprintf(out, "category:          %s\n", t.Category)
	if t.Manifest != nil && len(t.Manifest.Tags) > 0 {
		_, _ = fmt.Fprintf(out, "tags:              %s\n", strings.Join(t.Manifest.Tags, ", "))
	}
	_, _ = fmt.Fprintf(out, "slogan:            %s\n", t.Slogan)
	_, _ = fmt.Fprintf(out, "documentation_url: %s\n", t.DocumentationURL)
	if t.Description != "" && t.Description != t.Slogan {
		_, _ = fmt.Fprintf(out, "description:\n  %s\n", strings.ReplaceAll(t.Description, "\n", "\n  "))
	}
	if t.RecommendedMemoryBytes > 0 {
		_, _ = fmt.Fprintf(out, "recommended_ram:   %s (working set; a deploy applies a higher container limit for peaks, see apps get)\n", formatRecommendedMemory(t.RecommendedMemoryBytes))
	}
	printTemplateFacts(out, t.TemplateFacts)
	if m := t.ManagedDatabase; m != nil {
		_, _ = fmt.Fprintf(out, "managed_database:  %s %s can replace the %q service (templates install --managed-database)\n", m.Engine, m.Version, m.Service)
	}
	_, _ = fmt.Fprintln(out, "compose:")
	_, _ = fmt.Fprintln(out, t.Compose)
}

func runTemplatesDeploy(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "templates deploy", "print the full deploy result as JSON to stdout and nothing else", stderr)
	var nameFlag string
	fs.StringVar(&nameFlag, "name", "", "app name to deploy under (default: the template id)")
	wf := bindStackWaitFlags(fs)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s templates deploy <id> [--name NAME] "+stackWaitUsage+" [flags]\n\nFetches a catalog entry's compose.yaml and deploys it as an app, one\nmember service per compose service (the same call \"apps deploy-compose\"\nmakes).\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	id, ok := requireOneArg(fs, stderr, prog, "templates deploy", "template id")
	if !ok {
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	template, err := client.GetServiceTemplate(context.Background(), id)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get service template %q: %w", id, err))
	}

	if template.RequiresConfiguration {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("template %q needs settings before it can deploy. Use: %s templates install %s --env KEY=VALUE (see the template's description for the settings)", id, prog, id))
	}

	name := nameFlag
	if name == "" {
		name = template.ID
	}

	if err := wf.snapshot(client, name); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	result, err := client.DeployComposeFromTemplate(context.Background(), name, []byte(template.Compose), template.ID)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("deploy template %q as app %q: %w", id, name, err))
	}

	human := func() {
		printComposeDeployResultHuman(stdout, result)
		for _, n := range result.Notices {
			_, _ = fmt.Fprintf(stdout, "%s: %s\n", n.Level, n.Message)
		}
		printTemplateSetup(stdout, prog, result.AppID, result.Setup)
	}
	if *wf.on {
		return renderStackWait(client, wf, result.Services, result, of, jsonOut, stdout, stderr, lookupEnv, human)
	}
	return writeScheduledTaskResult(stdout, stderr, of, result, human)
}

func printCustomTemplatesTable(out io.Writer, templates []customTemplateListItem) {
	if len(templates) == 0 {
		_, _ = fmt.Fprintln(out, "no custom templates (see \"apps save-as-template\")")
		return
	}
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tNAME\tSOURCE_APP\tNEEDS_CONFIG\tDESCRIPTION")
	for _, t := range templates {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%t\t%s\n", t.ID, t.Name, t.SourceApp, t.RequiresConfiguration, t.Description)
	}
	_ = tw.Flush()
}

// Only operator-defined templates can be deleted; built-in catalog ids return 404 like unknown ids.
func runTemplatesDelete(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "templates delete", "print {\"deleted\": true} as JSON to stdout on success and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s templates delete <id> [flags]\n\nDeletes a custom template saved via \"apps save-as-template\". The app it\nwas saved from, and any apps already deployed from it, are unaffected.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	id, ok := requireOneArg(fs, stderr, prog, "templates delete", "template id")
	if !ok {
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	if err := client.DeleteCustomTemplate(context.Background(), id); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("delete custom template %q: %w", id, err))
	}

	if err := renderResult(stdout, of.Format, of.Query, map[string]bool{"deleted": true}, func() {
		_, _ = fmt.Fprintf(stdout, "template %q deleted\n", id)
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

// printTemplateFacts prints the marketplace facts. A verification line says only that a smoke run passed for that tag.
func printTemplateFacts(out io.Writer, f apiclient.TemplateFacts) {
	if l := f.License; l != nil && l.SPDX != "" {
		line := l.SPDX
		if l.Class != "" {
			line += " (" + l.Class + ")"
		}
		if l.URL != "" {
			line += " " + l.URL
		}
		_, _ = fmt.Fprintf(out, "license:           %s\n", line)
	}
	if f.Listing != nil && f.Listing.By != "" {
		by := f.Listing.By
		if f.Listing.VendorOrg != "" {
			by += " (" + f.Listing.VendorOrg + ")"
		}
		_, _ = fmt.Fprintf(out, "listed_by:         %s\n", by)
	}
	if f.Trust != nil && f.Trust.Level != "" {
		_, _ = fmt.Fprintf(out, "trust:             %s\n", f.Trust.Level)
	}
	if v := f.Verification; v != nil && v.Tag != "" {
		_, _ = fmt.Fprintf(out, "verification:      smoke passed for image tag %s on %s\n", v.Tag, strings.Join(v.Arches, ", "))
	}
	if f.Status == "deprecated" || f.Status == "yanked" {
		line := f.Status
		if f.StatusReason != "" {
			line += ": " + f.StatusReason
		}
		if f.ReplacedBy != "" {
			line += " (replaced by " + f.ReplacedBy + ")"
		}
		_, _ = fmt.Fprintf(out, "status:            %s\n", line)
	}
}
