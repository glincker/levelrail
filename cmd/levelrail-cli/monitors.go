package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runMonitors dispatches "monitors <verb>": experimental uptime checks, off until the monitors.enabled runtime setting is on.
func runMonitors(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	subs := map[string]apiCmd{"create": monitorsCreateCommand(), "list": monitorsListCommand(), "results": monitorsResultsCommand(), "update": monitorsEditCommand("update"), "edit": monitorsEditCommand("edit"),
		"delete": monitorsDeleteCommand(), "rotate-token": monitorsRotateCommand(),
		"pause": monitorsEnabledCommand("pause", false), "resume": monitorsEnabledCommand("resume", true)}
	if len(args) > 0 && args[0] == "cover" {
		return runMonitorsCover(prog, args[1:], stdout, stderr, lookupEnv)
	}
	if len(args) > 0 && args[0] == "import" {
		return runMonitorsImport(prog, args[1:], stdout, stderr, lookupEnv)
	}
	return dispatchSub(prog, "monitors", monitorsUsage, subs, args, stdout, stderr, lookupEnv)
}

func monitorsUsage(prog string) string {
	return fmt.Sprintf(`Usage (turn monitors on with: settings runtime set monitors.enabled true):
  %[1]s monitors create --name N --kind http --url URL [--method GET] [--header NAME=VALUE]... [--expect 200-299,301] [--contains TEXT] [--follow-redirects] [--interval 60s] [--timeout 5s] [--status-link] [--link-confirm N] [--link-recovery 2m] [--location cp|NODE_ID]...
  %[1]s monitors create --name N --kind tcp --host HOST --port PORT [--interval 60s] [--timeout 5s] [--status-link]
  %[1]s monitors create --name N --kind heartbeat --interval 1h [--grace 10m] [--sdk-check-ins] [--status-link]
  %[1]s monitors create --name N --kind tls --host HOST [--port 443] [--interval 24h] [--warn-days 21] [--crit-days 7] [--status-link]
  %[1]s monitors create --name N --kind dns|ping --host HOST [--interval 60s] [--timeout 5s] [--status-link]
  %[1]s monitors cover [--dry-run] [--yes] [--interval 60s] [--timeout 5s] [--status-link]
  %[1]s monitors import <export.json> [--dry-run] [--yes]
  %[1]s monitors rotate-token <id>
  %[1]s monitors edit <id> [any create flag, the kind is fixed] [--clear-headers] [--status-link=true|false]
  %[1]s monitors pause <id>
  %[1]s monitors resume <id>
  %[1]s monitors list
  %[1]s monitors results <id> [--window 24h] [--limit N]
  %[1]s monitors delete <id>

cover adds one http monitor for each public domain that has none. A monitor on the same scheme,
host and port counts. It skips, and says why, automatic, wildcard, maintenance, unreachable and
failing domains, and prints the create command for domains that ask for a login.

import reads an Uptime Kuma backup or an UptimeRobot getMonitors response. Intervals under 60s
are raised to 60s, names that already exist are skipped, and headers and logins are not copied.

edit (alias update) changes only the flags you give and keeps the history and the ping URL.
--header replaces every stored header and --clear-headers removes them; moving --url to another
origin needs the headers again. --node or --location replaces where the check runs from,
--node "" goes back to the control plane. The kind cannot change.

pause stops probing a monitor without deleting its history; resume starts it again.

--status-link opens a status page incident on the monitor's component while it is confirmed
down and resolves it after recovery. It is off by default; --link-confirm and --link-recovery
override the APP_MONITOR_LINK_* defaults for this monitor.

A heartbeat monitor prints a secret ping path once, at create and at rotate-token. A cron job
calls it with curl: success is the plain URL, then /start before and /fail on error. The monitor
goes down when no ping arrives within --interval plus --grace (default from APP_MONITOR_HEARTBEAT_GRACE)
and up on the next ping. --sdk-check-ins lets cron check-ins sent with the app's DSN key update it;
they are ignored while it is off. A tls monitor reports days left on the certificate: degraded under
--warn-days and down under --crit-days (defaults APP_MONITOR_TLS_WARN_DAYS and APP_MONITOR_TLS_CRIT_DAYS);
an invalid chain is reported as a failure. rotate-token replaces the heartbeat URL at once.

--location (http and tcp, no --header) runs the check from several places. It is down only when
most locations that answered fail, and unknown when half or fewer answer.

Header values are stored encrypted and are never shown again. Interval floors
and limits come from the APP_MONITOR_* settings on the control plane.
`, prog)
}

type headerFlags []string

func (h *headerFlags) String() string     { return strings.Join(*h, ",") }
func (h *headerFlags) Set(v string) error { *h = append(*h, v); return nil }

