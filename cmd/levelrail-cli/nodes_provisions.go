package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runNodesProvisions dispatches "nodes provisions <verb> [flags]" to one
// of list/show: internal/api/node_provision.go's provision-tracking
// routes, the same two-level shape runNodesProviders establishes.
func runNodesProvisions(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, nodesProvisionsUsage(prog))
		return exitUsage
	}

	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, nodesProvisionsUsage(prog))
		return exitOK
	case "list":
		return runNodesProvisionsList(prog, args[1:], stdout, stderr, lookupEnv)
	case "show":
		return runNodesProvisionsShow(prog, args[1:], stdout, stderr, lookupEnv)
	case "destroy":
		return runNodesProvisionsDestroy(prog, args[1:], os.Stdin, stdinIsTerminal(), stdout, stderr, lookupEnv)
	case "confirm-gone":
		return runNodesProvisionsConfirmGone(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown nodes provisions subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, nodesProvisionsUsage(prog))
		return exitUsage
	}
}

func nodesProvisionsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s nodes provisions list [flags]        list every cloud node provision, last known status
  %[1]s nodes provisions show <id> [flags]   show one provision, refreshed live against the provider and the node registry
  %[1]s nodes provisions destroy <id> [--force] [--yes] [flags]   delete the cloud server this provision created

  %[1]s nodes provisions confirm-gone <id> [flags]   release the budget of a failed provision once the provider confirms no server exists

