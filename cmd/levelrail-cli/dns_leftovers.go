package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	dnsLeftoversListUsage   = "dns leftovers [zone] [flags]"
	dnsLeftoversDeleteUsage = "dns leftovers delete <zone> --name N [--name N] | --all [--dry-run] [--yes]"
)

// runDNSLeftovers implements "dns leftovers [zone]" and "dns leftovers delete <zone>".
func runDNSLeftovers(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 669dfb6067eb
	if len(args) > 0 && args[0] == "delete" {
		return runDNSLeftoversDelete(prog, args[1:], stdout, stderr, lookupEnv)
	}
	want := 0
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		want = 1
	}
	var provider string
	c, code, ok := parseDBAccess(prog, "dns leftovers", dnsLeftoversListUsage, args, want, "a zone", stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&provider, "provider", "", "DNS provider, when more than one is connected")
	})
	if !ok {
		return code
	}
	ctx := context.Background()
	type target struct{ provider, zone string }
	var zones []target
	for _, z := range c.rest {
		zones = append(zones, target{provider, z})
	}
	if want == 0 {
		list, err := c.client.ListDNSZones(ctx, provider)
		if err != nil {
			return c.fail(fmt.Errorf("list dns zones: %w", err))
		}
		for _, z := range list.Zones {
			zones = append(zones, target{z.Provider, z.Name})
		}
	}
	out := make([]apiclient.DNSLeftovers, 0, len(zones))
	for _, z := range zones {
		res, err := c.client.ListDNSLeftovers(ctx, z.provider, z.zone)
		if err != nil {
			return c.fail(fmt.Errorf("check zone %q: %w", z.zone, err))
		}
		out = append(out, res)
	}
	return c.result(out, func() {
		for _, res := range out {
			printDNSLeftovers(stdout, res.Zone, deletableLeftovers(res.Records), len(res.Records))
			for _, r := range res.Records {
				if r.Group == "missing_target" {
					_, _ = fmt.Fprintf(stdout, "%s %s: %s\n", r.FQDN, r.Type, leftoverReason(r.Reason))
				}
			}
			if res.ZoneIsBase {
				_, _ = fmt.Fprintln(stdout, "Automatic host names are made under this whole zone, so every name counts as in use.")
			}
			if !res.ReferencesChecked {
				_, _ = fmt.Fprintln(stdout, "Not checked: not every DNS account can be read, so no record is offered.")
			}
			if !res.AddressKnown {
				_, _ = fmt.Fprintln(stdout, "No public address is known for this server, so no record is reported as pointing here.")
			}
		}
	})
}

func deletableLeftovers(records []apiclient.DNSLeftover) []apiclient.DNSLeftover {
	return slices.DeleteFunc(slices.Clone(records), func(r apiclient.DNSLeftover) bool { return !r.Deletable })
}

func leftoverReason(reason string) string {
	switch reason {
	case "nothing_serves":
		return "points here, Levelrail does not serve this name"
	case "target_missing":
		return "its target is not in the zone; not offered, providers may serve it outside their records"
	}
	return reason
}

func printDNSLeftovers(w io.Writer, zone string, rows []apiclient.DNSLeftover, total int) {
	_, _ = fmt.Fprintf(w, "%s: %d of %d address records look left over\n", zone, len(rows), total)
	if len(rows) == 0 {
		return
	}
	tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "NAME\tTYPE\tVALUE\tWHY")
	for _, r := range rows {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", r.Name, r.Type, strings.Join(r.Values, ","), leftoverReason(r.Reason))
	}
	_ = tw.Flush()
}

