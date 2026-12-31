package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/supplychain"
)

const maxVEXImportBytes = 4 << 20

func scanVEXImportUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps scan exceptions import <app> <file> --owner NAME --expires DATE|DURATION [--reason TEXT]

Adds one exception for each not_affected vulnerability in an OpenVEX document.
Other statuses are ignored, and so is a vulnerability the file also marks
affected or under investigation. The reason is the statement's impact statement
or justification; --reason fills in for a statement that has neither. The whole
file is checked before anything is added.
%[2]s`, prog, commonFlagsHelp)
}

type vexImportDoc struct {
	Context    string `json:"@context"`
	Statements []struct {
		Vulnerability struct {
			Name string `json:"name"`
		} `json:"vulnerability"`
		Status          string `json:"status"`
		ImpactStatement string `json:"impact_statement"`
		Justification   string `json:"justification"`
	} `json:"statements"`
}

type vexImportEntry struct{ cve, reason string }

func readVEXImport(path, fallbackReason string) ([]vexImportEntry, error) {
	f, err := os.Open(path) //nolint:gosec // the operator names the file to import
	if err != nil {
		return nil, newValidationError("read %s: %v", path, err)
	}
	defer func() { _ = f.Close() }()
	raw, err := io.ReadAll(io.LimitReader(f, maxVEXImportBytes+1))
	if err != nil {
		return nil, newValidationError("read %s: %v", path, err)
	}
	if len(raw) > maxVEXImportBytes {
		return nil, newValidationError("%s is larger than %d bytes", path, maxVEXImportBytes)
	}
	var doc vexImportDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, newValidationError("%s is not an OpenVEX document: %v", path, err)
	}
	if !strings.HasPrefix(doc.Context, "https://openvex.dev/ns") {
		return nil, newValidationError("%s is not an OpenVEX document: unexpected @context", path)
	}
	disputed := map[string]bool{}
	for _, st := range doc.Statements {
		if st.Status == supplychain.VEXAffected || st.Status == "under_investigation" {
			disputed[strings.TrimSpace(st.Vulnerability.Name)] = true
		}
	}
	seen := map[string]bool{}
	var out []vexImportEntry
	for i, st := range doc.Statements {
		if st.Status != supplychain.VEXNotAffected {
			continue
		}
		cve := strings.TrimSpace(st.Vulnerability.Name)
		if cve == "" {
			return nil, newValidationError("%s: statement %d has no vulnerability name", path, i+1)
		}
		if disputed[cve] || seen[cve] {
			continue
		}
		reason := strings.TrimSpace(st.ImpactStatement)
		if reason == "" {
			reason = strings.TrimSpace(st.Justification)
		}
		if reason == "" {
			reason = strings.TrimSpace(fallbackReason)
		}
		if reason == "" {
			return nil, newValidationError("%s: %s has no impact statement or justification, so --reason is required", path, clip(cve, 40))
		}
		seen[cve] = true
		out = append(out, vexImportEntry{cve: cve, reason: reason})
	}
	if len(out) == 0 {
		return nil, newValidationError("%s has no not_affected statement to import", path)
	}
	return out, nil
}

func runScanExceptionsImport(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var owner, reason, expires string
	c, code, ok := parseCLICall(prog, "apps scan exceptions import", scanVEXImportUsage(prog), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&owner, "owner", "", "who answers for these exceptions (required)")
		fs.StringVar(&reason, "reason", "", "reason for statements that give none")
		fs.StringVar(&expires, "expires", "", "date, timestamp or duration after which the exceptions lapse (required)")
	})
	if !ok {
		return code
	}
	if len(c.fs.Args()) != 2 {
		return c.invalid("expected an app name and an OpenVEX file")
	}
	if strings.TrimSpace(owner) == "" || strings.TrimSpace(expires) == "" {
		return c.invalid("--owner and --expires are required")
	}
	at, err := parseScanExpiry(expires, scanNow())
	if err != nil {
		return c.fail(err)
	}
	app := c.fs.Arg(0)
	entries, err := readVEXImport(c.fs.Arg(1), reason)
	if err != nil {
		return c.fail(err)
	}
	added := make([]apiclient.ScanException, 0, len(entries))
	for _, e := range entries {
		res, err := c.client.CreateScanException(context.Background(), app, apiclient.ScanExceptionRequest{
			VulnID: e.cve, Owner: strings.TrimSpace(owner), Reason: e.reason, ExpiresAt: at,
		})
		if err != nil {
			return c.fail(fmt.Errorf("apps scan exceptions import for %q: added %d of %d, then %s: %w", app, len(added), len(entries), clip(e.cve, 40), err))
		}
		added = append(added, res)
	}
	return c.render(added, func() {
		for _, a := range added {
			_, _ = fmt.Fprintf(stdout, "added %s for %s: %s\n", clip(a.ID, 24), clip(app, 40), clip(a.VulnID, 24))
		}
	})
}
