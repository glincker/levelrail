package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

func lanDNSUsage(prog string) string {
	// ref: db9a94551e6f
	return fmt.Sprintf(`Usage:
  %[1]s domains lan-dns status [--json]
  %[1]s domains lan-dns connect <server-url> --kind pihole|adguard|technitium|opnsense|mikrotik|unifi --zone home.arpa
      [--username admin] [--address 192.168.1.10] [--credential-stdin | --credential-env VAR] [--plan-hash HASH] [--json]
  %[1]s domains lan-dns sync [--plan-hash HASH] [--json]
  %[1]s domains lan-dns disconnect [--force] [--plan-hash HASH] [--json]

Writes the app names under the zone into a DNS server on your own network, so every device
there finds them. connect, sync and disconnect print a plan and its hash, and act only when
that hash is given back with --plan-hash. Entries you made by hand are never changed.
The credential is the Pi-hole app password, the AdGuard Home password or the Technitium API token.
`, prog)
}

func runDomainsLANDNS(prog string, args []string, stdin io.Reader, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, lanDNSUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, lanDNSUsage(prog))
		return exitOK
	case "status":
		return runLANDNSStatus(prog, args[1:], stdout, stderr, lookupEnv)
	case "connect":
		return runLANDNSConnect(prog, args[1:], stdin, stdout, stderr, lookupEnv)
	case "sync":
		return runLANDNSSync(prog, args[1:], stdout, stderr, lookupEnv)
	case "disconnect":
		return runLANDNSDisconnect(prog, args[1:], stdout, stderr, lookupEnv)
	}
	_, _ = fmt.Fprintf(stderr, "%s: unknown domains lan-dns subcommand %q\n\n", prog, args[0])
	_, _ = fmt.Fprint(stderr, lanDNSUsage(prog))
	return exitUsage
}

func runLANDNSStatus(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c, code, ok := parseDBAccess(prog, "domains lan-dns status", "domains lan-dns status [--json]", args, 0, "", stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	st, err := c.client.GetLANDNS(context.Background())
	if err != nil {
		return c.fail(fmt.Errorf("local dns status: %w", err))
	}
	return c.result(st, func() {
		if !st.Connected {
			_, _ = fmt.Fprintln(stdout, "no local DNS server is connected")
			return
		}
		_, _ = fmt.Fprintf(stdout, "server:   %s (%s)\nzone:     %s\naddress:  %s\n", st.URL, st.Kind, st.Zone, dashIfEmpty(st.EffectiveAddress))
		for _, r := range st.Records {
			_, _ = fmt.Fprintf(stdout, "name:     %s -> %s\n", r.Name, r.Value)
		}
		if st.LastRun == nil {
			_, _ = fmt.Fprintln(stdout, "last sync: none since the server started")
			return
		}
		_, _ = fmt.Fprintf(stdout, "last sync: %s\n", st.LastRun.At.Local().Format("2006-01-02 15:04:05"))
		printLANDNSTaken(stdout, st.LastRun.Conflicts, st.LastRun.Skipped)
		for _, h := range st.LastRun.Pending {
			_, _ = fmt.Fprintf(stdout, "pending:  %s from app %s, run %s domains lan-dns sync to confirm it\n", h.Name, h.App, prog)
		}
		if st.LastRun.Error != "" {
			_, _ = fmt.Fprintf(stdout, "error:    %s\n", st.LastRun.Error)
		}
	})
}

func runLANDNSConnect(prog string, args []string, stdin io.Reader, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var req apiclient.LANDNSConnect
	var fromStdin bool
	var fromEnv string
	c, code, ok := parseDBAccess(prog, "domains lan-dns connect", "domains lan-dns connect <server-url> --kind pihole --zone home.arpa [flags]", args, 1, "the DNS server URL", stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&req.Kind, "kind", "", "pihole, adguard, technitium, opnsense, mikrotik or unifi")
		fs.StringVar(&req.Zone, "zone", "home.arpa", "app names under this zone are written")
		fs.StringVar(&req.Username, "username", "", "user name (AdGuard Home only)")
		fs.StringVar(&req.Address, "address", "", "private IPv4 address of this server (detected when empty)")
		fs.BoolVar(&fromStdin, "credential-stdin", false, "read the password or API token from stdin")
		fs.StringVar(&fromEnv, "credential-env", "", "read the password or API token from this environment variable")
		fs.StringVar(&req.PlanHash, "plan-hash", "", "apply the plan with this hash (the default is a preview)")
	})
	if !ok {
		return code
	}
	req.URL, req.Confirm = c.rest[0], req.PlanHash != ""
	switch {
	case fromStdin && fromEnv != "":
		return c.fail(newValidationError("use only one of --credential-stdin and --credential-env"))
	case fromStdin:
		b, err := io.ReadAll(io.LimitReader(stdin, 4096))
		if err != nil {
			return c.fail(fmt.Errorf("read credential: %w", err))
		}
		req.Credential = strings.TrimRight(string(b), "\r\n")
	case fromEnv != "":
		if req.Credential, _ = lookupEnv(fromEnv); req.Credential == "" {
			return c.fail(newValidationError("--credential-env: %s is not set", fromEnv))
		}
	}
	res, err := c.client.ConnectLANDNS(context.Background(), req)
	return finishLANDNS(c, "connect local dns", res, err)
}