func parseExpect(s string) ([]apiclient.MonitorRange, error) {
	var out []apiclient.MonitorRange
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		lo, hi, isRange := strings.Cut(part, "-")
		first, err := strconv.Atoi(lo)
		if err != nil {
			return nil, newValidationError("--expect %q is not a status or range", part)
		}
		last := first
		if isRange {
			if last, err = strconv.Atoi(hi); err != nil {
				return nil, newValidationError("--expect %q is not a status or range", part)
			}
		}
		out = append(out, apiclient.MonitorRange{Min: first, Max: last})
	}
	return out, nil
}

func parseHeaders(in []string) (map[string]string, error) {
	out := map[string]string{}
	for _, h := range in {
		k, v, ok := strings.Cut(h, "=")
		if !ok || k == "" {
			return nil, newValidationError("--header must look like NAME=VALUE")
		}
		out[k] = v
	}
	return out, nil
}

// monitorFlags are the definition flags create and edit share.
type monitorFlags struct {
	name, url, method, expect, contains, host, nodeID string
	port, linkConfirm, warnDays, critDays             int
	follow, statusLink, sdkCheckIns                   bool
	interval, timeout, linkRecovery, grace            time.Duration
	headers, locations                                headerFlags
}

func (f *monitorFlags) bind(fs *flag.FlagSet) {
	fs.StringVar(&f.name, "name", "", "monitor name")
	fs.StringVar(&f.url, "url", "", "http(s) URL to check (http kind)")
	fs.StringVar(&f.method, "method", "", "GET, HEAD, POST or PUT (default GET)")
	fs.Var(&f.headers, "header", "request header NAME=VALUE, repeatable; the value is stored encrypted")
	fs.StringVar(&f.expect, "expect", "", "accepted status codes or ranges, e.g. 200-299,301 (default 200-399)")
	fs.StringVar(&f.contains, "contains", "", "text that must appear in the start of the response body")
	fs.BoolVar(&f.follow, "follow-redirects", false, "follow redirects up to the server limit")
	fs.StringVar(&f.host, "host", "", "host to connect to or resolve (tcp, tls, dns and ping kinds)")
	fs.StringVar(&f.nodeID, "node", "", "node id to run the probe from (default: the control plane)")
	fs.Var(&f.locations, "location", "vantage point, repeatable: cp or a node id (http and tcp kinds)")
	fs.IntVar(&f.port, "port", 0, "port to connect to (tcp kind; tls defaults to 443)")
	fs.DurationVar(&f.interval, "interval", 60*time.Second, "time between checks")
	fs.DurationVar(&f.timeout, "timeout", 5*time.Second, "per check timeout")
	fs.BoolVar(&f.statusLink, "status-link", false, "open and resolve a status page incident for this monitor")
	fs.IntVar(&f.linkConfirm, "link-confirm", 0, "failed checks before the incident opens (0 uses the server default)")
	fs.DurationVar(&f.linkRecovery, "link-recovery", 0, "time the monitor must stay up before the incident resolves (0 uses the server default)")
	fs.DurationVar(&f.grace, "grace", 0, "heartbeat kind: extra wait after the interval before down (0 uses the server default)")
	fs.BoolVar(&f.sdkCheckIns, "sdk-check-ins", false, "heartbeat kind: accept Sentry SDK check-ins sent with the app's DSN key")
	fs.IntVar(&f.warnDays, "warn-days", 0, "tls kind: degraded under this many days left (0 uses the server default)")
	fs.IntVar(&f.critDays, "crit-days", 0, "tls kind: down under this many days left (0 uses the server default)")
}

func monitorsCreateCommand() apiCmd {
	var f monitorFlags
	var kind string
	return apiCmd{label: "monitors create", usage: monitorsUsage,
		setup: func(fs *flag.FlagSet) {
			f.bind(fs)
			fs.StringVar(&kind, "kind", "http", "http, tcp, heartbeat, tls, dns or ping")
		},
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			if f.name == "" {
				return nil, nil, newValidationError("--name is required")
			}
			ranges, err := parseExpect(f.expect)
			if err != nil {
				return nil, nil, err
			}
			hdr, err := parseHeaders(f.headers)
			if err != nil {
				return nil, nil, err
			}
			m := apiclient.Monitor{Name: f.name, Kind: kind, IntervalSeconds: int(f.interval / time.Second), TimeoutMS: int(f.timeout / time.Millisecond),
				URL: f.url, Method: f.method, Headers: hdr, Expect: ranges, Contains: f.contains, FollowRedirects: f.follow, Host: f.host, Port: f.port,
				StatusLink: f.statusLink, LinkConfirmFailures: f.linkConfirm, LinkRecoverySeconds: int(f.linkRecovery / time.Second),
				GraceSeconds: int(f.grace / time.Second), SDKCheckIns: f.sdkCheckIns, WarnDays: f.warnDays, CritDays: f.critDays, NodeID: f.nodeID, Locations: f.locations}
			created, err := c.CreateMonitor(ctx, m)
			return created, func(w io.Writer) {
				_, _ = fmt.Fprintf(w, "monitor %s created: %s (%s every %ds)\n", created.ID, created.Name, created.Kind, created.IntervalSeconds)
				printPingLine(w, c, created)
			}, err
		}}
}

