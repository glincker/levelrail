package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

func lanDomainUsage(prog string) string {
	// ref: 049027b19ab6
	return fmt.Sprintf(`Usage:
  %[1]s domains lan status [--json]
  %[1]s domains lan set <domain> [--address 192.168.1.10] [--confirm] [--replace] [--json]
  %[1]s domains lan clear [--confirm] [--json]

Names under <domain> resolve to this server's private address and get a publicly trusted
wildcard certificate over DNS-01, with no port open to the internet. set and clear only
preview unless --confirm is given. A DNS provider must be connected first.
`, prog)
}

func runDomainsLAN(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, lanDomainUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, lanDomainUsage(prog))
		return exitOK
	case "status":
		return runLANDomainStatus(prog, args[1:], stdout, stderr, lookupEnv)
	case "set":
		return runLANDomainSet(prog, args[1:], stdout, stderr, lookupEnv)
	case "clear":
		return runLANDomainClear(prog, args[1:], stdout, stderr, lookupEnv)
	}
	_, _ = fmt.Fprintf(stderr, "%s: unknown domains lan subcommand %q\n\n", prog, args[0])
	_, _ = fmt.Fprint(stderr, lanDomainUsage(prog))
	return exitUsage
}

func runLANDomainStatus(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c, code, ok := parseDBAccess(prog, "domains lan status", "domains lan status [--json]", args, 0, "", stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	st, err := c.client.LANDomainStatus(context.Background())
	if err != nil {
		return c.fail(fmt.Errorf("lan domain status: %w", err))
	}
	return c.result(st, func() { printLANDomainStatus(stdout, st) })
}

func printLANDomainStatus(out io.Writer, st apiclient.LANDomainStatus) {
	_, _ = fmt.Fprintf(out, "domain:       %s\n", dashIfEmpty(st.Domain))
	_, _ = fmt.Fprintf(out, "address:      %s\n", dashIfEmpty(st.Address))
	if st.Enabled {
		_, _ = fmt.Fprintf(out, "zone:         %s (%s)\n", dashIfEmpty(st.Zone), dashIfEmpty(st.Provider))
		_, _ = fmt.Fprintf(out, "wildcard:     %v %s\n", st.WildcardRecord, st.RecordValue)
		_, _ = fmt.Fprintf(out, "certificate:  %s\n", st.Certificate)
	}
	for _, a := range st.NextActions {
		_, _ = fmt.Fprintf(out, "next:         %s\n", a)
	}
}

func runLANDomainSet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var address string
	var confirm, replace bool
	c, code, ok := parseDBAccess(prog, "domains lan set", "domains lan set <domain> [--address ip] [--confirm] [--replace]", args, 1, "a domain", stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&address, "address", "", "private IPv4 address the names resolve to (detected when empty)")
		fs.BoolVar(&confirm, "confirm", false, "create the record and enable the LAN domain (the default is a preview)")
		fs.BoolVar(&replace, "replace", false, "overwrite a different record already at this name")
	})
	if !ok {
		return code
	}
	res, err := c.client.SetupLANDomain(context.Background(), c.rest[0], address, confirm, replace)
	if err != nil {
		return c.fail(fmt.Errorf("lan domain setup: %w", err))
	}
	return c.result(res, func() {
		if res.DryRun {
			_, _ = fmt.Fprintf(stdout, "preview for *.%s -> %s (pass --confirm to create)\n", res.Domain, res.Address)
		}
		printPreviewDomainDNS(stdout, res.DNS)
		if res.Enabled {
			_, _ = fmt.Fprintf(stdout, "LAN domain enabled: %s\n", res.Domain)
		}
	})
}

func runLANDomainClear(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var confirm bool
	c, code, ok := parseDBAccess(prog, "domains lan clear", "domains lan clear [--confirm]", args, 0, "", stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.BoolVar(&confirm, "confirm", false, "remove the record and turn the LAN domain off (the default is a preview)")
	})
	if !ok {
		return code
	}
	ctx := context.Background()
	if !confirm {
		st, err := c.client.LANDomainStatus(ctx)
		if err != nil {
			return c.fail(fmt.Errorf("lan domain status: %w", err))
		}
		return c.result(map[string]any{"dry_run": true, "domain": st.Domain}, func() {
			if !st.Enabled {
				_, _ = fmt.Fprintln(stdout, "no LAN domain is set")
				return
			}
			_, _ = fmt.Fprintf(stdout, "would turn off %s and remove only the *.%s record Levelrail created (pass --confirm)\n", st.Domain, st.Domain)
		})
	}
	res, err := c.client.DisableLANDomain(ctx)
	if err != nil {
		return c.fail(fmt.Errorf("clear lan domain: %w", err))
	}
	return c.result(res, func() {
		if !res.Disabled {
			_, _ = fmt.Fprintln(stdout, "no LAN domain was set")
			return
		}
		_, _ = fmt.Fprintf(stdout, "LAN domain %s disabled\n", res.Domain)
		for _, r := range res.Removed {
			_, _ = fmt.Fprintf(stdout, "%s %s: %s\n", r.Domain, r.DNS, r.Message)
		}
	})
}
