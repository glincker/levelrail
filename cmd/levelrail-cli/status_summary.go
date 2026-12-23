package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/clistyle"
)

const (
	envStatusTimeout    = "LEVELRAIL_STATUS_TIMEOUT"
	envStatusMaxBackoff = "LEVELRAIL_STATUS_MAX_BACKOFF"
	envStatusAlertScan  = "LEVELRAIL_STATUS_ALERT_SCAN"

	defaultStatusTimeout    = 10 * time.Second
	defaultStatusMaxBackoff = time.Minute
	defaultStatusAlertScan  = 200
	// minStatusInterval keeps --watch from hammering the control plane.
	minStatusInterval = 2 * time.Second

	statusDeployRows = 5
	statusAlertRows  = 3
	statusUnhealthyN = 5
	statusWidth      = 80
	statusNameWidth  = 24
)

type statusServer struct {
	Host    string `json:"host"`
	Version string `json:"version"`
	Health  string `json:"health"`
}

type statusApp struct {
	Name  string `json:"name"`
	State string `json:"state"`
}

type statusApps struct {
	Counts    map[string]int `json:"counts"`
	Unhealthy []statusApp    `json:"unhealthy"`
}

type statusDeploy struct {
	App       string    `json:"app"`
	ID        string    `json:"id"`
	Result    string    `json:"result"`
	StartedAt time.Time `json:"started_at"`
}

type statusAlert struct {
	Name     string    `json:"name"`
	Severity string    `json:"severity"`
	Since    time.Time `json:"since"`
}

type statusAlerts struct {
	Firing int           `json:"firing"`
	Top    []statusAlert `json:"top"`
}

// statusSummary is the --json shape; Sys keeps the old docker fields, policy only feeds the upgrade notice.
type statusSummary struct {
	Server  statusServer      `json:"server"`
	Apps    statusApps        `json:"apps"`
	Deploys []statusDeploy    `json:"deploys"`
	Alerts  statusAlerts      `json:"alerts"`
	Errors  map[string]string `json:"errors"`

	Sys    systemStatusResource `json:"system"`
	policy *apiclient.UpgradePolicy
}

type statusConfig struct {
	timeout    time.Duration
	maxBackoff time.Duration
	alertScan  int
}

func statusConfigFromEnv(lookup func(string) (string, bool)) statusConfig {
	cfg := statusConfig{timeout: defaultStatusTimeout, maxBackoff: defaultStatusMaxBackoff, alertScan: defaultStatusAlertScan}
	if v, ok := lookup(envStatusTimeout); ok {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			cfg.timeout = d
		}
	}
	if v, ok := lookup(envStatusMaxBackoff); ok {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			cfg.maxBackoff = d
		}
	}
	if v, ok := lookup(envStatusAlertScan); ok {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			cfg.alertScan = n
		}
	}
	return cfg
}

// asciiName keeps terminal-control and non-ASCII bytes from server data off the screen.
func asciiName(s string, limit int) string {
	var b strings.Builder
	for _, r := range s {
		if r < 0x20 || r > 0x7e {
			r = '?'
		}
		b.WriteRune(r)
		if b.Len() >= limit {
			break
		}
	}
	return b.String()
}

func statusReason(err error) string {
	var apiErr *apiError
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timed out"
	case errors.As(err, &apiErr):
		return "http " + strconv.Itoa(apiErr.StatusCode)
	}
	first, _, _ := strings.Cut(err.Error(), "\n")
	return asciiName(first, 40)
}

func appBucket(s *apiclient.AppStatusSummary) string {
	switch {
	case s == nil:
		return "deploying"
	case s.Variant == "success":
		return "running"
	case s.Variant == "destructive":
		return "failed"
	case s.Label == "Asleep":
		return "asleep"
	case s.Label == "Stopped", s.Label == "Not deployed":
		return "stopped"
	}
	return "deploying"
}

