package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/trafficpolicy"
)

var redirectCSVHeader = []string{"app", "domain", "target_url", "status_code"}

type redirectRow struct {
	Line   int    `json:"line"`
	App    string `json:"app"`
	Domain string `json:"domain"`
	Target string `json:"target_url"`
	Status int    `json:"status_code"`
	// Action is add, change or unchanged.
	Action string `json:"action,omitempty"`
}

type redirectImport struct {
	Applied  int           `json:"applied"`
	DryRun   bool          `json:"dry_run"`
	Rows     []redirectRow `json:"rows"`
	Problems []string      `json:"problems"`
}

type domainOwner struct{ app, domain string }

// appDomains maps each lowercased app domain to its app.
func appDomains(ctx context.Context, client *apiclient.Client) (map[string]domainOwner, error) {
	// ref: 368eeac173b2
	all, err := client.ListDomains(ctx)
	if err != nil {
		return nil, fmt.Errorf("list domains: %w", err)
	}
	out := map[string]domainOwner{}
	for _, d := range all {
		if d.Automatic || d.Preview || d.ServiceName == "" || (d.Kind != "" && d.Kind != "app") {
			continue
		}
		out[strings.ToLower(d.Domain)] = domainOwner{app: d.ServiceName, domain: d.Domain}
	}
	return out, nil
}

func currentRedirects(ctx context.Context, client *apiclient.Client, owned map[string]domainOwner) (map[string]trafficpolicy.HostRedirect, error) {
	out := map[string]trafficpolicy.HostRedirect{}
	for host, o := range owned {
		rd, err := client.GetDomainRedirect(ctx, o.app, o.domain)
		if isAPINotFound(err) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("read the redirect of %s: %w", o.domain, err)
		}
		if rd.Enabled {
			out[host] = trafficpolicy.HostRedirect{TargetURL: rd.TargetURL, StatusCode: rd.StatusCode}
		}
	}
	return out, nil
}

// parseRedirectCSV reads the file and names every bad or repeated row by line.
func parseRedirectCSV(data []byte) (rows []redirectRow, problems []string, err error) {
	r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))))
	r.FieldsPerRecord = -1
	r.TrimLeadingSpace = true
	header, err := r.Read()
	if err != nil || !slices.Equal(header, redirectCSVHeader) {
		return nil, nil, fmt.Errorf("the first line must be %s", strings.Join(redirectCSVHeader, ","))
	}
	seen := map[string]int{}
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			return rows, problems, nil
		}
		if err != nil {
			return nil, nil, fmt.Errorf("read CSV: %w", err)
		}
		line, _ := r.FieldPos(0)
		bad := func(format string, a ...any) {
			problems = append(problems, fmt.Sprintf("line %d: ", line)+fmt.Sprintf(format, a...))
		}
		if len(rec) != len(redirectCSVHeader) {
			bad("expected %d columns, got %d", len(redirectCSVHeader), len(rec))
			continue
		}
		row := redirectRow{Line: line, App: strings.TrimSpace(rec[0]), Domain: strings.ToLower(strings.TrimSpace(rec[1])), Target: strings.TrimSpace(rec[2]), Status: 301}
		if s := strings.TrimSpace(rec[3]); s != "" {
			n, err := strconv.Atoi(s)
			if err != nil || !trafficpolicy.AliasStatuses[n] {
				bad("status_code must be 301, 302, 307 or 308")
				continue
			}
			row.Status = n
		}
		u, uerr := url.Parse(row.Target)
		switch {
		case row.App == "" || row.Domain == "":
			bad("app and domain are required")
		case uerr != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "":
			bad("target_url must be an absolute http or https URL")
		case seen[row.Domain] != 0:
			bad("%s is already listed on line %d", row.Domain, seen[row.Domain])
		default:
			seen[row.Domain] = line
			rows = append(rows, row)
		}
	}
}

// planRedirects sets each row's action and reports domains the app does not
// have and loops across the saved and imported redirects together.
func planRedirects(rows []redirectRow, owned map[string]domainOwner, current map[string]trafficpolicy.HostRedirect) []string {
	var problems []string
	after := map[string]trafficpolicy.HostRedirect{}
	for host, rd := range current {
		after[host] = rd
	}
	for _, row := range rows {
		after[row.Domain] = trafficpolicy.HostRedirect{TargetURL: row.Target, StatusCode: row.Status}
	}
	for i := range rows {
		row := &rows[i]
		if o, ok := owned[row.Domain]; !ok || o.app != row.App {
			problems = append(problems, fmt.Sprintf("line %d: %s is not a domain of app %s", row.Line, row.Domain, row.App))
			continue
		}
		switch old, ok := current[row.Domain]; {
		case !ok:
			row.Action = "add"
		case old.TargetURL == row.Target && old.StatusCode == row.Status:
			row.Action = "unchanged"
		default:
			row.Action = "change"
		}
		if err := trafficpolicy.CheckRedirectLoop(after, row.Domain, trafficpolicy.TargetHost(row.Target)); err != nil {
			problems = append(problems, fmt.Sprintf("line %d: %v", row.Line, err))
		}
	}
	return problems
}

