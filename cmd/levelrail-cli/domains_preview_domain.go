package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

func previewDomainUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s domains preview-domain status [--json]
  %[1]s domains preview-domain set <domain> [--confirm] [--replace] [--json]
  %[1]s domains preview-domain clear [--confirm] [--json]
  %[1]s domains preview-domain check <domain> [--json]

check proves the connected DNS credential works for the domain (a temporary TXT probe is written
and removed) and exits non-zero when a step failed.

One wildcard domain for every preview. set and clear only preview unless --confirm is given;
clear removes only the record Levelrail created. Other previews.domain* options:
  %[1]s settings runtime set previews.domain_name_style readable
`, prog)
}

func runDomainsPreviewDomain(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, previewDomainUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, previewDomainUsage(prog))
		return exitOK
	case "status":
		return runPreviewDomainStatus(prog, args[1:], stdout, stderr, lookupEnv)
	case "set":
		return runPreviewDomainSet(prog, args[1:], stdout, stderr, lookupEnv)
	case "clear":
		return runPreviewDomainClear(prog, args[1:], stdout, stderr, lookupEnv)
	case "check":
		return runPreviewDomainCheck(prog, args[1:], stdout, stderr, lookupEnv)
	}
	_, _ = fmt.Fprintf(stderr, "%s: unknown domains preview-domain subcommand %q\n\n", prog, args[0])
	_, _ = fmt.Fprint(stderr, previewDomainUsage(prog))
	return exitUsage
}

func runPreviewDomainStatus(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c, code, ok := parseDBAccess(prog, "domains preview-domain status", "domains preview-domain status [--json]", args, 0, "", stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	st, err := c.client.PreviewDomainStatus(context.Background())
	if err != nil {
		return c.fail(fmt.Errorf("preview domain status: %w", err))
	}
	return c.result(st, func() { printPreviewDomainStatus(stdout, st) })
}

func printPreviewDomainStatus(out io.Writer, st apiclient.PreviewDomainStatus) {
	_, _ = fmt.Fprintf(out, "domain:       %s\n", dashIfEmpty(st.Domain))
	_, _ = fmt.Fprintf(out, "enabled:      %v\n", st.Enabled)
	if st.Enabled {
		_, _ = fmt.Fprintf(out, "zone found:   %v\n", st.ZoneFound)
		if st.Zone != "" {
			_, _ = fmt.Fprintf(out, "zone:         %s (%s)\n", st.Zone, dashIfEmpty(st.Provider))
		}
		_, _ = fmt.Fprintf(out, "wildcard:     %v %s\n", st.WildcardRecord, st.RecordValue)
		_, _ = fmt.Fprintf(out, "certificate:  %s\n", st.Certificate)
	}
	if st.PrivateTarget {
		_, _ = fmt.Fprintf(out, "warning:      the wildcard points at a private address (mode: %s); previews work only on that network\n", dashIfEmpty(st.PrivateIPMode))
	}
	for _, a := range st.NextActions {
		_, _ = fmt.Fprintf(out, "next:         %s\n", a)
	}
}

func runPreviewDomainSet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var confirm, replace bool
	c, code, ok := parseDBAccess(prog, "domains preview-domain set", "domains preview-domain set <domain> [--confirm] [--replace]", args, 1, "a domain", stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.BoolVar(&confirm, "confirm", false, "create the record and enable the preview domain (the default is a preview)")
		fs.BoolVar(&replace, "replace", false, "overwrite a different record already at this name")
	})
	if !ok {
		return code
	}
	res, err := c.client.SetupPreviewDomain(context.Background(), c.rest[0], confirm, replace)
	if err != nil {
		return c.failPreviewDomainSetup(err)
	}
	return c.result(res, func() {
		if res.DryRun {
			_, _ = fmt.Fprintf(stdout, "preview for *.%s (pass --confirm to create)\n", res.Domain)
		}
		printPreviewDomainDNS(stdout, res.DNS)
		if res.Enabled {
			_, _ = fmt.Fprintf(stdout, "preview domain enabled: %s\n", res.Domain)
		}
	})
}

// failPreviewDomainSetup shows the existing record on a 409; the API returns the plan as the body.
func (c dbAccessCall) failPreviewDomainSetup(err error) int {
	var apiErr *apiError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusConflict {
		var body apiclient.PreviewDomainSetup
		if json.Unmarshal([]byte(apiErr.Message), &body) == nil && body.Domain != "" {
			_, _ = fmt.Fprintf(c.stderr, "conflict: a different record already exists at *.%s\n", body.Domain)
			printPreviewDomainDNS(c.stderr, body.DNS)
			_, _ = fmt.Fprintln(c.stderr, "pass --replace to overwrite it")
			return exitCodeForError(err)
		}
	}
	return c.fail(fmt.Errorf("preview domain setup: %w", err))
}

func printPreviewDomainDNS(out io.Writer, d apiclient.DomainDNSResult) {
	if r := d.Record; r != nil {
		_, _ = fmt.Fprintf(out, "%s  %s  %s\n", r.Type, r.Name, r.Value)
	}
	for _, old := range d.Replaced {
		_, _ = fmt.Fprintf(out, "existing: %s  %s  %s\n", old.Type, old.Name, old.Value)
	}
	if d.DNS != "" {
		_, _ = fmt.Fprintf(out, "%s: %s\n", d.DNS, d.Message)
	}
}

func runPreviewDomainClear(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var confirm bool
	c, code, ok := parseDBAccess(prog, "domains preview-domain clear", "domains preview-domain clear [--confirm]", args, 0, "", stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.BoolVar(&confirm, "confirm", false, "remove the record and disable the preview domain (the default is a preview)")
	})
	if !ok {
		return code
	}
	ctx := context.Background()
	if !confirm {
		st, err := c.client.PreviewDomainStatus(ctx)
		if err != nil {
			return c.fail(fmt.Errorf("preview domain status: %w", err))
		}
		plan := map[string]any{"dry_run": true, "domain": st.Domain, "would_remove": st.Enabled && st.WildcardRecord}
		return c.result(plan, func() {
			if !st.Enabled {
				_, _ = fmt.Fprintln(stdout, "no preview domain is set")
				return
			}
			_, _ = fmt.Fprintf(stdout, "would disable %s and remove only the *.%s record Levelrail created (pass --confirm)\n", st.Domain, strings.TrimPrefix(st.Domain, "*."))
		})
	}
	res, err := c.client.DisablePreviewDomain(ctx)
	if err != nil {
		return c.fail(fmt.Errorf("clear preview domain: %w", err))
	}
	return c.result(res, func() {
		if !res.Disabled {
			_, _ = fmt.Fprintln(stdout, "no preview domain was set")
			return
		}
		_, _ = fmt.Fprintf(stdout, "preview domain %s disabled\n", res.Domain)
		for _, r := range res.Removed {
			_, _ = fmt.Fprintf(stdout, "%s %s: %s\n", r.Domain, r.DNS, r.Message)
		}
	})
}

func runPreviewDomainCheck(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c, code, ok := parseDBAccess(prog, "domains preview-domain check", "domains preview-domain check <domain>", args, 1, "a domain", stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	res, err := c.client.CheckPreviewDomain(context.Background(), c.rest[0])
	if err != nil {
		return c.fail(fmt.Errorf("preview domain check: %w", err))
	}
	if code := c.result(res, func() { printPreviewDomainCheck(stdout, res) }); code != exitOK {
		return code
	}
	if !res.OK {
		return exitCheckFailed
	}
	return exitOK
}

func printPreviewDomainCheck(out io.Writer, res apiclient.PreviewDomainCheck) {
	for _, s := range res.Steps {
		_, _ = fmt.Fprintf(out, "%-8s %-10s %s\n", s.Status, s.ID, s.Reason)
		if s.NextAction != "" {
			_, _ = fmt.Fprintf(out, "%-8s %-10s next: %s\n", "", "", s.NextAction)
		}
	}
	if len(res.ZonesSeen) > 0 {
		_, _ = fmt.Fprintf(out, "zones the token sees: %s\n", strings.Join(res.ZonesSeen, ", "))
	}
	for _, w := range res.Warnings {
		_, _ = fmt.Fprintf(out, "warning: %s\n", w)
	}
}
