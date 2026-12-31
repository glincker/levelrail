package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	importMinInterval = 60
	importTimeoutMS   = 5000
	importMaxFile     = 5 << 20
)

var (
	importMethods = []string{"", "GET", "HEAD", "POST", "PUT"}
	robotKinds    = map[int]string{1: "http", 2: "keyword", 3: "ping", 4: "port"}
)

type importSkip struct {
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

type importReport struct {
	DryRun   bool                `json:"dry_run"`
	Monitors []apiclient.Monitor `json:"monitors"`
	Skipped  []importSkip        `json:"skipped"`
	Stripped []string            `json:"stripped,omitempty"`
	Created  []string            `json:"created,omitempty"`
	Failed   []importSkip        `json:"failed,omitempty"`
}

// importSource is one entry of either export format.
type importSource struct {
	name, kind, url, host, method, keyword string
	port, interval                         int
	expect                                 []apiclient.MonitorRange
	inverted, paused, stripped             bool
}

// looseInt accepts the numbers and numeric strings both tools write.
type looseInt int

func (n *looseInt) UnmarshalJSON(b []byte) error { //nolint:unparam // json.Unmarshaler signature
	// ref: bae81a1f128b
	v, _ := strconv.Atoi(strings.Trim(string(b), `"`))
	*n = looseInt(v)
	return nil
}

type kumaMonitor struct {
	Name          string   `json:"name"`
	Type          string   `json:"type"`
	URL           string   `json:"url"`
	Hostname      string   `json:"hostname"`
	Port          looseInt `json:"port"`
	Interval      looseInt `json:"interval"`
	Method        string   `json:"method"`
	Keyword       string   `json:"keyword"`
	InvertKeyword any      `json:"invertKeyword"`
	UpsideDown    any      `json:"upsideDown"`
	Active        any      `json:"active"`
	Codes         []string `json:"accepted_statuscodes"`
	Headers       string   `json:"headers"`
	User          string   `json:"basic_auth_user"`
}

type robotMonitor struct {
	Name        string   `json:"friendly_name"`
	Type        looseInt `json:"type"`
	URL         string   `json:"url"`
	Port        looseInt `json:"port"`
	Interval    looseInt `json:"interval"`
	KeywordType looseInt `json:"keyword_type"`
	Keyword     string   `json:"keyword_value"`
	Status      *int     `json:"status"`
	User        string   `json:"http_username"`
}

func exportFlagSet(v any) bool { return v == true || v == float64(1) }

// parseMonitorExport reads an Uptime Kuma backup or an UptimeRobot getMonitors response.
func parseMonitorExport(data []byte) ([]importSource, error) {
	var file struct {
		MonitorList json.RawMessage `json:"monitorList"`
		Monitors    []robotMonitor  `json:"monitors"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, newValidationError("not a JSON export: %v", err)
	}
	var out []importSource
	switch {
	case len(file.MonitorList) > 0:
		var list []kumaMonitor
		if err := json.Unmarshal(file.MonitorList, &list); err != nil {
			var byID map[string]kumaMonitor
			if err := json.Unmarshal(file.MonitorList, &byID); err != nil {
				return nil, newValidationError("monitorList is not readable: %v", err)
			}
			keys := make([]string, 0, len(byID))
			for k := range byID {
				keys = append(keys, k)
			}
			slices.Sort(keys)
			for _, k := range keys {
				list = append(list, byID[k])
			}
		}
		for _, m := range list {
			var expect []apiclient.MonitorRange
			for _, c := range m.Codes {
				if r, err := parseExpect(c); err == nil {
					expect = append(expect, r...)
				}
			}
			out = append(out, importSource{name: strings.TrimSpace(m.Name), kind: m.Type, url: m.URL, host: m.Hostname,
				method: strings.ToUpper(m.Method), keyword: m.Keyword, port: int(m.Port), interval: int(m.Interval), expect: expect,
				inverted: exportFlagSet(m.InvertKeyword) || exportFlagSet(m.UpsideDown), paused: m.Active != nil && !exportFlagSet(m.Active),
				stripped: m.Headers != "" || m.User != ""})
		}
	case file.Monitors != nil:
		for _, m := range file.Monitors {
			s := importSource{name: strings.TrimSpace(m.Name), kind: robotKinds[int(m.Type)], port: int(m.Port), interval: int(m.Interval),
				keyword: m.Keyword, paused: m.Status != nil && *m.Status == 0, stripped: m.User != ""}
			switch s.kind {
			case "http", "keyword":
				s.url = m.URL
				// keyword_type 1 alerts when the text appears, which cannot be expressed here.
				s.inverted = s.kind == "keyword" && m.KeywordType == 1
			default:
				s.host = m.URL
			}
			out = append(out, s)
		}
	default:
		return nil, newValidationError("not an Uptime Kuma backup or an UptimeRobot getMonitors response")
	}
	return out, nil
}

// convertImport returns the monitor to create, or why the entry is left out.
func convertImport(s importSource) (apiclient.Monitor, string) {
	m := apiclient.Monitor{Name: s.name, IntervalSeconds: max(importMinInterval, s.interval), TimeoutMS: importTimeoutMS}
	if s.paused {
		off := false
		m.Enabled = &off
	}
	switch {
	case s.inverted:
		return m, "inverted check is not supported"
	case s.name == "":
		return m, "no name"
	}
	switch s.kind {
	case "http", "keyword":
		u, err := url.Parse(s.url)
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return m, "no usable target"
		}
		if u.User != nil {
			return m, "URL carries a login"
		}
		if !slices.Contains(importMethods, s.method) {
			return m, "method is not supported"
		}
		m.Kind, m.URL, m.Expect = "http", s.url, s.expect
		if s.method != "GET" {
			m.Method = s.method
		}
		if s.kind == "keyword" {
			m.Contains = s.keyword
		}
	case "port", "tcp":
		if s.host == "" || s.port < 1 || s.port > 65535 {
			return m, "no usable target"
		}
		m.Kind, m.Host, m.Port = "tcp", s.host, s.port
	case "ping", "dns":
		if s.host == "" {
			return m, "no usable target"
		}
		m.Kind, m.Host = s.kind, s.host
	default:
		return m, "monitor type is not supported"
	}
	return m, ""
}

func planMonitorImport(sources []importSource, existing []apiclient.Monitor) importReport {
	seen := map[string]bool{}
	for _, m := range existing {
		seen[strings.ToLower(m.Name)] = true
	}
	rep := importReport{Monitors: []apiclient.Monitor{}, Skipped: []importSkip{}}
	for _, s := range sources {
		key := strings.ToLower(s.name)
		m, reason := convertImport(s)
		if seen[key] {
			reason = "a monitor with this name already exists"
		}
		if reason != "" {
			rep.Skipped = append(rep.Skipped, importSkip{s.name, reason})
			continue
		}
		seen[key] = true
		rep.Monitors = append(rep.Monitors, m)
		if s.stripped {
			rep.Stripped = append(rep.Stripped, s.name)
		}
	}
	return rep
}

func printMonitorImport(w io.Writer, rep importReport) {
	for _, m := range rep.Monitors {
		_, _ = fmt.Fprintf(w, "  %-5s %-30s %s\n", m.Kind, m.Name, monitorTarget(m))
	}
	for _, s := range rep.Skipped {
		_, _ = fmt.Fprintf(w, "skipped %s: %s\n", s.Name, s.Reason)
	}
	for _, f := range rep.Failed {
		_, _ = fmt.Fprintf(w, "failed %s: %s\n", f.Name, f.Reason)
	}
	if len(rep.Stripped) > 0 {
		_, _ = fmt.Fprintf(w, "headers and logins are not imported, add them to: %s\n", strings.Join(rep.Stripped, ", "))
	}
	_, _ = fmt.Fprintf(w, "%d to create, %d created, %d skipped, %d failed\n", len(rep.Monitors), len(rep.Created), len(rep.Skipped), len(rep.Failed))
}

func readMonitorExport(path string) ([]byte, error) {
	f, err := os.Open(path) //nolint:gosec // the operator names the file to import
	if err != nil {
		return nil, newValidationError("open %s: %v", path, err)
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, importMaxFile+1))
	if err != nil {
		return nil, newValidationError("read %s: %v", path, err)
	}
	if len(data) > importMaxFile {
		return nil, newValidationError("%s is larger than %s", path, humanBytes(importMaxFile))
	}
	return data, nil
}

func runMonitorsImport(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var dryRun, yes bool
	c, code, ok := parseCLICall(prog, "monitors import", monitorsUsage(prog), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.BoolVar(&dryRun, "dry-run", false, "list what would be created and change nothing")
		fs.BoolVar(&yes, "yes", false, "create without asking")
	})
	if !ok {
		return code
	}
	if c.fs.NArg() != 1 {
		return c.invalid("monitors import needs one export file")
	}
	data, err := readMonitorExport(c.fs.Arg(0))
	if err != nil {
		return c.fail(err)
	}
	sources, err := parseMonitorExport(data)
	if err != nil {
		return c.fail(err)
	}
	ctx := context.Background()
	existing, err := c.client.ListMonitors(ctx)
	if err != nil {
		return c.fail(monitorsError(prog, "list monitors", err))
	}
	rep := planMonitorImport(sources, existing)
	rep.DryRun = dryRun
	if dryRun || len(rep.Monitors) == 0 {
		return c.render(rep, func() { printMonitorImport(stdout, rep) })
	}
	if !yes {
		printMonitorImport(stderr, rep)
		if err := confirmAction(os.Stdin, stderr, fmt.Sprintf("Create %d monitors", len(rep.Monitors)), false, "--yes"); err != nil {
			return c.fail(err)
		}
	}
	for _, m := range rep.Monitors {
		if _, err := c.client.CreateMonitor(ctx, m); err != nil {
			rep.Failed = append(rep.Failed, importSkip{m.Name, err.Error()})
			continue
		}
		rep.Created = append(rep.Created, m.Name)
	}
	if code := c.render(rep, func() { printMonitorImport(stdout, rep) }); code != exitOK {
		return code
	}
	if len(rep.Failed) > 0 {
		return exitCheckFailed
	}
	return exitOK
}
