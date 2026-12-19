package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

const certsLibraryUsage = `Usage:
  %[1]s certs library list [flags]
  %[1]s certs library get <id> [flags]
  %[1]s certs library coverage [flags]
  %[1]s certs library validate --cert-file <pem> --key-file <pem> [--chain-file <pem>] [flags]
  %[1]s certs library add --name <name> --cert-file <pem> --key-file <pem> [--chain-file <pem>] [--dry-run] [flags]
  %[1]s certs library replace <id> --cert-file <pem> --key-file <pem> [--chain-file <pem>] [--dry-run] [--confirm-lost-hosts] [--no-swap-check] [flags]
  %[1]s certs library versions <id> [flags]
  %[1]s certs library rollback <id> --version <n> [--dry-run] [--confirm-lost-hosts] [--no-swap-check] [flags]
  %[1]s certs library remove <id> [flags]
  %[1]s certs library use-for-dashboard <id> [--domain <host>] [--dry-run] [--no-swap-check] [flags]

Your own wildcard and internal CA certificates, served to every host they cover. Needs the root
ability. Keys are read from files only.
`

const certsLibraryFileFlags = "  --cert-file string   PEM certificate, optionally followed by its chain (required)\n" +
	"  --key-file string    PEM private key (required)\n" +
	"  --chain-file string  PEM intermediate certificates\n"

const certsLibrarySwapFlags = "  --confirm-lost-hosts  go ahead even though some hosts stop being served\n" +
	"  --no-swap-check       skip the TLS handshake check and automatic rollback\n"

var certsLibraryVerbs = []string{"list", "get", "coverage", "validate", "add", "replace", "versions", "rollback", "remove", "use-for-dashboard"}

type certsLibraryOpts struct {
	name, certFile, keyFile, chainFile, domain string
	version                                    int
	dryRun, confirmLost, noSwapCheck           bool
}

// swapCheck is nil unless the check is turned off, so the server default applies.
func (o certsLibraryOpts) swapCheck() *bool {
	if !o.noSwapCheck {
		return nil
	}
	off := false
	return &off
}

func runCertsLibrary(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 8fb77fb102c5
	if len(args) > 0 && args[0] == "request" {
		return runCertsLibraryRequest(prog, args[1:], stdout, stderr, lookupEnv)
	}
	if len(args) == 0 || !slices.Contains(certsLibraryVerbs, args[0]) {
		_, _ = fmt.Fprintf(stderr, certsLibraryUsage, prog)
		return exitUsage
	}
	verb := args[0]
	var o certsLibraryOpts
	flagHelp := map[string]string{
		"validate": certsLibraryFileFlags,
		"add":      "  --name string        display name (default: the first name covered)\n" + certsLibraryFileFlags + "  --dry-run            report what would change without saving\n",
		"replace":  certsLibraryFileFlags + "  --dry-run            report what would change without saving\n" + certsLibrarySwapFlags,
		"rollback": "  --version int        kept version to serve again (required)\n  --dry-run            report what would change without saving\n" + certsLibrarySwapFlags,
		"use-for-dashboard": "  --domain string      dashboard host to serve (default: a name the certificate covers)\n  --dry-run            check without saving\n" +
			"  --no-swap-check      skip the TLS handshake check and automatic rollback\n",
	}[verb]
	usage := fmt.Sprintf(certsLibraryUsage, prog) + "\nFlags:\n" + flagHelp + commonFlagsHelp
	c, code, ok := parseCLICall(prog, "certs library "+verb, usage, args[1:], stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		switch verb {
		case "validate", "add", "replace":
			fs.StringVar(&o.certFile, "cert-file", "", "PEM certificate file")
			fs.StringVar(&o.keyFile, "key-file", "", "PEM private key file")
			fs.StringVar(&o.chainFile, "chain-file", "", "PEM chain file")
			if verb == "add" {
				fs.StringVar(&o.name, "name", "", "display name")
			}
			if verb != "validate" {
				fs.BoolVar(&o.dryRun, "dry-run", false, "report what would change without saving")
			}
		case "rollback":
			fs.IntVar(&o.version, "version", 0, "version to serve again")
			fs.BoolVar(&o.dryRun, "dry-run", false, "report what would change without saving")
		case "use-for-dashboard":
			fs.StringVar(&o.domain, "domain", "", "dashboard host to serve")
			fs.BoolVar(&o.dryRun, "dry-run", false, "check without saving")
			fs.BoolVar(&o.noSwapCheck, "no-swap-check", false, "skip the handshake check and automatic rollback")
		}
		if verb == "replace" || verb == "rollback" {
			fs.BoolVar(&o.confirmLost, "confirm-lost-hosts", false, "go ahead even though some hosts stop being served")
			fs.BoolVar(&o.noSwapCheck, "no-swap-check", false, "skip the handshake check and automatic rollback")
		}
	})
	if !ok {
		return code
	}
	ctx := context.Background()
	switch verb {
	case "list":
		return certsLibraryList(ctx, c)
	case "coverage":
		return certsLibraryCoverage(ctx, c)
	case "validate", "add":
		return certsLibraryUpload(ctx, c, verb, "", o)
	}
	if c.fs.NArg() != 1 {
		return c.invalid("certs library %s needs one <id>", verb)
	}
	id := c.fs.Arg(0)
	switch verb {
	case "replace":
		return certsLibraryUpload(ctx, c, verb, id, o)
	case "get":
		res, err := c.client.GetTLSLibraryCert(ctx, id)
		if err != nil {
			return c.fail(fmt.Errorf("get certificate: %w", err))
		}
		return c.render(res, func() { printLibraryCert(c.stdout, res) })
	case "versions":
		return certsLibraryVersions(ctx, c, id)
	case "use-for-dashboard":
		return certsLibraryDashboard(ctx, c, id, o)
	case "rollback":
		if o.version < 1 {
			return c.invalid("--version is required")
		}
		return certsLibraryRollback(ctx, c, id, o)
	default:
		if err := c.client.DeleteTLSLibraryCert(ctx, id); err != nil {
			return c.fail(fmt.Errorf("remove certificate: %w", err))
		}
		return c.render(map[string]string{"removed": id}, func() {
			_, _ = fmt.Fprintf(c.stdout, "removed %s\n", id)
		})
	}
}

