package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runEnvironmentsEnv dispatches "environments env copy".
func runEnvironmentsEnv(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 2bc495169ec3
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, environmentsEnvUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, environmentsEnvUsage(prog))
		return exitOK
	case "copy":
		return runEnvironmentsEnvCopy(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown environments env subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, environmentsEnvUsage(prog))
		return exitUsage
	}
}

func environmentsEnvUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s environments env copy <to-env> --from ENV --key K [--key K ...] [--overwrite] [--dry-run] [flags]

Copies chosen shared env keys from one environment of a project to
another. Secret keys stay secret and no value is ever printed.
`, prog)
}

func environmentsEnvCopyUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s environments env copy <to-env> --from ENV --key K [--key K ...] [flags]

Copies the named shared env keys from --from into <to-env>, both in one
project. Values move on the control plane and are never printed; a secret
key arrives as a secret. A key already set in <to-env> is skipped unless
--overwrite is given. Use --dry-run first to see add, overwrite or skip
per key.

Flags:
  --from ENV             source environment id (required)
  --key K                key to copy, repeatable (required)
  --overwrite            replace keys that already exist in <to-env>
  --dry-run              show what would change and copy nothing
  --token string         API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                 print the result as JSON to stdout, nothing else
  --output string        output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string         JMESPath expression to filter the result before printing
  -h, --help             show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

func runEnvironmentsEnvCopy(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "environments env copy", "print the result as JSON to stdout and nothing else", stderr)
	var req apiclient.EnvironmentEnvCopyRequest
	var keys stringList
	fs.StringVar(&req.FromEnvironmentID, "from", "", "source environment id")
	fs.Var(&keys, "key", "env key to copy (repeatable)")
	fs.BoolVar(&req.Overwrite, "overwrite", false, "replace keys that already exist in the target")
	fs.BoolVar(&req.DryRun, "dry-run", false, "show what would change and copy nothing")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, environmentsEnvCopyUsage(prog)) }
	ptrs := apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}
	client, target, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, ptrs, stderr, singleArgCmd{prog, "environments env copy", "target environment id"}, lookupEnv)
	if !ok {
		return exitCode
	}
	if req.FromEnvironmentID == "" || len(keys) == 0 {
		return reportError(stdout, stderr, jsonOut, newValidationError("--from and at least one --key are required"))
	}
	req.Keys = keys
	res, err := client.CopyEnvironmentEnv(context.Background(), target, req)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("copy environment env: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		tw := tabwriter.NewWriter(stdout, 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "KEY\tACTION\tSECRET")
		for _, r := range res.Results {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%t\n", r.Key, r.Action, r.Secret)
		}
		_ = tw.Flush()
		if res.DryRun {
			_, _ = fmt.Fprintln(stdout, "dry run, nothing copied")
		}
	})
}