func printPingLine(w io.Writer, c *Client, m apiclient.Monitor) {
	if m.PingPath == "" {
		return
	}
	_, _ = fmt.Fprintf(w, "ping (shown once): curl -fsS -m 10 --retry 3 %s%s\n", c.PublicURL(context.Background()), m.PingPath)
}

func monitorsRotateCommand() apiCmd {
	return apiCmd{label: "monitors rotate-token", usage: monitorsUsage, args: 1,
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			m, err := c.RotateMonitorToken(ctx, pos[0])
			return m, func(w io.Writer) {
				_, _ = fmt.Fprintf(w, "monitor %s token rotated, the old URL no longer works\n", m.ID)
				printPingLine(w, c, m)
			}, err
		}}
}

func monitorTarget(m apiclient.Monitor) string {
	if m.Kind == "heartbeat" {
		return "inbound ping"
	}
	if m.Kind == "dns" || m.Kind == "ping" {
		return m.Host
	}
	if m.Kind == "tcp" || m.Kind == "tls" {
		return fmt.Sprintf("%s:%d", m.Host, m.Port)
	}
	return m.URL
}

func monitorsListCommand() apiCmd {
	return apiCmd{label: "monitors list", usage: monitorsUsage,
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			list, err := c.ListMonitors(ctx)
			return list, func(w io.Writer) {
				tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
				_, _ = fmt.Fprintln(tw, "ID\tNAME\tKIND\tTARGET\tINTERVAL\tTIMEOUT")
				for _, m := range list {
					_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%ds\t%dms\n", m.ID, m.Name, m.Kind, monitorTarget(m), m.IntervalSeconds, m.TimeoutMS)
				}
				_ = tw.Flush()
			}, err
		}}
}

func monitorsResultsCommand() apiCmd {
	var window string
	var limit int
	return apiCmd{label: "monitors results", usage: monitorsUsage, args: 1,
		setup: func(fs *flag.FlagSet) {
			fs.StringVar(&window, "window", "24h", "how far back to read, such as 6h or 168h")
			fs.IntVar(&limit, "limit", 20, "most raw results to list")
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			res, err := c.MonitorResultsFor(ctx, pos[0], window, limit)
			return res, func(w io.Writer) {
				tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
				_, _ = fmt.Fprintln(tw, "HOUR (UTC)\tCHECKS\tFAILED\tAVG MS\tMAX MS")
				for _, r := range res.Rollup {
					_, _ = fmt.Fprintf(tw, "%s\t%d\t%d\t%d\t%d\n", time.Unix(r.Bucket, 0).UTC().Format("2006-01-02 15:04"), r.Total, r.Failed, r.AvgLatencyMS, r.MaxLatencyMS)
				}
				_ = tw.Flush()
				_, _ = fmt.Fprintln(w)
				tw = tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
				_, _ = fmt.Fprintln(tw, "TIME (UTC)\tOK\tCODE\tMS\tREASON")
				for _, r := range res.Raw {
					_, _ = fmt.Fprintf(tw, "%s\t%t\t%d\t%d\t%s\n", time.Unix(r.At, 0).UTC().Format("2006-01-02 15:04:05"), r.OK, r.Code, r.LatencyMS, orDash(r.Reason))
				}
				_ = tw.Flush()
				if len(res.Locations) == 0 {
					return
				}
				_, _ = fmt.Fprintln(w)
				tw = tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
				_, _ = fmt.Fprintln(tw, "TIME (UTC)\tLOCATION\tSTATUS\tCODE\tMS\tREASON")
				for _, r := range res.Locations {
					_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%d\t%d\t%s\n", time.Unix(r.At, 0).UTC().Format("2006-01-02 15:04:05"), r.Location, r.Status, r.Code, r.LatencyMS, orDash(r.Reason))
				}
				_ = tw.Flush()
			}, err
		}}
}

func monitorsDeleteCommand() apiCmd {
	return apiCmd{label: "monitors delete", usage: monitorsUsage, args: 1,
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			err := c.DeleteMonitor(ctx, pos[0])
			return map[string]string{"deleted": pos[0]}, func(w io.Writer) { _, _ = fmt.Fprintf(w, "monitor %s deleted\n", pos[0]) }, err
		}}
}