Run "%[1]s nodes provisions <subcommand> -h" for a subcommand's own flags.
`, prog)
}

func runNodesProvisionsList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes provisions list", "print provisions as a JSON array to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, nodesProvisionsListUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	provisions, err := client.ListNodeProvisions(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list node provisions: %w", err))
	}

	if err := renderResult(stdout, of.Format, of.Query, provisions, func() { printNodeProvisionsTable(stdout, provisions) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func nodesProvisionsListUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s nodes provisions list [flags]

Lists every cloud node provision, newest first, at its last known status
(not live-refreshed; use "nodes provisions show <id>" for that).

Flags:
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print provisions as a JSON array to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

func printNodeProvisionsTable(out io.Writer, provisions []nodeProvisionResource) {
	if len(provisions) == 0 {
		_, _ = fmt.Fprintln(out, "no provisions")
		return
	}
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tPROVIDER\tNAME\tROLE\tSTATUS\tSTATE\tNODE ID\tCREATED")
	for _, p := range provisions {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", p.ID, p.Provider, p.Name, p.Role, p.Status, lifecycleLabel(p.Lifecycle), p.NodeID, p.CreatedAt.Format(time.RFC3339))
	}
	_ = tw.Flush()
	// A kept server is still billing, so its reason must not need a second command.
	for _, p := range provisions {
		if strings.Contains(p.FailureReason, "kept: ") {
			_, _ = fmt.Fprintf(out, "%s: %s\n", p.ID, p.FailureReason)
		}
	}
}

func runNodesProvisionsShow(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes provisions show", "print the provision as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, nodesProvisionsShowUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	id, ok := requireOneArg(fs, stderr, prog, "nodes provisions show", "provision id")
	if !ok {
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	p, err := client.GetNodeProvision(context.Background(), id)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get node provision %q: %w", id, err))
	}

	if err := renderResult(stdout, of.Format, of.Query, p, func() { printNodeProvisionHuman(stdout, p) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func nodesProvisionsShowUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s nodes provisions show <id> [flags]

Shows one provision's current state, recomputed live against the
provider's API and the node registry before returning.

Flags:
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print the provision as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

func printNodeProvisionHuman(out io.Writer, p nodeProvisionResource) {
	_, _ = fmt.Fprintf(out, "id:              %s\n", p.ID)
	_, _ = fmt.Fprintf(out, "provider:        %s\n", p.Provider)
	_, _ = fmt.Fprintf(out, "region:          %s\n", p.Region)
	_, _ = fmt.Fprintf(out, "size:            %s\n", p.Size)
	_, _ = fmt.Fprintf(out, "name:            %s\n", p.Name)
	_, _ = fmt.Fprintf(out, "role:            %s\n", p.Role)
	_, _ = fmt.Fprintf(out, "status:          %s\n", p.Status)
	printLifecycleHuman(out, "state:           ", p.Lifecycle)
	if p.Lifecycle != nil && p.Lifecycle.ProviderAnswer != "" {
		_, _ = fmt.Fprintf(out, "last answer:     %s\n", p.Lifecycle.ProviderAnswer)
	}
	if p.Lifecycle != nil && p.Lifecycle.NextStep != "" {
		_, _ = fmt.Fprintf(out, "next step:       %s\n", p.Lifecycle.NextStep)
	}
	if p.IPAddress != "" {
		_, _ = fmt.Fprintf(out, "ip address:      %s\n", p.IPAddress)
	}
	if p.NodeID != "" {
		_, _ = fmt.Fprintf(out, "node id:         %s\n", p.NodeID)
	}
	if p.FailureReason != "" {
		_, _ = fmt.Fprintf(out, "failure reason:  %s\n", p.FailureReason)
	}
	_, _ = fmt.Fprintf(out, "created at:      %s\n", p.CreatedAt.Format(time.RFC3339))
	_, _ = fmt.Fprintf(out, "updated at:      %s\n", p.UpdatedAt.Format(time.RFC3339))
}

func runNodesProvisionsDestroy(prog string, args []string, in io.Reader, interactive bool, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes provisions destroy", "print the provision as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, nodesProvisionsDestroyUsage(prog)) }
	force := fs.Bool("force", false, "destroy even when the node still runs workloads")
	yes := fs.Bool("yes", false, "skip the confirmation prompt")

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	id, ok := requireOneArg(fs, stderr, prog, "nodes provisions destroy", "provision id")
	if !ok {
		return exitUsage
	}

	if !*yes {
		if !interactive {
			_, _ = fmt.Fprintf(stderr, "%s: destroying a server is irreversible; re-run with --yes to confirm\n", prog)
			return exitUsage
		}
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	shown, err := client.GetNodeProvision(context.Background(), id)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get node provision %q: %w", id, err))
	}
	server := describeProvisionServer(shown)
	_, _ = fmt.Fprintf(stderr, "This destroys the %s and everything on its disk.\n", server)

	if !*yes {
		_, _ = fmt.Fprint(stderr, "Destroy it? This cannot be undone. [y/N] ")
		line, _ := bufio.NewReader(in).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
			_, _ = fmt.Fprintln(stderr, "aborted")
			return exitUsage
		}
	}

	p, err := client.DestroyNodeProvision(context.Background(), id, *force)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("destroy node provision %q: %w", id, err))
	}
	code := exitOK
	if p.Status == nodeProvisionDestroyed {
		_, _ = fmt.Fprintf(stderr, "gone: the %s\n", server)
	} else {
		// The same code as nodes retire, so a script does not take a server that still bills for gone.
		code = exitAPIError
		again := append([]string{prog, "nodes", "provisions", "destroy", id}, goBackFlags(apiURLFlag, profileFlag)...)
		_, _ = fmt.Fprintf(stderr, "still being removed: the %s. It may still be billed. To check again, run: %s\n", server, quoteArgv(again))
	}

	if err := renderResult(stdout, of.Format, of.Query, p, func() { printNodeProvisionHuman(stdout, p) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return code
}

func describeProvisionServer(p nodeProvisionResource) string {
	serverID := p.ServerID
	if serverID == "" {
		serverID = "not recorded"
	}
	return fmt.Sprintf("%s server %s (id %s, region %s)", p.Provider, p.Name, serverID, p.Region)
}

func nodesProvisionsDestroyUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s nodes provisions destroy <id> [--force] [--yes] [flags]

Deletes the cloud server this control plane created for the provision.
The provider must first report the recorded address for the server, so a
reused or wrong id is refused. The provision counts as destroyed only when
the provider no longer has the server. Until then it stays "destroying",
and this exits 4 and prints the command to check again, as nodes retire does.
An already destroyed provision is a no-op. The
call is refused while the node still runs workloads unless --force.
A provision with an unknown create outcome and no server id is refused:
use nodes provisions confirm-gone for it.

Flags:
  --force                   destroy even when the node still runs workloads, or accept "not found" from
                            a credential that changed since the create, after you checked the console
  --yes                     skip the confirmation prompt
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print the provision as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

func runNodesProvisionsConfirmGone(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes provisions confirm-gone", "print the provision as JSON to stdout and nothing else", stderr)
	checked := fs.Bool("force-console-checked", false, "state that you found no server in the provider console; only used when the provider cannot be asked, or its credential or account changed or was deleted after the create")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s nodes provisions confirm-gone <id> [--force-console-checked] [flags]\n\nAsks the provider whether the server of a failed provision with an unknown outcome exists. A provider answer that none exists releases its spend.\nWhen the provider cannot be searched, or its credential or account changed after the create, check the\nconsole of the original account first, then pass --force-console-checked. The same applies to any held\nprovision whose cloud account was deleted, or with no account and no credential or plugin left: the release\nis then recorded as not checked with the provider. No release happens while the server's node reports in.\n", prog)
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	id, ok := requireOneArg(fs, stderr, prog, "nodes provisions confirm-gone", "provision id")
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	p, err := client.ConfirmNodeProvisionGone(context.Background(), id, *checked)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("confirm node provision %q gone: %w", id, err))
	}
	if strings.HasPrefix(p.FailureReason, apiclient.NodeProvisionUncheckedNote) {
		_, _ = fmt.Fprintln(stderr, "warning: budget released on your console check only. The provider was not asked, so a server may still exist and bill.")
	}
	if err := renderResult(stdout, of.Format, of.Query, p, func() { printNodeProvisionHuman(stdout, p) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}
