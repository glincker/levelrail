package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

const currentContextFile = "current-context"

type contextRow struct {
	Current bool   `json:"current"`
	Name    string `json:"name"`
	APIURL  string `json:"apiUrl"`
	Team    string `json:"team,omitempty"`
	Project string `json:"project,omitempty"`
}

func readCurrentContext(prog string) string {
	dir, err := apiclient.ConfigDir(prog)
	if err != nil {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(dir, currentContextFile)) //nolint:gosec // fixed file name under the config dir
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func writeCurrentContext(prog, name string) error {
	dir, err := apiclient.ConfigDir(prog)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	return os.WriteFile(filepath.Join(dir, currentContextFile), []byte(name+"\n"), 0o600)
}

// A saved current context only fills in the profile when neither --profile nor the env pick one.
func currentContextLookup(prog string, next func(string) (string, bool)) func(string) (string, bool) {
	saved := readCurrentContext(prog)
	if saved == "" {
		return next
	}
	return func(key string) (string, bool) {
		if key == envProfile {
			if v, ok := next(key); ok && v != "" {
				return v, true
			}
			return saved, true
		}
		return next(key)
	}
}

// localProfileLookup picks the VM login profile when nothing else names one and no default exists.
// It stays out of sign-in commands, and of any command aimed at an address other than that login's.
func localProfileLookup(prog string, args []string, next func(string) (string, bool)) func(string) (string, bool) {
	if v, ok := next(envProfile); (ok && v != "") || signsIn(args) {
		return next
	}
	if _, ok := apiclient.FindRepoPointerFromCwd(); ok {
		return next
	}
	if ok, err := profileExists(prog, defaultProfile); ok || err != nil {
		return next
	}
	if ok, err := profileExists(prog, apiclient.LocalProfile); !ok || err != nil {
		return next
	}
	creds, err := readCredentialsFile(prog, apiclient.LocalProfile)
	if err != nil {
		return next
	}
	urls := urlFlagValues(args)
	if v, ok := next(envAPIURL); ok && v != "" {
		urls = append(urls, v)
	}
	for _, u := range urls {
		if strings.TrimRight(u, "/") != strings.TrimRight(creds.APIURL, "/") {
			return next
		}
	}
	return func(key string) (string, bool) {
		if key == envProfile {
			return apiclient.LocalProfile, true
		}
		return next(key)
	}
}

// signsIn reports commands that save a login, which must keep writing the default profile.
func signsIn(args []string) bool {
	if len(args) == 0 {
		return false
	}
	switch args[0] {
	case "login", "setup", "init", "quickstart":
		return true
	case "auth", "agents":
		return len(args) > 1 && args[1] == "login"
	}
	return false
}

// urlFlagValues lists the server addresses typed on the command line.
func urlFlagValues(args []string) []string {
	var out []string
	for i, a := range args {
		if a == "--" {
			break
		}
		if !strings.HasPrefix(a, "-") {
			continue
		}
		name, value, inline := strings.Cut(strings.TrimLeft(a, "-"), "=")
		// Elsewhere --url names some other service, only mcp uses it for the control plane.
		if name != "api-url" && name != "target-api-url" && (name != "url" || args[0] != "mcp") {
			continue
		}
		if !inline && i+1 < len(args) {
			value = args[i+1]
		}
		if value != "" {
			out = append(out, value)
		}
	}
	return out
}

func runConfig(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, configUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, configUsage(prog))
		return exitOK
	case "get-contexts":
		return runConfigGetContexts(prog, args[1:], stdout, stderr, lookupEnv)
	case "current-context":
		return runConfigCurrentContext(prog, args[1:], stdout, stderr, lookupEnv)
	case "use-context":
		return runConfigUseContext(prog, args[1:], stdout, stderr)
	case "set-context":
		return runConfigSetContext(prog, args[1:], stdout, stderr)
	case "delete-context":
		return runConfigDeleteContext(prog, args[1:], stdout, stderr)
	case "set":
		return runConfigSet(prog, args[1:], stdout, stderr)
	case "get":
		return runConfigGet(prog, args[1:], stdout, stderr)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown config subcommand %q\n\n%s", prog, args[0], configUsage(prog))
		return exitUsage
	}
}