func runDNSLeftoversDelete(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var (
		provider, backup string
		names            stringList
		all, dryRun, yes bool
		batch            int
	)
	c, code, ok := parseDBAccess(prog, "dns leftovers delete", dnsLeftoversDeleteUsage, args, 1, "a zone", stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&provider, "provider", "", "DNS provider, when more than one is connected")
		fs.Var(&names, "name", "record name to delete, relative to the zone; repeat for more")
		fs.BoolVar(&all, "all", false, "delete every leftover record of the zone")
		fs.BoolVar(&dryRun, "dry-run", false, "only show what would be deleted")
		fs.BoolVar(&yes, "yes", false, "delete the listed records")
		fs.StringVar(&backup, "backup", "", "zone export to write first (default <zone>-before-delete-<time>.json)")
		fs.IntVar(&batch, "batch", 20, "records per request, at most the server's dns.leftovers_delete_max")
	})
	if !ok {
		return code
	}
	if all == (len(names) > 0) || batch < 1 {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s %s\n", prog, dnsLeftoversDeleteUsage)
		return exitUsage
	}
	ctx := context.Background()
	zone := c.rest[0]
	found, err := c.client.ListDNSLeftovers(ctx, provider, zone)
	if err != nil {
		return c.fail(fmt.Errorf("check zone %q: %w", zone, err))
	}
	rows := deletableLeftovers(found.Records)
	if !all {
		for _, n := range names {
			if !slices.ContainsFunc(rows, func(r apiclient.DNSLeftover) bool { return r.Name == n || r.FQDN == n }) {
				return c.fail(fmt.Errorf("%q is not a leftover record of %s", n, found.Zone))
			}
		}
		rows = slices.DeleteFunc(rows, func(r apiclient.DNSLeftover) bool {
			return !slices.Contains(names, r.Name) && !slices.Contains(names, r.FQDN)
		})
	}
	if len(rows) == 0 || dryRun || !yes {
		shown := c.result(rows, func() { printDNSLeftovers(stdout, found.Zone, rows, len(found.Records)) })
		if len(rows) == 0 || dryRun {
			return shown
		}
		_, _ = fmt.Fprintln(stderr, "Nothing was deleted. Run again with --yes to delete these records.")
		return exitUsage
	}
	if backup == "" {
		backup = fmt.Sprintf("%s-before-delete-%d.json", found.Zone, time.Now().Unix())
	}
	if err := writeDNSZoneBackup(ctx, c.client, provider, zone, backup); err != nil {
		return c.fail(fmt.Errorf("write zone backup, nothing was deleted: %w", err))
	}
	_, _ = fmt.Fprintf(stderr, "Zone export saved to %s\n", backup)
	refs := make([]apiclient.DNSLeftoverRef, 0, len(rows))
	for _, r := range rows {
		refs = append(refs, apiclient.DNSLeftoverRef{Name: r.Name, Type: r.Type, Values: r.Values})
	}
	total := apiclient.DNSLeftoverDeletion{Zone: found.Zone}
	for chunk := range slices.Chunk(refs, batch) {
		res, err := c.client.DeleteDNSLeftovers(ctx, provider, zone, chunk)
		if err != nil {
			return c.fail(fmt.Errorf("delete records, %d deleted before the error: %w", total.Deleted, err))
		}
		total.Deleted += res.Deleted
		total.Results = append(total.Results, res.Results...)
		if slices.ContainsFunc(res.Results, func(r apiclient.DNSLeftoverResult) bool { return r.Result == "failed" }) {
			break
		}
	}
	code = c.result(total, func() {
		for _, r := range total.Results {
			_, _ = fmt.Fprintf(stdout, "%s %s: %s %s\n", r.Name, r.Type, r.Result, r.Error)
		}
		_, _ = fmt.Fprintf(stdout, "%d of %d records deleted\n", total.Deleted, len(refs))
	})
	if code == exitOK && total.Deleted != len(refs) {
		return exitCheckFailed
	}
	return code
}

func writeDNSZoneBackup(ctx context.Context, client *apiclient.Client, provider, zone, path string) error {
	data, err := client.ExportDNSZoneRecords(ctx, provider, zone, "json")
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // path chosen by the operator
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}