func readLibraryUpload(o certsLibraryOpts) (apiclient.TLSLibraryUpload, error) {
	req := apiclient.TLSLibraryUpload{Name: o.name}
	if o.certFile == "" || o.keyFile == "" {
		return req, fmt.Errorf("--cert-file and --key-file are required")
	}
	for _, f := range []struct {
		path string
		dst  *string
	}{{o.certFile, &req.Cert}, {o.keyFile, &req.Key}, {o.chainFile, &req.Chain}} {
		if f.path == "" {
			continue
		}
		b, err := os.ReadFile(f.path) //nolint:gosec // the operator names the files to upload
		if err != nil {
			return req, fmt.Errorf("read %s: %w", f.path, err)
		}
		*f.dst = string(b)
	}
	return req, nil
}

func certsLibraryUpload(ctx context.Context, c cliCall, verb, id string, o certsLibraryOpts) int {
	req, err := readLibraryUpload(o)
	if err != nil {
		return c.invalid("%v", err)
	}
	if verb == "validate" || o.dryRun {
		req.CertID, req.DryRun = id, true
		res, err := c.client.ValidateTLSLibraryCert(ctx, req)
		if err != nil {
			return c.fail(fmt.Errorf("check certificate: %w", err))
		}
		code := c.render(res, func() { printLibraryValidation(c.stdout, res) })
		if code == exitOK && !res.Valid {
			return exitValidation
		}
		return code
	}
	if id != "" {
		preview := req
		preview.CertID, preview.DryRun = id, true
		p, err := c.client.ValidateTLSLibraryCert(ctx, preview)
		if err != nil {
			return c.fail(fmt.Errorf("check certificate: %w", err))
		}
		if !p.Valid {
			printLibraryValidation(c.stderr, p)
			return exitValidation
		}
		if code, ok := confirmSwapPreview(c, p, o); !ok {
			return code
		}
		req.ConfirmLostHosts, req.SwapCheck = o.confirmLost, o.swapCheck()
	}
	var res apiclient.TLSLibraryCert
	if id == "" {
		res, err = c.client.AddTLSLibraryCert(ctx, req)
	} else {
		res, err = c.client.ReplaceTLSLibraryCert(ctx, id, req)
	}
	if err != nil {
		return c.fail(fmt.Errorf("save certificate: %w", err))
	}
	return c.render(res, func() {
		printLibraryCert(c.stdout, res)
		printLostHosts(c.stdout, res.NoLongerCovered)
		printSwapCheck(c.stdout, res)
	})
}

