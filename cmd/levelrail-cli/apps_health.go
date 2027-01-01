package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/healthpreset"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/kit/probe"
)

// runAppsHealth dispatches "apps health <verb>", the CLI side of
// GET/PUT/DELETE /api/v1/apps/{name}/health.
func runAppsHealth(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, appsHealthUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, appsHealthUsage(prog))
		return exitOK
	case "get":
		return runAppsHealthGet(prog, args[1:], stdout, stderr, lookupEnv)
	case "set":
		return runAppsHealthSet(prog, args[1:], stdout, stderr, lookupEnv)
	case "clear":
		return runAppsHealthClear(prog, args[1:], stdout, stderr, lookupEnv)
	case "explain":
		return runAppsHealthExplain(prog, args[1:], stdout, stderr, lookupEnv)
	case "discover":
		if hasFlag(args[1:], "all") {
			return runAppsHealthDiscoverAll(prog, args[1:], stdout, stderr, lookupEnv)
		}
		return runAppsHealthDiscover(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown apps health subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, appsHealthUsage(prog))
		return exitUsage
	}
}

func appsHealthUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps health get <name> [flags]                                    show an app's readiness, liveness and startup probes
  %[1]s apps health set <name> --probe readiness|liveness|startup [probe flags]   set one probe, keeping the others as-is
  %[1]s apps health clear <name> [--probe readiness|liveness|startup]   remove one probe, or all
  %[1]s apps health explain <name>                                       say why an app is red or amber and what to try next
  %[1]s apps health discover <name>                                      actively probe well-known paths, report what each one really did
  %[1]s apps health discover --all [--apply]                            probe every app with no check, save the paths that answered

A probe is either an HTTP(S) check (--path, with --scheme, --host,
--tls-skip-verify, --follow-redirects, --expected-status) or a command run
inside the container (--exec, exit 0 means healthy). --preset <name> fills
path/interval/timeout/failures from a common shortcut (healthz, health,
api-health, ping, status); any explicit flag passed alongside it wins. The
same settings can be declared in app.yaml's health: block.

