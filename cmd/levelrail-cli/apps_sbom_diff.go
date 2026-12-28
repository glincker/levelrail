package main

import (
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runAppsSBOMDiff implements "apps sbom-diff <name>": packages and licenses a
// release brings in.
func runAppsSBOMDiff(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 628cf521ef01
	var q apiclient.SBOMDiffQuery
	name := ""
	if len(args) > 0 && args[0] != "" && args[0][0] != '-' {
		name, args = args[0], args[1:]
	}
	c, code, ok := parseBuildsCall(prog, "apps sbom-diff", args, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&q.From, "from", "", "older deploy ID (with --to)")
		fs.StringVar(&q.To, "to", "", "newer deploy ID (with --from)")
		fs.StringVar(&q.Against, "against", "", "app this one would be promoted onto")
		fs.StringVar(&q.Image, "image", "", "image to compare with what runs now")
	})
	if !ok {
		return code
	}
	if name == "" && len(c.rest) == 1 {
		name = c.rest[0]
	}
	if name == "" {
		return usageError(stderr, prog, "apps sbom-diff takes an app name")
	}
	res, err := c.client.GetSBOMDiff(bg(), name, q)
	if err != nil {
		return reportError(stdout, stderr, c.jsonO, fmt.Errorf("apps sbom-diff: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, c.of, res, func() {
		if res.State != "ok" {
			_, _ = fmt.Fprintln(stdout, res.Note)
			return
		}
		_, _ = fmt.Fprintf(stdout, "%d added, %d removed, %d changed\n", len(res.Added), len(res.Removed), len(res.Changed))
		if len(res.NewLicenses) > 0 {
			_, _ = fmt.Fprintf(stdout, "new licenses: %s\n", strings.Join(res.NewLicenses, ", "))
		}
		for _, p := range res.Added {
			_, _ = fmt.Fprintf(stdout, "+ %s %s %s\n", p.Name, p.Version, p.License)
		}
		for _, p := range res.Removed {
			_, _ = fmt.Fprintf(stdout, "- %s %s\n", p.Name, p.Version)
		}
		for _, p := range res.Changed {
			_, _ = fmt.Fprintf(stdout, "~ %s %s -> %s %s\n", p.Name, p.From, p.To, p.ToLicense)
		}
		if res.Truncated {
			_, _ = fmt.Fprintln(stdout, "list cut at the server limit")
		}
	})
}