func certsLibraryRollback(ctx context.Context, c cliCall, id string, o certsLibraryOpts) int {
	p, err := c.client.PreviewTLSLibraryRollback(ctx, id, o.version)
	if err != nil {
		return c.fail(fmt.Errorf("roll back certificate: %w", err))
	}
	if o.dryRun {
		return c.render(p, func() { printSwapPreview(c.stdout, p.Impact) })
	}
	if code, ok := confirmSwapPreview(c, p, o); !ok {
		return code
	}
	res, err := c.client.RollbackTLSLibrary(ctx, id, apiclient.TLSLibraryRollback{
		Version: o.version, ConfirmLostHosts: o.confirmLost, SwapCheck: o.swapCheck()})
	if err != nil {
		return c.fail(fmt.Errorf("roll back certificate: %w", err))
	}
	return c.render(res, func() {
		_, _ = fmt.Fprintf(c.stdout, "%s now serves version %d\n", res.Name, res.ActiveVersion)
		printSwapCheck(c.stdout, res)
	})
}

// confirmSwapPreview prints the preview on stderr, keeping JSON output clean,
// and stops a swap that drops hosts until it is confirmed.
func confirmSwapPreview(c cliCall, p apiclient.TLSLibraryValidation, o certsLibraryOpts) (int, bool) {
	printSwapPreview(c.stderr, p.Impact)
	if lost := p.Impact.NoLongerCovered; len(lost) > 0 && !o.confirmLost {
		return c.invalid("this would stop serving %s: run again with --confirm-lost-hosts", strings.Join(lost, ", ")), false
	}
	return exitOK, true
}

func printSwapPreview(w io.Writer, i apiclient.TLSLibraryImpact) {
	_, _ = fmt.Fprintf(w, "preview\n  lose coverage        %s\n  move to automatic    %s\n",
		joinOrNone(i.NoLongerCovered), joinOrNone(i.MovesToAutomatic))
	for _, ch := range i.Changes {
		chain := ""
		if ch.ChainChanged {
			chain = " (chain changes)"
		}
		_, _ = fmt.Fprintf(w, "  changes %s: issuer %s -> %s%s\n", ch.Host, ch.FromIssuer, ch.ToIssuer, chain)
	}
}

func printSwapCheck(w io.Writer, res apiclient.TLSLibraryCert) {
	for _, h := range res.SwapCheck {
		state := "ok"
		if !h.OK {
			state = "failed: " + h.Detail
		}
		_, _ = fmt.Fprintf(w, "checked %s  %s\n", h.Host, state)
	}
	if res.SwapWarning != "" {
		_, _ = fmt.Fprintf(w, "warning: %s\n", res.SwapWarning)
	}
}

func printLostHosts(w io.Writer, hosts []string) {
	if len(hosts) > 0 {
		_, _ = fmt.Fprintf(w, "warning: no longer covered by any library certificate: %s\n", strings.Join(hosts, ", "))
	}
}

// expiryText hides the zero time an unreadable certificate would otherwise print.
func expiryText(notAfter string, daysLeft int) string {
	if notAfter == "" || strings.HasPrefix(notAfter, "0001-") {
		return "unreadable"
	}
	return fmt.Sprintf("%s (%d days left)", notAfter, daysLeft)
}

func printLibraryCert(w io.Writer, c apiclient.TLSLibraryCert) {
	_, _ = fmt.Fprintf(w, "%s  %s\n  names    %s\n  issuer   %s\n  expires  %s\n  version  %d\n  serves   %s\n",
		c.ID, c.Name, strings.Join(c.SANs, ", "), c.Issuer, expiryText(c.NotAfter, c.DaysLeft), c.ActiveVersion, joinOrNone(c.ServedHosts))
}

