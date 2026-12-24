package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// tailscaleKeyEnv supplies the auth key without putting it on the command line.
const tailscaleKeyEnv = "APP_TAILSCALE_AUTH_KEY" //nolint:gosec // an env var name, not a credential

type tailscaleFlags struct {
	keyStdin              bool
	hostname, tags        string
	app, otp              string
	port                  int
	public, confirmPublic bool
}

type tailscaleCommand struct {
	help  string
	flags func(fs *flag.FlagSet, f *tailscaleFlags)
	run   func(ctx context.Context, c *apiclient.Client, f tailscaleFlags, key string) (apiclient.TailscaleResource, error)
}

// A switch, not a map: the command tree check reads verbs from dispatch switches.
func tailscaleCommandFor(sub string) (tailscaleCommand, bool) {
	switch sub {
	case "status":
		return tailscaleCommand{
			help: "Shows the connection, the addresses served and any Tailscale found on the host.",
			run: func(ctx context.Context, c *apiclient.Client, _ tailscaleFlags, _ string) (apiclient.TailscaleResource, error) {
				return c.GetTailscale(ctx)
			},
		}, true
	case "connect":
		return tailscaleCommand{
			help: "Runs a Tailscale container that joins your tailnet. The first time it needs an auth key,\nfrom --auth-key-stdin or the " + tailscaleKeyEnv + " environment variable.",
			flags: func(fs *flag.FlagSet, f *tailscaleFlags) {
				fs.BoolVar(&f.keyStdin, "auth-key-stdin", false, "read the auth key from the first line of stdin")
				fs.StringVar(&f.hostname, "hostname", "", "device name on the tailnet")
				fs.StringVar(&f.tags, "tags", "", "comma separated tags such as tag:server (required with an OAuth client secret)")
			},
			run: func(ctx context.Context, c *apiclient.Client, f tailscaleFlags, key string) (apiclient.TailscaleResource, error) {
				on := true
				req := apiclient.UpdateTailscaleRequest{Enabled: &on, AuthKey: key}
				if f.hostname != "" {
					req.Hostname = &f.hostname
				}
				if f.tags != "" {
					tags := strings.Split(f.tags, ",")
					req.Tags = &tags
				}
				return c.UpdateTailscale(ctx, req)
			},
		}, true
	case "pause":
		return tailscaleCommand{
			help: "Stops the Tailscale container and keeps the key, the device and the served addresses.",
			run: func(ctx context.Context, c *apiclient.Client, _ tailscaleFlags, _ string) (apiclient.TailscaleResource, error) {
				off := false
				return c.UpdateTailscale(ctx, apiclient.UpdateTailscaleRequest{Enabled: &off})
			},
		}, true
	case "serve":
		return tailscaleCommand{
			help: "Serves the dashboard, or an app with --app, over HTTPS on your tailnet.\n--public opens the address to the internet with Funnel and needs --confirm-public and --otp.\nSign-in rules of an app's domains do not apply at that address.",
			flags: func(fs *flag.FlagSet, f *tailscaleFlags) {
				fs.StringVar(&f.app, "app", "", "app to serve (default: the dashboard)")
				fs.IntVar(&f.port, "port", 0, "HTTPS port (0 picks one; public addresses need 443, 8443 or 10000)")
				fs.BoolVar(&f.public, "public", false, "also open the address to the internet")
				fs.BoolVar(&f.confirmPublic, "confirm-public", false, "confirm that anyone on the internet may open it")
				fs.StringVar(&f.otp, "otp", "", "authenticator code, needed with --public")
			},
			run: func(ctx context.Context, c *apiclient.Client, f tailscaleFlags, _ string) (apiclient.TailscaleResource, error) {
				req := apiclient.TailscaleServeRequest{Target: "dashboard", App: f.app, Port: f.port, Public: f.public, ConfirmPublic: f.confirmPublic}
				if f.app != "" {
					req.Target = "app"
				}
				return c.ServeTailscale(apiclient.WithStepUpOTP(ctx, f.otp), req)
			},
		}, true
	case "unserve":
		return tailscaleCommand{
			help: "Stops serving the dashboard, or an app with --app.",
			flags: func(fs *flag.FlagSet, f *tailscaleFlags) {
				fs.StringVar(&f.app, "app", "", "app to stop serving (default: the dashboard)")
			},
			run: func(ctx context.Context, c *apiclient.Client, f tailscaleFlags, _ string) (apiclient.TailscaleResource, error) {
				return c.UnserveTailscale(ctx, f.app)
			},
		}, true
	case "disconnect":
		return tailscaleCommand{
			help: "Logs the device out, forgets the key and removes the container Levelrail created.\nTailscale installed on the host is not touched.",
			run: func(ctx context.Context, c *apiclient.Client, _ tailscaleFlags, _ string) (apiclient.TailscaleResource, error) {
				return c.DisconnectTailscale(ctx)
			},
		}, true
	}
	return tailscaleCommand{}, false
}