func contextRows(prog, current string) ([]contextRow, error) {
	profiles, err := listProfiles(prog)
	if err != nil {
		return nil, err
	}
	rows := make([]contextRow, 0, len(profiles))
	for _, p := range profiles {
		sc, _ := apiclient.ReadContext(prog, p.Name)
		rows = append(rows, contextRow{Current: p.Name == current, Name: p.Name, APIURL: p.APIURL, Team: sc.Team, Project: sc.Project})
	}
	return rows, nil
}

func configFlagSet(prog, label string, stderr io.Writer, usage string) (*flag.FlagSet, *bool, *string, *string) {
	fs := flag.NewFlagSet(prog+" config "+label, flag.ContinueOnError)
	fs.SetOutput(stderr)
	jsonOut := fs.Bool("json", false, "print the result as JSON to stdout and nothing else")
	outputFlag, queryFlag := bindOutputQueryFlags(fs)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, usage) }
	return fs, jsonOut, outputFlag, queryFlag
}

func runConfigGetContexts(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, jsonOut, outputFlag, queryFlag := configFlagSet(prog, "get-contexts", stderr, configUsage(prog))
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	format, err := resolveOutputFormat(*jsonOut, *outputFlag)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %s\n", prog, err)
		return exitValidation
	}
	rows, err := contextRows(prog, resolveProfile("", lookupEnv))
	if err != nil {
		return reportError(stdout, stderr, *jsonOut, fmt.Errorf("list contexts: %w", err))
	}
	if err := renderResult(stdout, format, *queryFlag, rows, func() {
		tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "CURRENT\tNAME\tAPI URL\tTEAM\tPROJECT")
		for _, r := range rows {
			mark := ""
			if r.Current {
				mark = "*"
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", mark, r.Name, r.APIURL, r.Team, r.Project)
		}
		_ = tw.Flush()
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func runConfigCurrentContext(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, jsonOut, outputFlag, queryFlag := configFlagSet(prog, "current-context", stderr, configUsage(prog))
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	format, err := resolveOutputFormat(*jsonOut, *outputFlag)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %s\n", prog, err)
		return exitValidation
	}
	name := resolveProfile("", lookupEnv)
	if format == outputTable && *queryFlag == "" {
		_, _ = fmt.Fprintln(stdout, name)
		return exitOK
	}
	if err := renderResult(stdout, format, *queryFlag, map[string]string{"name": name}, func() {}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func runConfigUseContext(prog string, args []string, stdout, stderr io.Writer) int {
	fs, jsonOut, outputFlag, queryFlag := configFlagSet(prog, "use-context", stderr, configUsage(prog))
	if err := fs.Parse(reorderArgsFlagsFirst(fs, args)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	format, err := resolveOutputFormat(*jsonOut, *outputFlag)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %s\n", prog, err)
		return exitValidation
	}
	if fs.NArg() != 1 {
		_, _ = fmt.Fprint(stderr, configUsage(prog))
		return exitUsage
	}
	return runConfigUseContextNamed(prog, fs.Arg(0), *jsonOut, outputFlags{format, *queryFlag}, stdout, stderr)
}

func runConfigUseContextNamed(prog, name string, jsonOut bool, of outputFlags, stdout, stderr io.Writer) int {
	ok, err := profileExists(prog, name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list contexts: %w", err))
	}
	// current-context reports the implicit default, so switching to it must work too.
	if !ok && name != defaultProfile {
		return reportError(stdout, stderr, jsonOut, newValidationError("no context %q, run \"%s config get-contexts\" to list them", name, prog))
	}
	if err := writeCurrentContext(prog, name); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	if err := renderResult(stdout, of.Format, of.Query, map[string]string{"current": name}, func() {
		_, _ = fmt.Fprintf(stdout, "Switched to context %q.\n", name)
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func configUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s config get-contexts [flags]        list saved profiles, marking the current one
  %[1]s config current-context [flags]     print the active profile name
  %[1]s config use-context <name> [flags]  make a profile the default
  %[1]s config set-context <name> [--api-url U] [--team T] [--project P] [--rename NEW]
                                           create or update a context
  %[1]s config delete-context <name> [--yes]  remove a context and its saved token
  %[1]s config set output <format>         save the default --output (json, ndjson, yaml, table, wide, text, name)
  %[1]s config get output                  print the saved default --output
  %[1]s config set auto-update <off|ask|on>  keep this CLI up to date automatically
  %[1]s config get auto-update             print the saved auto-update mode

Flags (all verbs):
  --json            print the result as JSON, nothing else
  --output string   output format
  --query string    JMESPath filter

A context is a credentials profile. The --profile flag and the APP_PROFILE
environment variable still win over the saved current context.
`, prog)
}

func runConfigSetContext(prog string, args []string, stdout, stderr io.Writer) int {
	fs, jsonOut, outputFlag, queryFlag := configFlagSet(prog, "set-context", stderr, configUsage(prog))
	apiURL := fs.String("api-url", "", "control plane URL for a new context, or to change an existing one")
	team := fs.String("team", "", "default team for this context")
	project := fs.String("project", "", "default project for this context")
	rename := fs.String("rename", "", "rename the context to this name")
	if err := fs.Parse(reorderArgsFlagsFirst(fs, args)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	format, err := resolveOutputFormat(*jsonOut, *outputFlag)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %s\n", prog, err)
		return exitValidation
	}
	if fs.NArg() != 1 {
		_, _ = fmt.Fprint(stderr, configUsage(prog))
		return exitUsage
	}
	name := fs.Arg(0)
	exists, err := profileExists(prog, name)
	if err != nil {
		return reportError(stdout, stderr, *jsonOut, fmt.Errorf("list contexts: %w", err))
	}
	if !exists {
		if err := validateProfileName(name); err != nil {
			return reportError(stdout, stderr, *jsonOut, err)
		}
		if *apiURL == "" {
			return reportError(stdout, stderr, *jsonOut, newValidationError("set-context: new context %q needs --api-url", name))
		}
	}
	if *apiURL != "" {
		creds, _ := readCredentialsFile(prog, name)
		if exists && creds.APIURL != *apiURL {
			// A token belongs to the server that issued it, so a new URL must not keep the old one.
			creds = credentials{}
		}
		creds.APIURL = *apiURL
		if err := writeCredentialsFile(prog, name, creds); err != nil {
			return reportError(stdout, stderr, *jsonOut, err)
		}
	}
	if *team != "" || *project != "" {
		sc, _ := apiclient.ReadContext(prog, name)
		if *team != "" {
			sc.Team = *team
		}
		if *project != "" {
			sc.Project = *project
		}
		if err := apiclient.WriteContext(prog, name, sc); err != nil {
			return reportError(stdout, stderr, *jsonOut, err)
		}
	}
	final := name
	if *rename != "" {
		if err := renameProfile(prog, name, *rename); err != nil {
			return reportError(stdout, stderr, *jsonOut, err)
		}
		final = *rename
	}
	if err := renderResult(stdout, format, *queryFlag, map[string]string{"context": final}, func() {
		_, _ = fmt.Fprintf(stdout, "Context %q saved.\n", final)
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func runConfigDeleteContext(prog string, args []string, stdout, stderr io.Writer) int {
	fs, jsonOut, outputFlag, queryFlag := configFlagSet(prog, "delete-context", stderr, configUsage(prog))
	yes := fs.Bool("yes", false, "skip the confirmation prompt")
	if err := fs.Parse(reorderArgsFlagsFirst(fs, args)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	format, err := resolveOutputFormat(*jsonOut, *outputFlag)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %s\n", prog, err)
		return exitValidation
	}
	if fs.NArg() != 1 {
		_, _ = fmt.Fprint(stderr, configUsage(prog))
		return exitUsage
	}
	return removeProfileCommand(prog, fs.Arg(0), *yes, *jsonOut, outputFlags{format, *queryFlag}, stdout, stderr)
}
