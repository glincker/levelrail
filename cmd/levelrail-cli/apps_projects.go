package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// No update route: the name is not an addressing key, and org_id has its own routes.
func runAppsProjects(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, appsProjectsUsage(prog))
		return exitUsage
	}

	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, appsProjectsUsage(prog))
		return exitOK
	case "create":
		return runAppsProjectsCreate(prog, args[1:], stdout, stderr, lookupEnv)
	case "list":
		return runAppsProjectsList(prog, args[1:], stdout, stderr, lookupEnv)
	case "get", "show":
		return runAppsProjectsGet(prog, args[1:], stdout, stderr, lookupEnv)
	case "rename":
		return runAppsProjectsRename(prog, args[1:], stdout, stderr, lookupEnv)
	case "delete":
		return runAppsProjectsDelete(prog, args[1:], stdout, stderr, lookupEnv)
	case "stop":
		return runAppsProjectsStop(prog, args[1:], stdout, stderr, lookupEnv)
	case "start":
		return runAppsProjectsStart(prog, args[1:], stdout, stderr, lookupEnv)
	case "restart":
		return runAppsProjectsRestart(prog, args[1:], stdout, stderr, lookupEnv)
	case "env-get":
		return runAppsProjectsEnvGet(prog, args[1:], stdout, stderr, lookupEnv)
	case "env-set":
		return runAppsProjectsEnvSet(prog, args[1:], stdout, stderr, lookupEnv)
	case "services":
		return runAppsProjectsServices(prog, args[1:], stdout, stderr, lookupEnv)
	case "deploy":
		return runAppsProjectsOrdered("deploy")(prog, args[1:], stdout, stderr, lookupEnv)
	case "rollback":
		return runAppsProjectsOrdered("rollback")(prog, args[1:], stdout, stderr, lookupEnv)
	case "topology":
		return runAppsProjectsTopology(prog, args[1:], stdout, stderr, lookupEnv)
	case "apps":
		return runAppsProjectsApps(prog, args[1:], stdout, stderr, lookupEnv)
	case "databases":
		return runAppsProjectsDatabases(prog, args[1:], stdout, stderr, lookupEnv)
	case "restore-point", "restore-points":
		return runAppsProjectsRestorePoints(prog, args[1:], stdout, stderr, lookupEnv)
	case "image-signing":
		return runAppsProjectsImageSigning(prog, args[1:], stdout, stderr, lookupEnv)
	case "restore-schedule":
		return runAppsProjectsRestoreSchedule(prog, args[1:], stdout, stderr, lookupEnv)
	case "groups":
		return runAppsProjectsGroups(prog, args[1:], stdout, stderr, lookupEnv)
	case "clone":
		return runAppsProjectsClone(prog, args[1:], stdout, stderr, lookupEnv)
	case "export":
		return runAppsProjectsExport(prog, args[1:], stdout, stderr, lookupEnv)
	case "import":
		return runAppsProjectsImport(prog, args[1:], stdout, stderr, lookupEnv)
	case "drill":
		return runProjectsDrill(prog, args[1:], stdout, stderr, lookupEnv)
	case "drills":
		return runProjectsDrills(prog, args[1:], stdout, stderr, lookupEnv)
	case "drill-cancel":
		return runProjectsDrillCancel(prog, args[1:], stdout, stderr, lookupEnv)
	case "drill-schedule":
		return runProjectsDrillSchedule(prog, args[1:], stdout, stderr, lookupEnv)
	case "setup-check":
		return runProjectsSetupCheck(prog, args[1:], stdout, stderr, lookupEnv)
	case "copy-setup":
		return runProjectsCopySetup(prog, args[1:], stdout, stderr, lookupEnv)
	case "repair-webhooks":
		return runProjectsRepairWebhooks(prog, args[1:], stdout, stderr, lookupEnv)
	case "backfill-default-env":
		return runAppsProjectsBackfillDefaultEnv(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown apps projects subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, appsProjectsUsage(prog))
		return exitUsage
	}
}

func appsProjectsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps projects create --name NAME [flags]        create a project
  %[1]s apps projects list [flags]                         list projects
  %[1]s apps projects get <id> [flags]                     show one project
  %[1]s apps projects rename <id> <new-name> [flags]       rename a project
  %[1]s apps projects groups <verb> ...                    folders of apps and databases (list, create, rename, move, delete, assign, unassign)
  %[1]s apps projects delete <id> [flags]                  delete a project
  %[1]s apps projects stop <id> [flags]                    stop every app and database in a project
  %[1]s apps projects start <id> [flags]                   start every app and database in a project
  %[1]s apps projects restart <id> [flags]                 restart every app in a project
  %[1]s apps projects image-signing get|set|verify <id> [flags]  image signature policy
  %[1]s apps projects env-get <id> [flags]                 show a project's shared env vars
  %[1]s apps projects env-set <id> --var KEY=VALUE [flags]   replace a project's shared env vars
  %[1]s apps projects services|deploy|rollback <id> [--apply]   service graph, ordered deploy and rollback of a project
  %[1]s apps projects topology <id> [flags]                diagram-ready graph of a project's apps, databases, and volumes
  %[1]s apps projects apps <id> [flags]                    list the apps in a project
  %[1]s apps projects databases <id> [flags]               list the databases in a project
  %[1]s apps projects export <name> [-o DIR|-] [flags]     write a project as plain docker-compose.yml, .env.example and volumes.json
  %[1]s projects export <name> --out FILE.lrx [--include-data] [--include-secrets]   write a project archive
  %[1]s projects import FILE.lrx [--plan] [--rename NAME]  create a project from an archive
  %[1]s projects drill <project> [--plan] [--wait]         prove the project comes back from its backups
  %[1]s projects drills|drill-cancel|drill-schedule <project>  drill history, cancel and cadence
  %[1]s projects setup-check <project> [--like <project>]  what a project is missing or has differently
  %[1]s projects copy-setup <from> <to> [--dry-run]        copy quotas, limits and defaults, never secrets
  %[1]s projects repair-webhooks <project> [--dry-run]     register missing or failed git webhooks again

