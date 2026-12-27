package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
)

// cloudflareTunnelTokenEnv supplies the tunnel token without putting it on the command line.
const cloudflareTunnelTokenEnv = "APP_CLOUDFLARE_TUNNEL_TOKEN" //nolint:gosec // an env var name, not a credential

// cloudflareTunnelJSONUsage is every cloudflare-tunnel subcommand's
// --json flag description: identical across get/set/disconnect since
// each returns the same settings shape.
const cloudflareTunnelJSONUsage = "print the settings as JSON to stdout and nothing else"

// Not under domains: this manages the cloudflared container for the whole control plane, not per-domain credentials.
func runCloudflareTunnel(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, cloudflareTunnelUsage(prog))
		return exitUsage
	}

	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, cloudflareTunnelUsage(prog))
		return exitOK
	case "get":
		return runCloudflareTunnelGet(prog, args[1:], stdout, stderr, lookupEnv)
	case "set":
		return runCloudflareTunnelSet(prog, args[1:], stdout, stderr, lookupEnv, stdin)
	case "check":
		return runCloudflareTunnelCheck(prog, args[1:], stdout, stderr, lookupEnv)
	case "dashboard":
		return runCloudflareTunnelDashboard(prog, args[1:], stdout, stderr, lookupEnv)
	case "routes":
		return runCloudflareTunnelRoutes(prog, args[1:], stdout, stderr, lookupEnv)
	case "logs":
		return runCloudflareTunnelLogs(prog, args[1:], stdout, stderr, lookupEnv)
	case "disconnect":
		return runCloudflareTunnelDisconnect(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown cloudflare-tunnel subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, cloudflareTunnelUsage(prog))
		return exitUsage
	}
}

func cloudflareTunnelUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s cloudflare-tunnel get [flags]                          show the current settings and connection status
  %[1]s cloudflare-tunnel set --token-stdin [flags]            configure and enable
  %[1]s cloudflare-tunnel check HOSTNAME [flags]               request a public hostname and explain a failure
  %[1]s cloudflare-tunnel dashboard HOSTNAME [--dry-run] [flags]  put the dashboard on a hostname through a tunnel
  %[1]s cloudflare-tunnel routes [flags]                       routes the connector serves and which fail
  %[1]s cloudflare-tunnel logs [--lines N] [flags]             recent connector logs, token redacted
  %[1]s cloudflare-tunnel disconnect [flags]                   disable and forget the token

Runs the cloudflared container connected to a tunnel token generated in
your own Cloudflare Zero Trust dashboard, exposing this control plane
without opening an inbound port. Hostname routing stays configured on
Cloudflare's side. This is a distinct credential from
"%[1]s domains cloudflare-dns", which configures the DNS-01 ACME
challenge instead.