func monitorsEditCommand(verb string) apiCmd {
	var f monitorFlags
	var clearHeaders bool
	set := map[string]bool{}
	var flags *flag.FlagSet
	return apiCmd{label: "monitors " + verb, usage: monitorsUsage, args: 1,
		setup: func(fs *flag.FlagSet) {
			f.bind(fs)
			fs.BoolVar(&clearHeaders, "clear-headers", false, "remove every stored request header")
			flags = fs
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			flags.Visit(func(fl *flag.Flag) { set[fl.Name] = true })
			patch, err := f.patch(set, clearHeaders)
			if err != nil {
				return nil, nil, err
			}
			if set["status-link"] || set["link-confirm"] || set["link-recovery"] {
				if err := f.patchLink(ctx, c, pos[0], set, &patch); err != nil {
					return nil, nil, err
				}
			}
			if patch == (apiclient.MonitorPatch{}) {
				return nil, nil, newValidationError("nothing to change, pass at least one flag such as --name, --url or --interval")
			}
			m, err := c.UpdateMonitor(ctx, pos[0], patch)
			return m, func(w io.Writer) {
				_, _ = fmt.Fprintf(w, "monitor %s updated: %s (%s %s every %ds, status link %t)\n", m.ID, m.Name, m.Kind, monitorTarget(m), m.IntervalSeconds, m.StatusLink)
			}, err
		}}
}

func ifSet[T any](set map[string]bool, name string, v T) *T {
	if !set[name] {
		return nil
	}
	return &v
}

// patch holds only the definition flags given on the command line.
func (f *monitorFlags) patch(set map[string]bool, clearHeaders bool) (apiclient.MonitorPatch, error) {
	p := apiclient.MonitorPatch{
		Name: ifSet(set, "name", f.name), URL: ifSet(set, "url", f.url), Method: ifSet(set, "method", f.method),
		Contains: ifSet(set, "contains", f.contains), FollowRedirects: ifSet(set, "follow-redirects", f.follow),
		Host: ifSet(set, "host", f.host), Port: ifSet(set, "port", f.port), NodeID: ifSet(set, "node", f.nodeID),
		Locations:       ifSet(set, "location", []string(f.locations)),
		IntervalSeconds: ifSet(set, "interval", int(f.interval/time.Second)), TimeoutMS: ifSet(set, "timeout", int(f.timeout/time.Millisecond)),
		SDKCheckIns:  ifSet(set, "sdk-check-ins", f.sdkCheckIns),
		GraceSeconds: ifSet(set, "grace", int(f.grace/time.Second)), WarnDays: ifSet(set, "warn-days", f.warnDays), CritDays: ifSet(set, "crit-days", f.critDays),
	}
	ranges, err := parseExpect(f.expect)
	if err != nil {
		return p, err
	}
	if ranges == nil {
		// null would read as absent, an empty list restores the default codes.
		ranges = []apiclient.MonitorRange{}
	}
	p.Expect = ifSet(set, "expect", ranges)
	if clearHeaders && set["header"] {
		return p, newValidationError("--header and --clear-headers are mutually exclusive")
	}
	headers, err := parseHeaders(f.headers)
	if err != nil {
		return p, err
	}
	if clearHeaders || set["header"] {
		p.Headers = &headers
	}
	return p, nil
}

// patchLink fills the link settings. The API replaces all three together, so the ones not given are read first.
func (f *monitorFlags) patchLink(ctx context.Context, c *Client, id string, set map[string]bool, p *apiclient.MonitorPatch) error {
	list, err := c.ListMonitors(ctx)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(list, func(m apiclient.Monitor) bool { return m.ID == id })
	if i < 0 {
		return newValidationError("monitor %q not found", id)
	}
	cur := list[i]
	if set["status-link"] {
		cur.StatusLink = f.statusLink
	}
	if set["link-confirm"] {
		cur.LinkConfirmFailures = f.linkConfirm
	}
	if set["link-recovery"] {
		cur.LinkRecoverySeconds = int(f.linkRecovery / time.Second)
	}
	p.StatusLink, p.LinkConfirmFailures, p.LinkRecoverySeconds = &cur.StatusLink, cur.LinkConfirmFailures, cur.LinkRecoverySeconds
	return nil
}

func monitorsEnabledCommand(verb string, enabled bool) apiCmd {
	return apiCmd{label: "monitors " + verb, usage: monitorsUsage, args: 1,
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			m, err := c.SetMonitorEnabled(ctx, pos[0], enabled)
			return m, func(w io.Writer) { _, _ = fmt.Fprintf(w, "monitor %s %sd\n", pos[0], verb) }, err
		}}
}