func runRedirectsExport(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := "domains redirects export"
	var out string
	usage := fmt.Sprintf("Usage:\n  %s %s [--out FILE] [flags]\n\nWrites the target redirects of all app domains as CSV (%s).\n%s", prog, label, strings.Join(redirectCSVHeader, ","), commonFlagsHelp)
	c, code, ok := parseCLICall(prog, label, usage, args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&out, "out", "", "write the export to this file")
	})
	if !ok {
		return code
	}
	if c.fs.NArg() != 0 {
		_, _ = fmt.Fprint(stderr, usage)
		return exitUsage
	}
	ctx := context.Background()
	owned, err := appDomains(ctx, c.client)
	if err != nil {
		return c.fail(err)
	}
	current, err := currentRedirects(ctx, c.client, owned)
	if err != nil {
		return c.fail(err)
	}
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write(redirectCSVHeader)
	hosts := make([]string, 0, len(current))
	for host := range current {
		hosts = append(hosts, host)
	}
	slices.Sort(hosts)
	for _, host := range hosts {
		_ = w.Write([]string{owned[host].app, owned[host].domain, current[host].TargetURL, strconv.Itoa(current[host].StatusCode)})
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return c.fail(fmt.Errorf("encode CSV: %w", err))
	}
	if out == "" {
		_, _ = stdout.Write(buf.Bytes())
		return exitOK
	}
	if err := os.WriteFile(out, buf.Bytes(), 0o600); err != nil {
		return c.fail(fmt.Errorf("write %s: %w", out, err))
	}
	_, _ = fmt.Fprintf(stdout, "wrote %s (%d redirects)\n", out, len(hosts))
	return exitOK
}

func runRedirectsImport(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := "domains redirects import"
	var yes bool
	usage := fmt.Sprintf("Usage:\n  %s %s <file.csv> [--yes] [flags]\n\nReads %s. Without --yes it only shows what would change. Nothing is applied\nwhile any line has a problem. Redirects missing from the file are kept.\n%s", prog, label, strings.Join(redirectCSVHeader, ","), commonFlagsHelp)
	c, code, ok := parseCLICall(prog, label, usage, args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.BoolVar(&yes, "yes", false, "apply the changes")
	})
	if !ok {
		return code
	}
	if c.fs.NArg() != 1 {
		_, _ = fmt.Fprint(stderr, usage)
		return exitUsage
	}
	data, err := os.ReadFile(c.fs.Arg(0)) //nolint:gosec // operator-supplied local path, the CLI's documented input
	if err != nil {
		return c.fail(fmt.Errorf("read %s: %w", c.fs.Arg(0), err))
	}
	rows, problems, err := parseRedirectCSV(data)
	if err != nil {
		return c.invalid("%v", err)
	}
	ctx := context.Background()
	owned, err := appDomains(ctx, c.client)
	if err != nil {
		return c.fail(err)
	}
	current, err := currentRedirects(ctx, c.client, owned)
	if err != nil {
		return c.fail(err)
	}
	problems = append(problems, planRedirects(rows, owned, current)...)
	if len(problems) > 0 {
		for _, p := range problems {
			_, _ = fmt.Fprintln(stderr, safeTerminalText(p))
		}
		return c.invalid("%d problem(s) in the file, nothing was changed", len(problems))
	}
	res := redirectImport{DryRun: !yes, Rows: rows, Problems: []string{}}
	if yes {
		for _, row := range rows {
			if row.Action == "unchanged" {
				continue
			}
			o := owned[row.Domain]
			if _, err := c.client.SetDomainRedirect(ctx, o.app, o.domain, setDomainRedirectRequest{TargetURL: row.Target, StatusCode: row.Status}); err != nil {
				return c.fail(fmt.Errorf("line %d (%d applied before it): %w", row.Line, res.Applied, err))
			}
			res.Applied++
		}
	}
	return c.render(res, func() {
		for _, row := range rows {
			_, _ = fmt.Fprintf(stdout, "line %d: %-9s %s -> %s (%d)\n", row.Line, row.Action, safeTerminalText(row.Domain), safeTerminalText(row.Target), row.Status)
		}
		if res.DryRun {
			_, _ = fmt.Fprintln(stdout, "dry run, add --yes to apply")
			return
		}
		_, _ = fmt.Fprintf(stdout, "applied %d\n", res.Applied)
	})
}