func runLANDNSSync(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var hash string
	c, code, ok := parseDBAccess(prog, "domains lan-dns sync", "domains lan-dns sync [--plan-hash HASH]", args, 0, "", stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&hash, "plan-hash", "", "apply the plan with this hash (the default is a preview)")
	})
	if !ok {
		return code
	}
	res, err := c.client.SyncLANDNS(context.Background(), apiclient.LANDNSConfirm{Confirm: hash != "", PlanHash: hash})
	return finishLANDNS(c, "sync local dns", res, err)
}

func runLANDNSDisconnect(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var hash string
	var force bool
	c, code, ok := parseDBAccess(prog, "domains lan-dns disconnect", "domains lan-dns disconnect [--force] [--plan-hash HASH]", args, 0, "", stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&hash, "plan-hash", "", "apply the plan with this hash (the default is a preview)")
		fs.BoolVar(&force, "force", false, "forget the server also when its entries cannot be removed, they stay there")
	})
	if !ok {
		return code
	}
	res, err := c.client.DisconnectLANDNS(context.Background(), apiclient.LANDNSConfirm{Confirm: hash != "", PlanHash: hash}, force)
	return finishLANDNS(c, "disconnect local dns", res, err)
}

// finishLANDNS prints a plan or this run's own record; a run that failed exits non-zero.
func finishLANDNS(c dbAccessCall, what string, res apiclient.LANDNSResult, err error) int {
	if err != nil {
		return c.fail(fmt.Errorf("%s: %w", what, err))
	}
	code := c.result(res, func() { printLANDNSResult(c.stdout, res) })
	if code == exitOK && res.Run != nil && res.Run.Error != "" {
		return exitCodeForError(errors.New(res.Run.Error))
	}
	return code
}

func printLANDNSResult(out io.Writer, res apiclient.LANDNSResult) {
	add, remove, verb := res.Plan.Add, res.Plan.Remove, "would "
	if res.Run != nil {
		add, remove, verb = res.Run.Added, res.Run.Removed, ""
	}
	for _, r := range add {
		_, _ = fmt.Fprintf(out, "%sadd     %s -> %s\n", verb, r.Name, r.Value)
	}
	for _, r := range remove {
		_, _ = fmt.Fprintf(out, "%sremove  %s -> %s\n", verb, r.Name, r.Value)
	}
	if res.Run == nil {
		for _, z := range res.Plan.NewZones {
			_, _ = fmt.Fprintf(out, "would create the zone %s\n", z)
		}
		for _, h := range res.Plan.Pending {
			_, _ = fmt.Fprintf(out, "would approve %s from app %s\n", h.Name, h.App)
		}
	}
	if len(add)+len(remove) == 0 {
		_, _ = fmt.Fprintln(out, "nothing to change")
	}
	for _, r := range res.Plan.Present {
		if len(res.Leftover) == 0 {
			_, _ = fmt.Fprintf(out, "already there, not ours: %s -> %s\n", r.Name, r.Value)
		}
	}
	printLANDNSTaken(out, res.Plan.Conflicts, res.Plan.Skipped)
	for _, r := range res.Leftover {
		_, _ = fmt.Fprintf(out, "stays on the DNS server, remove it by hand: %s -> %s\n", r.Name, r.Value)
	}
	for _, z := range res.LeftoverZones {
		_, _ = fmt.Fprintf(out, "stays on the DNS server, remove it by hand: zone %s\n", z)
	}
	switch {
	case res.Run == nil:
		_, _ = fmt.Fprintf(out, "preview only, run the same command with --plan-hash %s to apply\n", res.Plan.Hash)
	case res.Run.Error != "":
		_, _ = fmt.Fprintf(out, "stopped: %s\n", res.Run.Error)
	default:
		_, _ = fmt.Fprintln(out, "done")
	}
}

func printLANDNSTaken(out io.Writer, taken []apiclient.LANDNSTaken, skipped []string) {
	for _, t := range taken {
		_, _ = fmt.Fprintf(out, "left alone: %s has another entry (%s), wanted %s\n", t.Name, strings.Join(t.Have, ", "), t.Want)
	}
	for _, s := range skipped {
		_, _ = fmt.Fprintf(out, "skipped: %s is not an exact name the DNS server can hold\n", s)
	}
}
