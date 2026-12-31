package main

import (
	"context"
	"flag"
	"fmt"
	"io"
)

// runAppsQuiet implements "apps quiet": apps with no deploy and no traffic lately.
func runAppsQuiet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var days int
	usage := fmt.Sprintf("Usage:\n  %s apps quiet [--days N] [flags]   apps with no deploy and no traffic lately\n", prog)
	c, code, ok := parseCLICall(prog, "apps quiet", usage, args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.IntVar(&days, "days", 0, "days without a deploy or traffic (default: the server's setting)")
	})
	if !ok {
		return code
	}
	res, err := c.client.QuietApps(context.Background(), days)
	if err != nil {
		return c.fail(fmt.Errorf("apps quiet: %w", err))
	}
	return c.render(res, func() {
		if len(res.Apps) == 0 {
			_, _ = fmt.Fprintf(c.stdout, "no quiet apps in the last %d days\n", res.Days)
			return
		}
		for _, a := range res.Apps {
			last := a.LastDeployAt
			if last == "" {
				last = "never deployed"
			}
			note := ""
			switch a.Reason {
			case "no_domain":
				note = "  (no domain, traffic cannot be seen)"
			case "no_telemetry":
				note = "  (traffic data unavailable)"
			}
			_, _ = fmt.Fprintf(c.stdout, "%-7s  %s  %s%s\n", a.Status, a.Name, last, note)
		}
		if res.Truncated {
			_, _ = fmt.Fprintln(c.stdout, "more apps than shown")
		}
	})
}
