package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

type sandboxResource = apiclient.SandboxResource

type sandboxEnvFlag map[string]string

func (e sandboxEnvFlag) String() string { return fmt.Sprint(map[string]string(e)) }

func (e sandboxEnvFlag) Set(v string) error {
	// ref: 40f68d973621
	k, val, ok := strings.Cut(v, "=")
	if !ok || k == "" {
		return fmt.Errorf("expected KEY=VALUE, got %q", v)
	}
	e[k] = val
	return nil
}

// Sandboxes are short-lived clones of an environment or app on a git ref.
func runSandboxes(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, sandboxesUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, sandboxesUsage(prog))
		return exitOK
	case "create":
		return runSandboxesCreate(prog, args[1:], stdout, stderr, lookupEnv)
	case "list":
		return runSandboxesList(prog, args[1:], stdout, stderr, lookupEnv)
	case "get":
		return runSandboxesByID(prog, "get", args[1:], stdout, stderr, lookupEnv)
	case "extend":
		return runSandboxesByID(prog, "extend", args[1:], stdout, stderr, lookupEnv)
	case "rm":
		return runSandboxesByID(prog, "rm", args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown sandboxes subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, sandboxesUsage(prog))
		return exitUsage
	}
}

func sandboxesUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s sandboxes create (--environment ID | --app NAME) --ref REF [--name NAME] [--ttl SECONDS] [--env KEY=VALUE] [flags]
  %[1]s sandboxes list [flags]
  %[1]s sandboxes get <id> [flags]
  %[1]s sandboxes extend <id> --ttl SECONDS [flags]
  %[1]s sandboxes rm <id> [flags]

A sandbox is a short-lived clone of an environment or an app on a git ref.
It expires on its own and removes everything it created. Every subcommand
accepts --json, --output, --query, --token, --api-url and --profile.
`, prog)
}

func runSandboxesCreate(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenP, apiP, profileP, jsonP, outP, queryP := apiFlagSet(prog, "sandboxes create", "print the sandbox as JSON to stdout and nothing else", stderr)
	var req apiclient.SandboxRequest
	envs := sandboxEnvFlag{}
	fs.StringVar(&req.SourceEnvironmentID, "environment", "", "source environment id")
	fs.StringVar(&req.SourceApp, "app", "", "source app name")
	fs.StringVar(&req.Ref, "ref", "", "branch, tag or commit to deploy (required)")
	fs.StringVar(&req.Name, "name", "", "sandbox name (default: generated from the ref)")
	fs.IntVar(&req.TTLSeconds, "ttl", 0, "lifetime in seconds (default: the sandboxes.default_ttl_seconds setting)")
	fs.Var(envs, "env", "env override KEY=VALUE, repeatable; never printed back")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, sandboxesUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiP, profileP, jsonP, outP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if req.Ref == "" || (req.SourceEnvironmentID == "") == (req.SourceApp == "") {
		return reportError(stdout, stderr, jsonOut, newValidationError("--ref and exactly one of --environment and --app are required"))
	}
	if len(envs) > 0 {
		req.Env = envs
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	sb, err := client.CreateSandbox(context.Background(), req)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("create sandbox: %w", err))
	}
	return writeSandboxResult(stdout, stderr, of, sb, func() { printSandbox(stdout, sb) })
}

func runSandboxesList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenP, apiP, profileP, jsonP, outP, queryP := apiFlagSet(prog, "sandboxes list", "print sandboxes as a JSON array to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, sandboxesUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiP, profileP, jsonP, outP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	list, err := client.ListSandboxes(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list sandboxes: %w", err))
	}
	return writeSandboxResult(stdout, stderr, of, list, func() {
		if len(list) == 0 {
			_, _ = fmt.Fprintln(stdout, "no sandboxes")
			return
		}
		tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "ID\tNAME\tREF\tSTATUS\tEXPIRES")
		for _, s := range list {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", s.ID, s.Name, s.Ref, s.Status, s.ExpiresAt)
		}
		_ = tw.Flush()
	})
}

// runSandboxesByID serves get, extend and rm, which all take one sandbox id.
func runSandboxesByID(prog, verb string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := "sandboxes " + verb
	fs, tokenP, apiP, profileP, jsonP, outP, queryP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	ttl := 0
	if verb == "extend" {
		fs.IntVar(&ttl, "ttl", 0, "seconds to add to the expiry (required)")
	}
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, sandboxesUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiP, profileP, jsonP, outP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	id, ok := requireOneArg(fs, stderr, prog, label, "sandbox id")
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	switch verb {
	case "rm":
		if err := client.DeleteSandbox(ctx, id); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("delete sandbox %q: %w", id, err))
		}
		return writeSandboxResult(stdout, stderr, of, map[string]any{}, func() { _, _ = fmt.Fprintf(stdout, "sandbox %q deleted\n", id) })
	case "extend":
		if ttl < 1 {
			return reportError(stdout, stderr, jsonOut, newValidationError("--ttl must be a positive number of seconds"))
		}
		sb, err := client.ExtendSandbox(ctx, id, ttl)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("extend sandbox %q: %w", id, err))
		}
		return writeSandboxResult(stdout, stderr, of, sb, func() { printSandbox(stdout, sb) })
	}
	sb, err := client.GetSandbox(ctx, id)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get sandbox %q: %w", id, err))
	}
	return writeSandboxResult(stdout, stderr, of, sb, func() { printSandbox(stdout, sb) })
}

func printSandbox(out io.Writer, s sandboxResource) {
	_, _ = fmt.Fprintf(out, "%s  %s  ref %s  %s  expires %s\n", s.ID, s.Name, s.Ref, s.Status, s.ExpiresAt)
	for _, u := range s.URLs {
		_, _ = fmt.Fprintf(out, "  %s\n", u)
	}
}

func writeSandboxResult(stdout, stderr io.Writer, of outputFlags, value any, plainOut func()) int {
	if err := renderResult(stdout, of.Format, of.Query, value, func() { plainOut() }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}