Run "%[1]s apps health <subcommand> -h" for a subcommand's own flags.
`, prog)
}

func runAppsHealthGet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps health get", "print the health config as JSON to stdout and nothing else", stderr)
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s apps health get <name> [flags]\n\nFlags:\n", prog))
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps health get", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	result, err := client.GetAppHealth(context.Background(), name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get health for app %q: %w", name, err))
	}
	return writeResult(stdout, stderr, of, result, func() { printHealthHuman(stdout, result.Health) })
}

// probeFlags holds "apps health set"'s probe flags as typed.
type probeFlags struct {
	which, path, exec, scheme, host, followRedirects, expectedStatus, preset string
	interval, timeout, readyTimeout                                          string
	tlsSkipVerify, tcp                                                       bool
	failures, port                                                           int
}

func (f *probeFlags) register(fs *flag.FlagSet) {
	fs.StringVar(&f.which, "probe", "", "which probe to set: readiness, liveness or startup (required)")
	fs.BoolVar(&f.tcp, "tcp", false, "healthy when a TCP connection to the service port opens, instead of --path or --exec")
	fs.IntVar(&f.port, "port", 0, "container port an HTTP or TCP check dials (default the app port)")
	fs.StringVar(&f.path, "path", "", "HTTP path to request, e.g. /healthz")
	fs.StringVar(&f.exec, "exec", "", "command run inside the container through /bin/sh -c; exit 0 means healthy")
	fs.StringVar(&f.scheme, "scheme", "", "http (default) or https")
	fs.StringVar(&f.host, "host", "", "Host header (and TLS server name) to send")
	fs.BoolVar(&f.tlsSkipVerify, "tls-skip-verify", false, "accept a self-signed certificate (https only)")
	fs.StringVar(&f.followRedirects, "follow-redirects", "", "true or false; unset follows redirects")
	fs.StringVar(&f.expectedStatus, "expected-status", "", "accepted status codes, e.g. 200-399 or 200,204 (default 200-299)")
	fs.StringVar(&f.interval, "interval", "", "time between attempts, e.g. 5s")
	fs.StringVar(&f.timeout, "timeout", "", "per-attempt timeout, e.g. 2s")
	fs.IntVar(&f.failures, "failures", 0, "consecutive liveness failures before a restart")
	fs.StringVar(&f.readyTimeout, "ready-timeout", "", "how long a deploy waits for readiness, e.g. 90s")
	fs.StringVar(&f.preset, "preset", "", "fill path/interval/timeout/failures from a named preset ("+healthpreset.Names()+"); explicit flags always win")
}

func (f probeFlags) toProbe() (serviceProbe, error) {
	path, intervalStr, timeoutStr, failures := f.path, f.interval, f.timeout, f.failures
	if f.preset != "" {
		preset, ok := healthpreset.Get(f.preset)
		if !ok {
			return serviceProbe{}, fmt.Errorf("--preset: unknown preset %q (want one of %s)", f.preset, healthpreset.Names())
		}
		if path == "" && f.exec == "" && !f.tcp {
			path = preset.Path
		}
		timing := healthpreset.TimingFor(f.which)
		intervalSeconds, timeoutSeconds, presetFailures := timing.IntervalSeconds, timing.TimeoutSeconds, timing.Failures
		if intervalStr == "" {
			intervalStr = fmt.Sprintf("%ds", intervalSeconds)
		}
		if timeoutStr == "" && timeoutSeconds > 0 {
			timeoutStr = fmt.Sprintf("%ds", timeoutSeconds)
		}
		if failures == 0 && presetFailures > 0 {
			failures = presetFailures
		}
	}
	interval, err := parseDurationOrZero(intervalStr)
	if err != nil {
		return serviceProbe{}, fmt.Errorf("--interval: %w", err)
	}
	timeout, err := parseDurationOrZero(timeoutStr)
	if err != nil {
		return serviceProbe{}, fmt.Errorf("--timeout: %w", err)
	}
	p := serviceProbe{
		Port: f.port,
		Path: path, Scheme: f.scheme, Host: f.host, TLSSkipVerify: f.tlsSkipVerify, TCP: f.tcp,
		ExpectedStatus: f.expectedStatus, Interval: interval.Nanoseconds(), Timeout: timeout.Nanoseconds(), Failures: failures,
	}
	if f.exec != "" {
		p.Exec = probe.ShellCommand(f.exec)
	}
	if f.followRedirects != "" {
		follow, err := strconv.ParseBool(f.followRedirects)
		if err != nil {
			return serviceProbe{}, fmt.Errorf("--follow-redirects must be true or false")
		}
		p.FollowRedirects = &follow
	}
	cfg := probe.Config{
		Path: p.Path, Scheme: p.Scheme, Host: p.Host, TLSSkipVerify: p.TLSSkipVerify, FollowRedirects: p.FollowRedirects,
		ExpectedStatus: p.ExpectedStatus, Exec: p.Exec, TCP: p.TCP, Interval: interval, Timeout: timeout,
	}
	if err := cfg.Validate(); err != nil {
		return serviceProbe{}, err
	}
	if err := spec.ValidateProbePort(p.Port, len(p.Exec) > 0); err != nil {
		return serviceProbe{}, err
	}
	return p, nil
}

func runAppsHealthSet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps health set", "print the resulting health config as JSON to stdout and nothing else", stderr)
	var pf probeFlags
	pf.register(fs)
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s apps health set <name> --probe readiness|liveness|startup (--path PATH | --exec CMD | --tcp) [flags]\n\nFlags:\n", prog))
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	name, ok := requireOneArg(fs, stderr, prog, "apps health set", "app name")
	if !ok {
		return exitUsage
	}
	if pf.which != "readiness" && pf.which != "liveness" && pf.which != "startup" {
		_, _ = fmt.Fprintf(stderr, "%s: apps health set requires --probe readiness, liveness or startup\n\n", prog)
		fs.Usage()
		return exitUsage
	}
	p, err := pf.toProbe()
	if err != nil {
		return reportError(stdout, stderr, jsonOut, newValidationError("%s probe: %v", pf.which, err))
	}
	readyTimeout, err := parseDurationOrZero(pf.readyTimeout)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, newValidationError("--ready-timeout: %v", err))
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	current, err := client.GetAppHealth(context.Background(), name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get health for app %q: %w", name, err))
	}
	health := serviceHealth{}
	if current.Health != nil {
		health = *current.Health
	}
	switch pf.which {
	case "readiness":
		health.Readiness = &p
	case "startup":
		health.Startup = &p
	default:
		health.Liveness = &p
	}
	if readyTimeout > 0 {
		health.ReadyTimeout = readyTimeout.Nanoseconds()
	}
	result, err := client.SetAppHealth(apiclient.WithIfMatch(context.Background(), current.Revision), name, health)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("set health for app %q: %w", name, err))
	}
	return writeResult(stdout, stderr, of, result, func() { printHealthHuman(stdout, result.Health) })
}

func runAppsHealthClear(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps health clear", "print the resulting health config as JSON to stdout and nothing else", stderr)
	var which string
	fs.StringVar(&which, "probe", "", "readiness, liveness or startup; omit to clear all")
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s apps health clear <name> [--probe readiness|liveness|startup] [flags]\n\nFlags:\n", prog))
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	name, ok := requireOneArg(fs, stderr, prog, "apps health clear", "app name")
	if !ok {
		return exitUsage
	}
	if which != "" && which != "readiness" && which != "liveness" && which != "startup" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--probe must be readiness, liveness or startup"))
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	if which == "" {
		if err := client.ClearAppHealth(context.Background(), name); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("clear health for app %q: %w", name, err))
		}
		return writeResult(stdout, stderr, of, appHealthResource{Name: name}, func() { printHealthHuman(stdout, nil) })
	}
	current, err := client.GetAppHealth(context.Background(), name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get health for app %q: %w", name, err))
	}
	health := serviceHealth{}
	if current.Health != nil {
		health = *current.Health
	}
	switch which {
	case "readiness":
		health.Readiness = nil
	case "liveness":
		health.Liveness = nil
	case "startup":
		health.Startup = nil
	default:
		health.Readiness, health.Liveness, health.Startup = nil, nil, nil
	}
	result, err := client.SetAppHealth(apiclient.WithIfMatch(context.Background(), current.Revision), name, health)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("clear %s for app %q: %w", which, name, err))
	}
	return writeResult(stdout, stderr, of, result, func() { printHealthHuman(stdout, result.Health) })
}

// Reports only probes that were actually run, never a guessed result.
func runAppsHealthDiscover(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps health discover", "print the probe attempts as JSON to stdout and nothing else", stderr)
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s apps health discover <name> [flags]\n\nFlags:\n", prog))
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps health discover", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	result, err := client.DiscoverAppHealth(context.Background(), name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("discover health for app %q: %w", name, err))
	}
	return writeResult(stdout, stderr, of, result, func() { printHealthDiscoveryTable(stdout, result) })
}

// printHealthDiscoveryTable renders every attempted path and its real
// outcome, not just whichever one (if any) looked like a match.
func printHealthDiscoveryTable(out io.Writer, result healthDiscoveryResponse) {
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "PATH\tRESULT\tLATENCY\tDETAIL")
	for _, a := range result.Attempts {
		status := "failed"
		if a.Success {
			status = "ok"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%dms\t%s\n", a.Path, status, a.LatencyMs, orDash(a.Error))
	}
	_ = tw.Flush()
	if result.Found != "" {
		_, _ = fmt.Fprintf(out, "\nfound a working health check at %s\n", result.Found)
		return
	}
	_, _ = fmt.Fprintln(out, "\nno single clear match; review the attempts above")
}

func printHealthHuman(out io.Writer, h *serviceHealth) {
	if h == nil || (h.Readiness == nil && h.Liveness == nil && h.Startup == nil) {
		_, _ = fmt.Fprintln(out, "health:    no probes configured")
		return
	}
	printProbeHuman(out, "readiness", h.Readiness)
	printProbeHuman(out, "liveness", h.Liveness)
	printProbeHuman(out, "startup", h.Startup)
	if h.ReadyTimeout > 0 {
		_, _ = fmt.Fprintf(out, "ready timeout: %s\n", time.Duration(h.ReadyTimeout))
	}
}

func printProbeHuman(out io.Writer, label string, p *serviceProbe) {
	if p == nil {
		_, _ = fmt.Fprintf(out, "%s: not configured\n", label)
		return
	}
	_, _ = fmt.Fprintf(out, "%s: %s\n", label, describeProbe(*p))
}

// describeProbe renders p on one line, e.g. "GET https://:port/health (expect 200-399, follow redirects)".
func describeProbe(p serviceProbe) string {
	var b strings.Builder
	if p.TCP {
		if p.Port > 0 {
			fmt.Fprintf(&b, "tcp connect to port %d", p.Port)
		} else {
			b.WriteString("tcp connect to the service port")
		}
	} else if len(p.Exec) > 0 {
		b.WriteString("exec " + probe.DescribeCommand(p.Exec))
	} else {
		scheme := p.Scheme
		if scheme == "" {
			scheme = probe.SchemeHTTP
		}
		host := ":port"
		if p.Host != "" {
			host = p.Host
		}
		fmt.Fprintf(&b, "GET %s://%s%s", scheme, host, p.Path)
		opts := []string{"expect " + defaultString(p.ExpectedStatus, probe.DefaultExpectedStatus)}
		if p.Port > 0 {
			opts = append(opts, "port "+strconv.Itoa(p.Port))
		}
		if p.FollowRedirects != nil && !*p.FollowRedirects {
			opts = append(opts, "redirects not followed")
		}
		if p.TLSSkipVerify {
			opts = append(opts, "TLS verify off")
		}
		fmt.Fprintf(&b, " (%s)", strings.Join(opts, ", "))
	}
	if p.Interval > 0 {
		fmt.Fprintf(&b, " every %s", time.Duration(p.Interval))
	}
	if p.Timeout > 0 {
		fmt.Fprintf(&b, ", timeout %s", time.Duration(p.Timeout))
	}
	if p.Failures > 0 {
		fmt.Fprintf(&b, ", %d failures", p.Failures)
	}
	return b.String()
}

func defaultString(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}