func tailscaleUsage(prog string) string {
	// ref: 852e65952e20
	return fmt.Sprintf(`Usage:
  %[1]s tailscale status [flags]                                      connection, addresses and problems
  %[1]s tailscale connect --auth-key-stdin [--hostname NAME] [flags]  join your tailnet
  %[1]s tailscale pause [flags]                                       stop, keep the key and device
  %[1]s tailscale serve [--app NAME] [--port N] [flags]               serve the dashboard or an app
  %[1]s tailscale unserve [--app NAME] [flags]                        stop serving it
  %[1]s tailscale disconnect [flags]                                  log out and remove everything created

Reaches this server over your Tailscale network with no open inbound port.
Every command needs the root ability.
`, prog)
}

func runTailscale(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, tailscaleUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, tailscaleUsage(prog))
		return exitOK
	}
	cmd, found := tailscaleCommandFor(args[0])
	if !found {
		_, _ = fmt.Fprintf(stderr, "%s: unknown tailscale subcommand %q\n\n%s", prog, args[0], tailscaleUsage(prog))
		return exitUsage
	}
	name := "tailscale " + args[0]
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, name, "print the state as JSON to stdout and nothing else", stderr)
	var f tailscaleFlags
	if cmd.flags != nil {
		cmd.flags(fs, &f)
	}
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s %s [flags]\n\n%s\n\nFlags:\n", prog, name, cmd.help)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args[1:], apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	key := ""
	if args[0] == "connect" {
		var err error
		if key, err = tailscaleKey(f.keyStdin, stdin, lookupEnv); err != nil {
			_, _ = fmt.Fprintf(stderr, "%s: %v\n", prog, err)
			return exitUsage
		}
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := cmd.run(context.Background(), client, f, key)
	if err = protectStepUpHint(err); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() { printTailscale(stdout, res) })
}

// tailscaleKey reads the auth key; empty keeps the stored one.
func tailscaleKey(fromStdin bool, stdin io.Reader, lookupEnv func(string) (string, bool)) (string, error) {
	if !fromStdin {
		v, _ := lookupEnv(tailscaleKeyEnv)
		return strings.TrimSpace(v), nil
	}
	line, err := bufio.NewReader(stdin).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", fmt.Errorf("read auth key from stdin: %w", err)
	}
	if line = strings.TrimSpace(line); line == "" {
		return "", errors.New("--auth-key-stdin got no key on stdin")
	}
	return line, nil
}

func printTailscaleNode(out io.Writer, n *apiclient.TailscaleNode) {
	if n == nil {
		return
	}
	if n.Tailnet != "" {
		_, _ = fmt.Fprintf(out, "tailnet:   %s\n", n.Tailnet)
	}
	if n.Name != "" {
		_, _ = fmt.Fprintf(out, "name:      %s\n", n.Name)
	}
	_, _ = fmt.Fprintf(out, "addresses: %s\n", strings.Join(n.Addresses, ", "))
	if n.ExpiresAt != nil {
		_, _ = fmt.Fprintf(out, "expires:   %s\n", n.ExpiresAt.Format("2006-01-02"))
	}
}

func printTailscale(out io.Writer, r apiclient.TailscaleResource) {
	_, _ = fmt.Fprintf(out, "mode:      %s\nstatus:    %s\n", r.Mode, r.Status)
	if r.Message != "" {
		_, _ = fmt.Fprintf(out, "message:   %s\n", r.Message)
	}
	for _, c := range r.Commands {
		_, _ = fmt.Fprintf(out, "run:       %s\n", c)
	}
	printTailscaleNode(out, r.Node)
	for _, s := range r.Serves {
		name, scope, addr := s.App, "tailnet only", s.URL
		if s.Target == "dashboard" {
			name = "(dashboard)"
		}
		if s.Public {
			scope = "public"
		}
		if addr == "" {
			addr = fmt.Sprintf("port %d", s.Port)
		}
		_, _ = fmt.Fprintf(out, "serves:    %-20s %s (%s)\n", name, addr, scope)
	}
	if !r.Host.Detected {
		return
	}
	_, _ = fmt.Fprintln(out, "\nTailscale is installed on the host. Levelrail does not change it.")
	printTailscaleNode(out, r.Host.Node)
	for _, g := range r.Host.Guide {
		name := g.App
		if name == "" {
			name = "dashboard"
		}
		_, _ = fmt.Fprintf(out, "to serve %s: %s\n", name, g.Command)
	}
}