A project groups apps and databases (move one in with "%[1]s apps
set-project" or "%[1]s databases set-project"); deleting a project
leaves its members running, simply project-less again. File a project
under an organization with "%[1]s apps organizations set-project". Its
shared env vars sit between its organization's own shared env vars and
any of its environments' shared env vars.

Run "%[1]s apps projects <subcommand> -h" for a subcommand's own flags.
`, prog)
}

func runAppsProjectsCreate(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps projects create", "print the created project as JSON to stdout and nothing else", stderr)
	var name string
	fs.StringVar(&name, "name", "", "project name (required)")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsProjectsCreateUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	if name == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--name is required"))
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	created, err := client.CreateProject(context.Background(), createProjectRequest{Name: name})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("create project %q: %w", name, err))
	}

	return writeResult(stdout, stderr, of, created, func() {
		_, _ = fmt.Fprintf(stdout, "project %q created (id %s)\n", created.Name, created.ID)
	})
}

func appsProjectsCreateUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps projects create --name NAME [flags]

Creates a new project.

Flags:
  --name string            project name (required)
  --token string           API token (default: %[2]s env var, then the credentials file)
  --api-url string        control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string        named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                     print the created project as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

func runAppsProjectsList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps projects list", "print projects as a JSON array to stdout and nothing else", stderr)
	q := fs.String("q", "", "only projects whose name contains this text")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsProjectsListUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	projects, err := client.ListProjects(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list projects: %w", err))
	}

	projects = filterItems(projects, *q != "", func(p projectResource) bool { return matchesText(*q, p.Name) })

	return writeResult(stdout, stderr, of, projects, func() { printProjectsTable(stdout, projects) })
}

func printProjectsTable(out io.Writer, projects []projectResource) {
	if len(projects) == 0 {
		_, _ = fmt.Fprintln(out, "no projects")
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tNAME\tORG_ID\tCREATED")
	for _, p := range projects {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", p.ID, p.Name, p.OrgID, p.CreatedAt)
	}
	_ = tw.Flush()
}

func appsProjectsListUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps projects list [flags]

Lists every project.

Flags:
  --q string               only projects whose name contains this text
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print projects as a JSON array to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

func runAppsProjectsGet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps projects get", "print the project as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsProjectsGetUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	id, ok := requireOneArg(fs, stderr, prog, "apps projects get", "project id")
	if !ok {
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	p, err := client.GetProject(context.Background(), id)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get project %q: %w", id, err))
	}

	return writeResult(stdout, stderr, of, p, func() {
		_, _ = fmt.Fprintf(stdout, "id:      %s\nname:    %s\norg_id:  %s\ncreated: %s\ndefault environment: %s\n", p.ID, p.Name, p.OrgID, p.CreatedAt, p.DefaultEnvironmentID)
	})
}

func appsProjectsGetUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps projects get <id> [flags]   (also: show)

Shows one project and its default environment.

Flags:
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print the project as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

func runAppsProjectsRename(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps projects rename", "print the project as JSON to stdout and nothing else", stderr)
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s apps projects rename <id> <new-name> [flags]\n\nChanges the display name only; the id and every app inside stay as they are.\n\nFlags:\n", prog))
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, "apps projects rename", "a project id and a new name", 2)
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	p, err := client.RenameProject(context.Background(), rest[0], rest[1])
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("rename project %q: %w", rest[0], err))
	}
	return writeResult(stdout, stderr, of, p, func() {
		_, _ = fmt.Fprintf(stdout, "project %q renamed to %q\n", rest[0], p.Name)
	})
}

func runAppsProjectsDelete(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps projects delete", "print {} to stdout on success instead of a plain confirmation", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsProjectsDeleteUsage(prog)) }
	cascade := fs.Bool("cascade", false, cascadeFlagUsage)

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	id, ok := requireOneArg(fs, stderr, prog, "apps projects delete", "project id")
	if !ok {
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	if err := deleteMaybeCascade(context.Background(), *cascade, func(ctx context.Context) error { return client.DeleteProject(ctx, id) }, func(ctx context.Context) (apiclient.CascadeDeleteResult, error) {
		return client.DeleteProjectCascade(ctx, id)
	}); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("delete project %q: %w", id, err))
	}

	return writeResult(stdout, stderr, of, map[string]any{}, func() {
		_, _ = fmt.Fprintf(stdout, "project %q deleted\n", id)
	})
}

func appsProjectsDeleteUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps projects delete <id> [flags]

Deletes a project. Every app and database filed under it survives,
simply project-less again.

Flags:
  --cascade                 also delete every app and database inside, resumable if interrupted
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print {} to stdout on success instead of a plain confirmation
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

func runAppsProjectsStop(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps projects stop", "print the result as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsProjectsStopUsage(prog)) }
	force := fs.Bool("force", false, "also stop apps their min_available budget would skip")

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	id, ok := requireOneArg(fs, stderr, prog, "apps projects stop", "project id")
	if !ok {
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	result, err := client.StopProject(context.Background(), id, *force)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("stop project %q: %w", id, err))
	}

	code := writeResult(stdout, stderr, of, result, func() { printProjectLifecycleResult(stdout, id, "stopped", result) })
	return partialExit(code, len(result.FailedApps)+len(result.FailedDatabases))
}

func appsProjectsStopUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps projects stop <id> [flags]

Stops every app and database filed under the project: sets each one's
suspended flag, the same effect "%[1]s apps stop"/"%[1]s databases stop"
have individually, applied to the whole project at once. Never aborts on
one failure; the result reports which resources succeeded and which
failed. Protected apps and apps their min_available budget would break are
skipped with the reason. A database used by an app left running is skipped
too, as is any database whose use by such an app cannot be ruled out.

A project with databases also needs the write:sensitive ability; without it
the request is refused with 403 and nothing changes.

Flags:
  --force                  stop past min_available (never app protection)
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print the result as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

// One app failing does not stop the rest; check the response's Failed field.
func runAppsProjectsRestart(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps projects restart", "print the restart result as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsProjectsRestartUsage(prog)) }
	force := fs.Bool("force", false, "also restart apps their min_available budget would skip")

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	id, ok := requireOneArg(fs, stderr, prog, "apps projects restart", "project id")
	if !ok {
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	result, err := client.RestartProject(context.Background(), id, *force)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("restart project %q: %w", id, err))
	}

	code := writeResult(stdout, stderr, of, result, func() {
		_, _ = fmt.Fprintf(stdout, "project %q: %d app(s) restart requested\n", id, result.RestartedCount)
		if len(result.Failed) > 0 {
			_, _ = fmt.Fprintf(stdout, "failed to restart: %s\n", strings.Join(result.Failed, ", "))
		}
		for _, s := range result.Skipped {
			_, _ = fmt.Fprintf(stdout, "skipped %s: %s\n", s.Name, s.Reason)
		}
	})
	return partialExit(code, len(result.Failed))
}

func appsProjectsRestartUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps projects restart <id> [flags]

Forces every app filed under this project to have its running container
recreated with no image change, the same "restart requested,
reconcile is asynchronous" semantics "apps restart <name>" has for a
single app. One app's restart failing does not stop the rest; the
result lists which apps succeeded and which failed. Protected apps and
apps their min_available budget would break are skipped with the reason.

Flags:
  --force                  restart past min_available (never app protection)
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print the restart result as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

func runAppsProjectsStart(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps projects start", "print the result as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsProjectsStartUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	id, ok := requireOneArg(fs, stderr, prog, "apps projects start", "project id")
	if !ok {
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	result, err := client.StartProject(context.Background(), id)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("start project %q: %w", id, err))
	}

	code := writeResult(stdout, stderr, of, result, func() { printProjectLifecycleResult(stdout, id, "started", result) })
	return partialExit(code, len(result.FailedApps)+len(result.FailedDatabases))
}

func appsProjectsStartUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps projects start <id> [flags]

Starts every app and database filed under the project: clears each one's
suspended flag, the same effect "%[1]s apps start"/"%[1]s databases start"
have individually, applied to the whole project at once. Never aborts on
one failure; the result reports which resources succeeded and which
failed.

An app with saved changes in an environment that needs deploy approval is
skipped, unless an admin (root) starts the project.

A project with databases also needs the write:sensitive ability; without it
the request is refused with 403 and nothing changes.

Flags:
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print the result as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

func printProjectLifecycleResult(out io.Writer, id, verb string, result projectLifecycleResult) {
	_, _ = fmt.Fprintf(out, "project %q: %d app(s) and %d database(s) %s\n", id, len(result.SucceededApps), len(result.SucceededDatabases), verb)
	if len(result.FailedApps) > 0 {
		_, _ = fmt.Fprintf(out, "failed apps: %s\n", strings.Join(result.FailedApps, ", "))
	}
	if len(result.FailedDatabases) > 0 {
		_, _ = fmt.Fprintf(out, "failed databases: %s\n", strings.Join(result.FailedDatabases, ", "))
	}
	if len(result.ReleasedApps) > 0 {
		_, _ = fmt.Fprintf(out, "saved changes released without approval: %s\n", strings.Join(result.ReleasedApps, ", "))
	}
	for _, s := range result.SkippedApps {
		_, _ = fmt.Fprintf(out, "skipped %s: %s\n", s.Name, s.Reason)
	}
	for _, s := range result.SkippedDatabases {
		_, _ = fmt.Fprintf(out, "skipped database %s: %s\n", s.Name, s.Reason)
	}
}

func runAppsProjectsEnvGet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps projects env-get", "print the env vars as a JSON object to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsProjectsEnvGetUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	id, ok := requireOneArg(fs, stderr, prog, "apps projects env-get", "project id")
	if !ok {
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	vars, err := client.GetProjectEnv(context.Background(), id)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get env vars for project %q: %w", id, err))
	}

	return writeResult(stdout, stderr, of, vars, func() { printEnvVarsTable(stdout, vars) })
}

func appsProjectsEnvGetUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps projects env-get <id> [flags]

Shows a project's shared env vars: overrides its organization's own
shared env vars (if filed under one), and is itself overridden by any
of its environments' shared env vars and by a tagged app's own env.

Flags:
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print the env vars as a JSON object to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

func runAppsProjectsEnvSet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps projects env-set", "print the resulting env vars as a JSON object to stdout and nothing else", stderr)
	vars := stringMapFlag{}
	fs.Var(vars, "var", "shared env var as KEY=VALUE, repeatable; omit entirely to clear every var")
	force := fs.Bool("force", false, "remove keys apps still inherit")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsProjectsEnvSetUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	id, ok := requireOneArg(fs, stderr, prog, "apps projects env-set", "project id")
	if !ok {
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	updated, err := setScopeEnv(context.Background(), client, "project", id, vars, *force)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("set env vars for project %q: %w", id, err))
	}

	return writeResult(stdout, stderr, of, updated, func() {
		_, _ = fmt.Fprintf(stdout, "project %q env vars replaced (%d set)\n", id, len(updated))
	})
}

func appsProjectsEnvSetUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps projects env-set <id> --var KEY=VALUE [--var KEY=VALUE ...] [flags]

Replaces a project's entire set of shared env vars in one call, the
same full-replace semantics PUT /apps/{name}'s own env field has. Every
key not passed via --var is removed; running with no --var flags at
all clears every var.

Flags:
  --var KEY=VALUE         shared env var, repeatable
  --force                 remove keys apps still inherit (refused otherwise)
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print the resulting env vars as a JSON object to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