func severityRank(s string) int {
	switch strings.ToLower(s) {
	case "critical":
		return 0
	case "warning":
		return 1
	case "info":
		return 2
	}
	return 3
}

// firingAlerts keeps rules whose newest history entry is a fire, so resolved ones drop out.
func firingAlerts(entries []apiclient.AlertHistoryEntry) []statusAlert {
	latest := map[string]apiclient.AlertHistoryEntry{}
	for _, e := range entries {
		if e.Event != "fired" && e.Event != "resolved" {
			continue
		}
		k := e.RuleID + "|" + e.ResourceID + "|" + e.App + "|" + e.Node
		if cur, ok := latest[k]; !ok || e.At.After(cur.At) {
			latest[k] = e
		}
	}
	var out []statusAlert
	for _, e := range latest {
		if e.Event == "fired" {
			out = append(out, statusAlert{Name: e.RuleName, Severity: e.Severity, Since: e.At})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if ri, rj := severityRank(out[i].Severity), severityRank(out[j].Severity); ri != rj {
			return ri < rj
		}
		if !out[i].Since.Equal(out[j].Since) {
			return out[i].Since.Before(out[j].Since)
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// collectStatus runs every call concurrently; only the system status failing fails the whole summary.
func collectStatusSummary(ctx context.Context, c *Client, cfg statusConfig) (statusSummary, error) {
	s := statusSummary{
		Apps:    statusApps{Counts: map[string]int{"running": 0, "deploying": 0, "failed": 0, "stopped": 0, "asleep": 0}, Unhealthy: []statusApp{}},
		Deploys: []statusDeploy{},
		Alerts:  statusAlerts{Top: []statusAlert{}},
		Errors:  map[string]string{},
	}
	s.Server.Host = asciiName(c.BaseURL(), 40)
	var (
		mu      sync.Mutex
		wg      sync.WaitGroup
		sysErr  error
		apps    []apiclient.AppResource
		deploys apiclient.DeploymentList
		history []apiclient.AlertHistoryEntry
	)
	call := func(section string, fn func(ctx context.Context) error) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cctx, cancel := context.WithTimeout(ctx, cfg.timeout)
			defer cancel()
			err := fn(cctx)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
			case section == "server":
				sysErr = err
			default:
				s.Errors[section] = statusReason(err)
			}
		}()
	}
	call("server", func(ctx context.Context) (err error) { s.Sys, err = c.GetSystemStatus(ctx); return })
	call("version", func(ctx context.Context) error {
		up, err := c.GetUpdates(ctx)
		if err == nil {
			s.Server.Version = asciiName(apiclient.CleanServerVersion(up.CurrentVersion), 16)
		}
		// Best effort: an older server or a restricted token just omits the version.
		return nil
	})
	call("policy", func(ctx context.Context) error {
		if p, err := c.GetUpgradePolicy(ctx); err == nil {
			s.policy = &p
		}
		return nil
	})
	call("apps", func(ctx context.Context) (err error) { apps, err = c.ListApps(ctx); return })
	call("deploys", func(ctx context.Context) (err error) {
		deploys, err = c.ListDeployments(ctx, apiclient.DeploymentListOptions{Limit: statusDeployRows})
		return
	})
	call("alerts", func(ctx context.Context) (err error) {
		history, err = c.ListAlertHistory(ctx, apiclient.AlertHistoryQuery{Limit: cfg.alertScan})
		return
	})
	wg.Wait()
	if sysErr != nil {
		return s, sysErr
	}
	s.Server.Health = "ok"
	if !s.Sys.DockerConnected && s.Sys.DockerError != "" {
		s.Server.Health = "degraded"
	}
	if _, bad := s.Errors["apps"]; !bad {
		for _, a := range apps {
			b := appBucket(a.Status)
			s.Apps.Counts[b]++
			if b == "failed" && len(s.Apps.Unhealthy) < statusUnhealthyN {
				s.Apps.Unhealthy = append(s.Apps.Unhealthy, statusApp{Name: asciiName(a.Name, statusNameWidth), State: b})
			}
		}
	}
	for i, d := range deploys.Items {
		if i >= statusDeployRows {
			break
		}
		s.Deploys = append(s.Deploys, statusDeploy{App: asciiName(d.App, statusNameWidth), ID: asciiName(d.ID, 8), Result: asciiName(d.Status, 12), StartedAt: d.StartedAt})
	}
	firing := firingAlerts(history)
	s.Alerts.Firing = len(firing)
	for i, a := range firing {
		if i >= statusAlertRows {
			break
		}
		a.Name, a.Severity = asciiName(a.Name, statusNameWidth), asciiName(a.Severity, 10)
		s.Alerts.Top = append(s.Alerts.Top, a)
	}
	return s, nil
}

func statusAge(now, t time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return strconv.Itoa(int(d/time.Minute)) + "m ago"
	case d < 48*time.Hour:
		return strconv.Itoa(int(d/time.Hour)) + "h ago"
	}
	return strconv.Itoa(int(d/(24*time.Hour))) + "d ago"
}

