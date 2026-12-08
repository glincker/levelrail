package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"

	"golang.org/x/term"

	"github.com/glincker/levelrail/internal/apiclient"
)

// providerStdin is where a piped token comes from; tests replace it.
var providerStdin io.Reader = os.Stdin

const providerTokenMaxBytes = 4096

func providersUsage(prog string) string {
	// ref: b26e37021169
	return fmt.Sprintf(`Usage:
  %[1]s providers add PROVIDER --name LABEL   connect a provider account (token from stdin or a hidden prompt)
  %[1]s providers list                        connected provider accounts
  %[1]s providers verify ACCOUNT              run a read-only check with the stored token
  %[1]s providers machines ACCOUNT [MACHINE] [--refresh] [--json]   machines at the provider and the node each one backs
  %[1]s providers adopt ACCOUNT MACHINE|--all|--ids a,b [--host-key SHA256:...]   bring a machine in as a node over SSH (see providers help adopt)
  %[1]s providers power ACCOUNT MACHINE start|stop|restart [--confirm NODE]   power a machine; stop and restart of a node's machine need the node name
  %[1]s providers firewall ACCOUNT MACHINE [--sync --firewall ID]   show or sync the rules this install owns on an existing firewall
  %[1]s providers ssh-key                     public SSH key this install uses for adoption
  %[1]s providers adoptions [JOB] [--cancel JOB]   adoption jobs and their per-machine results
  %[1]s providers profiles ...                connection profiles, signed export and import (see providers profiles help)
  %[1]s providers release NODE --to KEY-ID   hand a node to another instance; providers claim PROFILE takes it (see providers help handoff)
  %[1]s providers rm ACCOUNT                  remove the account and its stored token

The token is never a flag or an environment variable: pipe it in (echo "$TOKEN" | %[1]s providers add hostinger --name main) or type it at the prompt.
`, prog)
}

// readProviderToken takes the token from a pipe, or from a hidden prompt on a terminal.
func readProviderToken(stderr io.Writer) (string, error) {
	if f, ok := providerStdin.(*os.File); ok && term.IsTerminal(int(f.Fd())) { //nolint:gosec // a terminal file descriptor always fits an int
		tok, err := promptHidden(stderr, "API token: ")
		return strings.TrimSpace(tok), err
	}
	line, err := bufio.NewReader(io.LimitReader(providerStdin, providerTokenMaxBytes)).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", errors.New("could not read the token from stdin")
	}
	tok := strings.TrimSpace(line)
	if tok == "" {
		return "", newValidationError("no token on stdin: pipe it in or run from a terminal to be prompted")
	}
	return tok, nil
}

func runProviderAccounts(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, providersUsage(prog))
		return exitUsage
	}
	verb, rest := args[0], args[1:]
	ctx := context.Background()
	switch args[0] {
	case "help", "-h", "--help":
		if len(rest) > 0 && rest[0] == "handoff" {
			_, _ = fmt.Fprint(stdout, providersHandoffUsage(prog))
			return exitOK
		}
		if len(rest) > 0 && rest[0] == "adopt" {
			_, _ = fmt.Fprint(stdout, providersAdoptUsage(prog))
			return exitOK
		}
		_, _ = fmt.Fprint(stdout, providersUsage(prog))
		return exitOK
	case "list":
		return cloudCall(prog, "providers list", rest, stdout, stderr, lookupEnv, nil, func(c *apiclient.Client, _ []string, _ outputFlags) (any, func(), error) {
			var rows []cloudRow
			err := c.CloudRequest(ctx, "GET", "", nil, &rows)
			return rows, func() {
				printCloudTable(stdout, []string{"ID", "PROVIDER", "LABEL", "STATUS"}, rows, "id", "provider", "label", "status")
			}, err
		})
	case "add":
		var name string
		setup := func(fs *flag.FlagSet) { fs.StringVar(&name, "name", "", "label for the account") }
		return cloudCall(prog, "providers add", rest, stdout, stderr, lookupEnv, setup, func(c *apiclient.Client, pos []string, _ outputFlags) (any, func(), error) {
			if len(pos) != 1 {
				return nil, nil, newValidationError("a provider name is required, for example: providers add hostinger --name main")
			}
			tok, err := readProviderToken(stderr)
			if err != nil {
				return nil, nil, err
			}
			body := cloudRow{"provider": pos[0], "method": "api_token", "label": name, "token": tok, "verify": true}
			var out cloudRow
			err = c.CloudRequest(ctx, "POST", "", body, &out)
			return out, func() {
				printCloudTable(stdout, []string{"ID", "PROVIDER", "LABEL", "STATUS"}, []cloudRow{out}, "id", "provider", "label", "status")
			}, err
		})
	case "verify":
		return cloudCall(prog, "providers verify", rest, stdout, stderr, lookupEnv, nil, func(c *apiclient.Client, pos []string, _ outputFlags) (any, func(), error) {
			if len(pos) != 1 {
				return nil, nil, newValidationError("an account ID is required")
			}
			var out cloudRow
			err := c.CloudRequest(ctx, "POST", "/"+url.PathEscape(pos[0])+"/verify", cloudRow{}, &out)
			return out, func() {
				printCloudTable(stdout, []string{"OK", "CLASS", "MESSAGE"}, []cloudRow{out}, "ok", "class", "message")
			}, err
		})
	case "machines":
		return runProviderMachines(prog, rest, stdout, stderr, lookupEnv)
	case "power":
		return runProviderPower(prog, rest, stdout, stderr, lookupEnv)
	case "firewall":
		return runProviderFirewall(prog, rest, stdout, stderr, lookupEnv)
	case "adopt":
		return runProviderAdopt(prog, rest, stdout, stderr, lookupEnv)
	case "ssh-key":
		return runProviderSSHKey(prog, rest, stdout, stderr, lookupEnv)
	case "adoptions":
		return runProviderAdoptions(prog, rest, stdout, stderr, lookupEnv)
	case "release":
		return runProviderRelease(prog, rest, stdout, stderr, lookupEnv)
	case "claim":
		return runProviderClaim(prog, rest, stdout, stderr, lookupEnv)
	case "profiles":
		return runProviderProfiles(prog, rest, stdout, stderr, lookupEnv)
	case "rm":
		return cloudCall(prog, "providers rm", rest, stdout, stderr, lookupEnv, nil, func(c *apiclient.Client, pos []string, _ outputFlags) (any, func(), error) {
			if len(pos) != 1 {
				return nil, nil, newValidationError("an account ID is required")
			}
			if err := c.CloudRequest(ctx, "DELETE", "/"+url.PathEscape(pos[0]), nil, nil); err != nil {
				return nil, nil, err
			}
			_, _ = fmt.Fprintf(stdout, "%s: removed\n", pos[0])
			return nil, nil, nil
		})
	}
	_, _ = fmt.Fprintf(stderr, "%s: unknown providers subcommand %q\n\n%s", prog, verb, providersUsage(prog))
	return exitUsage
}