Run "%[1]s cloudflare-tunnel <subcommand> -h" for a subcommand's own flags.
`, prog)
}

func runCloudflareTunnelGet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "cloudflare-tunnel get", cloudflareTunnelJSONUsage, stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s cloudflare-tunnel get [flags]\n\nShows the current Cloudflare Tunnel settings and connection status.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	settings, err := client.GetCloudflareTunnel(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get cloudflare tunnel settings: %w", err))
	}

	if err := renderResult(stdout, of.Format, of.Query, settings, func() { printCloudflareTunnelSettings(stdout, settings) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func runCloudflareTunnelSet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "cloudflare-tunnel set", cloudflareTunnelJSONUsage, stderr)
	var cfTunnelTokenFlag string
	var enabledFlag, tokenStdinFlag bool
	fs.BoolVar(&tokenStdinFlag, "token-stdin", false, "read the tunnel token from the first line of stdin, keeping it out of the process list and shell history")
	fs.StringVar(&cfTunnelTokenFlag, "cf-tunnel-token", "", "Cloudflare Tunnel token from your Zero Trust dashboard (required the first time the tunnel is enabled; omit to keep the currently stored token; distinct from --token, this CLI's own bearer auth flag; --token-stdin or "+cloudflareTunnelTokenEnv+" keep it off the command line)")
	fs.BoolVar(&enabledFlag, "enabled", true, "run the cloudflared container (pass --enabled=false to disable without clearing the stored token)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s cloudflare-tunnel set --token-stdin [flags]\n\nConfigures Cloudflare Tunnel, enabling or disabling the cloudflared\ncontainer. A token is required the first time the tunnel is enabled: use --token-stdin,\nthe %s environment variable or --cf-tunnel-token.\n\nFlags:\n", prog, cloudflareTunnelTokenEnv)
		fs.PrintDefaults()
	}

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	tunnelToken, err := resolveTunnelToken(cfTunnelTokenFlag, tokenStdinFlag, stdin, lookupEnv)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %v\n", prog, err)
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	// --enabled defaults to true, so keep a disabled tunnel disabled unless it is passed.
	if !flagWasSet(fs, "enabled") {
		cur, gerr := client.GetCloudflareTunnel(context.Background())
		if gerr != nil && !isAPINotFound(gerr) {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("read cloudflare tunnel settings: %w", gerr))
		}
		if cur.HasToken {
			enabledFlag = cur.Enabled
		}
	}
	settings, err := client.SetCloudflareTunnel(context.Background(), updateCloudflareTunnelRequest{Enabled: enabledFlag, Token: tunnelToken})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("set cloudflare tunnel settings: %w", err))
	}

	if err := renderResult(stdout, of.Format, of.Query, settings, func() {
		printCloudflareTunnelSettings(stdout, settings)
		if settings.Enabled {
			_, _ = fmt.Fprintf(stdout, "next: %[1]s cloudflare-tunnel check <hostname>\nnext: %[1]s cloudflare-tunnel routes\n", prog)
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

// resolveTunnelToken picks the token source; empty keeps the stored token.
func resolveTunnelToken(flagValue string, fromStdin bool, stdin io.Reader, lookupEnv func(string) (string, bool)) (string, error) {
	if fromStdin {
		if flagValue != "" {
			return "", errors.New("use either --token-stdin or --cf-tunnel-token, not both")
		}
		line, err := bufio.NewReader(stdin).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return "", fmt.Errorf("read token from stdin: %w", err)
		}
		if line = strings.TrimSpace(line); line == "" {
			return "", errors.New("--token-stdin got no token on stdin")
		}
		return line, nil
	}
	if flagValue != "" {
		return flagValue, nil
	}
	v, _ := lookupEnv(cloudflareTunnelTokenEnv)
	return strings.TrimSpace(v), nil
}

func runCloudflareTunnelLogs(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "cloudflare-tunnel logs", "print the logs as JSON to stdout and nothing else", stderr)
	var lines int
	fs.IntVar(&lines, "lines", 0, "how many recent lines to read (0 uses the server default)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s cloudflare-tunnel logs [--lines N] [flags]\n\nShows recent cloudflared logs with the tunnel token redacted. Needs the root ability.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	res, err := client.GetCloudflareTunnelLogs(context.Background(), lines)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get cloudflare tunnel logs: %w", err))
	}

	if err := renderResult(stdout, of.Format, of.Query, res, func() { printCloudflareTunnelLogs(stdout, res) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func printCloudflareTunnelLogs(out io.Writer, r cloudflareTunnelLogsResource) {
	if !r.Available {
		_, _ = fmt.Fprintln(out, "no connector container: the tunnel is off or has not started yet")
		return
	}
	_, _ = fmt.Fprintln(out, strings.TrimRight(r.Logs, "\n"))
}

func runCloudflareTunnelDisconnect(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "cloudflare-tunnel disconnect", cloudflareTunnelJSONUsage, stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s cloudflare-tunnel disconnect [flags]\n\nDisables Cloudflare Tunnel and forgets the stored token.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	settings, err := client.DisconnectCloudflareTunnel(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("disconnect cloudflare tunnel: %w", err))
	}

	if err := renderResult(stdout, of.Format, of.Query, settings, func() { printCloudflareTunnelSettings(stdout, settings) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func printCloudflareTunnelSettings(out io.Writer, s cloudflareTunnelResource) {
	_, _ = fmt.Fprintf(out, "enabled:   %v\n", s.Enabled)
	_, _ = fmt.Fprintf(out, "has_token: %v\n", s.HasToken)
	_, _ = fmt.Fprintf(out, "status:    %s\n", s.Status)
	if s.Message != "" {
		_, _ = fmt.Fprintf(out, "message:   %s\n", s.Message)
	}
	if s.Services.Dashboard != "" {
		_, _ = fmt.Fprintf(out, "dashboard service URL: %s\n", s.Services.Dashboard)
	}
	if s.Services.Apps != "" {
		_, _ = fmt.Fprintf(out, "apps service URL:      %s\n", s.Services.Apps)
	}
	if len(s.Commands) > 0 {
		_, _ = fmt.Fprintf(out, "network:   %s\nsubnet:    %s\nrun on this host (not run for you):\n", s.Network, s.Subnet)
		for _, c := range s.Commands {
			_, _ = fmt.Fprintf(out, "  %s\n", c)
		}
	}
}