func unavailable(s statusSummary, section string) (string, bool) {
	r, bad := s.Errors[section]
	return "unavailable (" + r + ")", bad
}

// printStatusSummary writes the one-screen view; meaning is in words, color only repeats it.
func printStatusSummary(w io.Writer, st clistyle.Styler, prog string, s statusSummary, now time.Time, staleSince *time.Time) {
	p := func(format string, a ...any) { _, _ = fmt.Fprintf(w, format, a...) }
	if staleSince != nil {
		p("%s\n", st.Warn("STALE: server unreachable, showing data from "+statusAge(now, *staleSince)))
	}
	health := st.OK("ok")
	if s.Server.Health != "ok" {
		health = st.Fail("DEGRADED")
	}
	ver := s.Server.Version
	if ver == "" {
		ver = "version unknown"
	}
	p("%-9s %s  %s  %s\n", "Server", s.Server.Host, ver, health)
	if s.Server.Health != "ok" {
		p("  %s %s\n", st.Fail("!"), st.Fail("Docker is not responding, deploys and restarts will fail"))
	}

	var next []string
	if msg, bad := unavailable(s, "apps"); bad {
		p("%-9s %s\n", "Apps", st.Muted(msg))
	} else {
		c := s.Apps.Counts
		asleep := ""
		if c["asleep"] > 0 {
			asleep = fmt.Sprintf(", %d asleep", c["asleep"])
		}
		p("%-9s %d running, %d deploying, %d failed, %d stopped%s\n", "Apps", c["running"], c["deploying"], c["failed"], c["stopped"], asleep)
		for _, a := range s.Apps.Unhealthy {
			p("  %s %-*s %s\n", st.Fail("!"), statusNameWidth, a.Name, st.Fail(a.State))
		}
		if c["failed"] > 0 {
			next = append(next, prog+" logs "+firstOr(s.Apps.Unhealthy))
		}
	}
	if msg, bad := unavailable(s, "deploys"); bad {
		p("%-9s %s\n", "Deploys", st.Muted(msg))
	} else if len(s.Deploys) == 0 {
		p("%-9s none yet\n", "Deploys")
	} else {
		p("%-9s last %d\n", "Deploys", len(s.Deploys))
		for _, d := range s.Deploys {
			res := st.Muted(d.Result)
			switch d.Result {
			case "succeeded", "success", "live":
				res = st.OK(d.Result)
			case "failed", "error":
				res = st.Fail(d.Result)
			}
			p("  %-*s %-8s %s  %s\n", statusNameWidth, d.App, d.ID, res+strings.Repeat(" ", max(0, 12-len(d.Result))), statusAge(now, d.StartedAt))
		}
	}
	if msg, bad := unavailable(s, "alerts"); bad {
		p("%-9s %s\n", "Alerts", st.Muted(msg))
	} else {
		if s.Alerts.Firing == 0 {
			p("%-9s %s\n", "Alerts", "none firing")
		} else {
			p("%-9s %s\n", "Alerts", st.Fail(strconv.Itoa(s.Alerts.Firing)+" firing"))
			next = append(next, prog+" alerts inbox")
		}
		for _, a := range s.Alerts.Top {
			p("  %-10s %-*s since %s\n", a.Severity, statusNameWidth, a.Name, statusAge(now, a.Since))
		}
	}
	if s.Server.Health != "ok" {
		next = append([]string{prog + " doctor"}, next...)
	}
	for _, n := range next {
		p("%s\n", st.Hint("next: "+n))
	}
}

