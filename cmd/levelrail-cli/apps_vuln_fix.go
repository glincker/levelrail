package main

import (
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runAppsVulnFix implements "apps vuln-fix <name> [--package P]": list the
// bumps, or open a pull request for one package.
func runAppsVulnFix(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: fc5ff761334f
	var pkg, deployment string
	name := ""
	if len(args) > 0 && args[0] != "" && args[0][0] != '-' {
		name, args = args[0], args[1:]
	}
	c, code, ok := parseBuildsCall(prog, "apps vuln-fix", args, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&pkg, "package", "", "open a pull request that raises this package")
		fs.StringVar(&deployment, "deployment", "", "scanned deployment to read (default: the last good one)")
	})
	if !ok {
		return code
	}
	if name == "" && len(c.rest) == 1 {
		name = c.rest[0]
	}
	if name == "" {
		return usageError(stderr, prog, "apps vuln-fix takes an app name")
	}
	fail := func(err error) int {
		return reportError(stdout, stderr, c.jsonO, fmt.Errorf("apps vuln-fix: %w", err))
	}
	list, err := c.client.GetVulnFixes(bg(), name, deployment)
	if err != nil {
		return fail(err)
	}
	if pkg == "" {
		return writeScheduledTaskResult(stdout, stderr, c.of, list, func() {
			if len(list.Fixes) == 0 {
				_, _ = fmt.Fprintln(stdout, list.Reason)
			}
			for _, f := range list.Fixes {
				_, _ = fmt.Fprintf(stdout, "%s %s -> %s  %s  %s  (%s)\n", f.Package, f.From, f.To, f.Severity, f.Path, strings.Join(f.Vulnerabilities, ", "))
				if f.Note != "" {
					_, _ = fmt.Fprintf(stdout, "  %s\n", f.Note)
				}
			}
		})
	}
	i := slices.IndexFunc(list.Fixes, func(f apiclient.VulnFix) bool { return f.Package == pkg })
	if i < 0 {
		return fail(newValidationError("no fix for package %q: run without --package to list them", pkg))
	}
	res, err := c.client.OpenVulnFixPullRequest(bg(), name, list.DeploymentID, pkg, list.Fixes[i].Digest)
	if err != nil {
		return fail(err)
	}
	return writeScheduledTaskResult(stdout, stderr, c.of, res, func() {
		if res.PullRequest != nil {
			_, _ = fmt.Fprintf(stdout, "pull request: %s\n", res.PullRequest.URL)
		}
		_, _ = fmt.Fprintf(stdout, "branch %s. %s\n", res.Branch, res.Note)
	})
}