func printLibraryValidation(w io.Writer, v apiclient.TLSLibraryValidation) {
	r := v.Report
	verdict, chain := "not usable", "in order"
	if v.Valid {
		verdict = "valid, not saved"
	}
	if r.ChainReordered {
		chain = "repaired"
	}
	_, _ = fmt.Fprintf(w, "%s\n  key matches    %t\n  chain          %s\n  expires        %s\n  names          %s\n  newly covered  %s\n",
		verdict, r.KeyMatches, chain, expiryText(r.NotAfter, r.DaysLeft), joinOrNone(r.SANs), joinOrNone(v.Impact.NewlyCovered))
	if len(v.Impact.Shadowed) > 0 {
		_, _ = fmt.Fprintf(w, "  kept by per-app uploads  %s\n", strings.Join(v.Impact.Shadowed, ", "))
	}
	printLostHosts(w, v.Impact.NoLongerCovered)
	for _, e := range r.Errors {
		_, _ = fmt.Fprintf(w, "error: %s\n", e)
	}
	for _, m := range r.Warnings {
		_, _ = fmt.Fprintf(w, "warning: %s\n", m)
	}
}

func certsLibraryList(ctx context.Context, c cliCall) int {
	l, err := c.client.ListTLSLibrary(ctx)
	if err != nil {
		return c.fail(fmt.Errorf("list certificates: %w", err))
	}
	return c.render(l, func() {
		if len(l.Items) == 0 {
			_, _ = fmt.Fprintln(c.stdout, "no own certificate is uploaded")
			return
		}
		for _, i := range l.Items {
			state := ""
			if i.Status == "expired" {
				state = "  expired"
			}
			_, _ = fmt.Fprintf(c.stdout, "%s  %s  %s  expires %s  version %d  hosts %d%s\n",
				i.ID, i.Name, strings.Join(i.SANs, ","), i.NotAfter, i.ActiveVersion, len(i.ServedHosts), state)
		}
	})
}

func certsLibraryCoverage(ctx context.Context, c cliCall) int {
	cov, err := c.client.TLSLibraryCoverage(ctx)
	if err != nil {
		return c.fail(fmt.Errorf("get coverage: %w", err))
	}
	return c.render(cov, func() {
		if !cov.Enabled {
			_, _ = fmt.Fprintln(c.stdout, "the library is turned off (tls.library.enabled)")
		}
		for _, h := range cov.Hosts {
			by := h.Source
			if h.CertName != "" {
				by += " " + h.CertName
			}
			_, _ = fmt.Fprintf(c.stdout, "%s  %s\n", h.Host, by)
		}
		_, _ = fmt.Fprintf(c.stdout, "uncovered: %s\n", joinOrNone(cov.Uncovered))
	})
}

func certsLibraryVersions(ctx context.Context, c cliCall, id string) int {
	l, err := c.client.ListTLSLibraryVersions(ctx, id)
	if err != nil {
		return c.fail(fmt.Errorf("list versions: %w", err))
	}
	return c.render(l, func() {
		for _, v := range l.Versions {
			state := ""
			switch {
			case v.Active:
				state = "  active"
			case v.Expired:
				state = "  expired"
			}
			_, _ = fmt.Fprintf(c.stdout, "%d  expires %s  %.16s%s\n", v.Version, v.NotAfter, v.Fingerprint, state)
		}
	})
}

func certsLibraryDashboard(ctx context.Context, c cliCall, id string, o certsLibraryOpts) int {
	res, err := c.client.UseTLSLibraryForDashboard(ctx, id, apiclient.TLSDashboardCertRequest{
		Domain: o.domain, DryRun: o.dryRun, SwapCheck: o.swapCheck()})
	if err != nil {
		return c.fail(fmt.Errorf("use certificate for the dashboard: %w", err))
	}
	return c.render(res, func() {
		verb := "now serves"
		if res.DryRun {
			verb = "can serve"
		}
		_, _ = fmt.Fprintf(c.stdout, "%s %s the dashboard at %s\n", res.CertName, verb, res.Domain)
		if res.PreviousDomain != "" && res.PreviousDomain != res.Domain {
			_, _ = fmt.Fprintf(c.stdout, "dashboard host was %s\n", res.PreviousDomain)
		}
		printSwapCheck(c.stdout, apiclient.TLSLibraryCert{SwapCheck: res.SwapCheck, SwapWarning: res.SwapWarning})
	})
}