func firstOr(apps []statusApp) string {
	if len(apps) == 0 {
		return "<app>"
	}
	return apps[0].Name
}

// printLegacyStatus keeps the pre-summary lines so scripts that grep them still work.
func printLegacyStatus(w io.Writer, prog string, s statusSummary) {
	printSystemStatusHuman(w, s.Sys)
	if s.Server.Version != "" {
		_, _ = fmt.Fprintf(w, "server version:      %s (cli %s)\n", s.Server.Version, displayCLIVersion(localVersionInfo()))
	}
	if s.policy != nil {
		printUpgradeNotice(w, prog, *s.policy)
	}
}

// statusDeps are the seams watch tests replace; production wires the real clock and terminal.
type statusDeps struct {
	now   func() time.Time
	sleep func(ctx context.Context, d time.Duration) bool
	tty   bool
}

func realStatusDeps(stdout io.Writer) statusDeps {
	return statusDeps{
		now: time.Now,
		sleep: func(ctx context.Context, d time.Duration) bool {
			t := time.NewTimer(d)
			defer t.Stop()
			select {
			case <-ctx.Done():
				return false
			case <-t.C:
				return true
			}
		},
		tty: writerIsTerminal(stdout),
	}
}

// watchBackoff doubles the wait per consecutive failure up to the cap.
func watchBackoff(interval time.Duration, fails int, limit time.Duration) time.Duration {
	d := interval
	for i := 0; i < fails && d < limit; i++ {
		d *= 2
	}
	return min(d, max(limit, interval))
}

// runStatusWatch redraws until ctx ends; the last good frame stays on screen, marked stale, while fetch fails.
func runStatusWatch(ctx context.Context, out, errOut io.Writer, d statusDeps, cfg statusConfig, interval time.Duration, jsonOut bool, st clistyle.Styler, prog string, fetch func(context.Context) (statusSummary, error)) int {
	if !d.tty || ciMode || jsonOut {
		_, _ = fmt.Fprintf(errOut, "error: --watch needs an interactive terminal\nnext:  use %s status --json in scripts\n", prog)
		return exitUsage
	}
	interval = max(interval, minStatusInterval)
	_, _ = io.WriteString(out, "\x1b[?25l")
	defer func() { _, _ = io.WriteString(out, "\x1b[?25h") }()
	var (
		last   *statusSummary
		lastAt time.Time
		fails  int
	)
	for {
		s, err := fetch(ctx)
		if ctx.Err() != nil {
			return exitOK
		}
		var buf bytes.Buffer
		buf.WriteString("\x1b[H\x1b[2J")
		if err == nil {
			last, lastAt, fails = &s, d.now(), 0
			printStatusSummary(&buf, st, prog, s, d.now(), nil)
		} else {
			fails++
			if last != nil {
				printStatusSummary(&buf, st, prog, *last, d.now(), &lastAt)
			}
			_, _ = fmt.Fprintf(&buf, "%s\n", st.Fail("unreachable ("+statusReason(err)+"), retrying"))
		}
		_, _ = out.Write(buf.Bytes())
		if !d.sleep(ctx, watchBackoff(interval, fails, cfg.maxBackoff)) {
			return exitOK
		}
	}
}

func statusWatchContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt)
}

func writerIsTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	return ok && isTerminal(f)
}
