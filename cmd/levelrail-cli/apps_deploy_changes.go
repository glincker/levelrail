package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strconv"

	"github.com/glincker/levelrail/internal/apiclient"
)

const deployLatest = "latest"

func runAppsDeploysSlowRoutes(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 0cac1da810ee
	cmd := apiCmd{
		label: "apps deploys slow-routes", args: 1, optional: 1,
		usage: func(prog string) string {
			return fmt.Sprintf("Usage:\n  %s apps deploys slow-routes <name> [deploy-id] [flags]   routes slower after a deploy (default: latest)\n", prog)
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			res, err := c.DeploySlowRoutes(ctx, pos[0], deployArg(pos))
			if err != nil {
				return nil, nil, err
			}
			return res, func(w io.Writer) { printSlowRoutes(w, res) }, nil
		},
	}
	return runAPICmd(prog, cmd, args, stdout, stderr, lookupEnv)
}

func deployArg(pos []string) string {
	if len(pos) > 1 {
		return pos[1]
	}
	return deployLatest
}

func printSlowRoutes(w io.Writer, r apiclient.SlowRoutes) {
	switch r.State {
	case "waiting":
		_, _ = fmt.Fprintf(w, "%s: not enough time has passed since this deploy\n", r.DeployID)
	case "none":
		_, _ = fmt.Fprintf(w, "%s: this deploy did not succeed, so there is nothing to compare\n", r.DeployID)
	case "unavailable":
		_, _ = fmt.Fprintf(w, "%s: this control plane records no route traffic\n", r.DeployID)
	case "too_few_requests":
		_, _ = fmt.Fprintf(w, "%s: too few requests to say (%d needed per route before and after; %d routes below that)\n", r.DeployID, r.MinRequests, r.TooFew)
	default:
		_, _ = fmt.Fprintf(w, "%s: %d of %d compared routes are slower, %d had too few requests\n", r.DeployID, len(r.Routes), r.Compared, r.TooFew)
		for _, s := range r.Routes {
			_, _ = fmt.Fprintf(w, "  %s  %.0fms -> %.0fms (+%.0f%%, %d and %d requests)\n",
				sanitizeServerText(s.Route), s.BeforeAvgMs, s.AfterAvgMs, s.SlowerPercent, s.BeforeRequests, s.AfterRequests)
		}
	}
}

func runAppsAPIChanges(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var from, to string
	args, capture := takeBoolFlag(args, "--capture")
	cmd := apiCmd{
		label: "apps api-changes", args: 1,
		usage: func(prog string) string {
			return fmt.Sprintf(`Usage:
  %[1]s apps api-changes <name> [--from ID] [--to ID] [flags]   API document changes between two deploys
  %[1]s apps api-changes <name> --capture [flags]               read the running app's document now
`, prog)
		},
		setup: func(fs *flag.FlagSet) {
			fs.StringVar(&from, "from", "", "older deploy id (default: the previous deploy with a document)")
			fs.StringVar(&to, "to", "", "newer deploy id (default: the newest deploy with a document)")
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			if capture {
				side, err := c.CaptureAPIContract(ctx, pos[0])
				if err != nil {
					return nil, nil, err
				}
				return side, func(w io.Writer) { printContractSide(w, "read", &side) }, nil
			}
			res, err := c.APIChanges(ctx, pos[0], from, to)
			if err != nil {
				return nil, nil, err
			}
			return res, func(w io.Writer) { printAPIChanges(w, res) }, nil
		},
	}
	return runAPICmd(prog, cmd, args, stdout, stderr, lookupEnv)
}

func printContractSide(w io.Writer, label string, s *apiclient.ContractSide) {
	if s == nil {
		return
	}
	detail := s.State
	if s.State == "found" {
		detail = strconv.Itoa(s.Operations) + " operations from " + sanitizeServerText(s.Source)
	}
	if s.Message != "" {
		detail += ": " + sanitizeServerText(s.Message)
	}
	_, _ = fmt.Fprintf(w, "%-5s %s  %s\n", label, s.DeployID, detail)
}

func printAPIChanges(w io.Writer, r apiclient.APIChanges) {
	printContractSide(w, "from", r.From)
	printContractSide(w, "to", r.To)
	if r.State != "compared" {
		_, _ = fmt.Fprintln(w, "nothing to compare: two deploys need an API document")
		return
	}
	_, _ = fmt.Fprintf(w, "%d changes, %d breaking\n", len(r.Changes), r.Breaking)
	for _, c := range r.Changes {
		mark := " "
		if c.Breaking {
			mark = "!"
		}
		_, _ = fmt.Fprintf(w, "%s %s %s %s %s\n", mark, c.Kind, sanitizeServerText(c.Method), sanitizeServerText(c.Path), sanitizeServerText(c.Detail))
	}
	if r.Truncated {
		_, _ = fmt.Fprintln(w, "the document was too large to compare in full")
	}
}

func runAppsDeploysPageCheck(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	args, now := takeBoolFlag(args, "--run")
	cmd := apiCmd{
		label: "apps deploys page-check", args: 1, optional: 1,
		usage: func(prog string) string {
			return fmt.Sprintf(`Usage:
  %[1]s apps deploys page-check <name> [deploy-id] [flags]   http links and page weight of the start page (default: latest)
  %[1]s apps deploys page-check <name> --run [flags]         check the running app now
`, prog)
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			var res apiclient.PageCheck
			var err error
			if now {
				res, err = c.RunPageCheck(ctx, pos[0])
			} else {
				res, err = c.DeployPageCheck(ctx, pos[0], deployArg(pos))
			}
			if err != nil {
				return nil, nil, err
			}
			return res, func(w io.Writer) { printPageCheck(w, res) }, nil
		},
	}
	return runAPICmd(prog, cmd, args, stdout, stderr, lookupEnv)
}

func printPageCheck(w io.Writer, r apiclient.PageCheck) {
	p := r.Page
	if p == nil {
		_, _ = fmt.Fprintf(w, "%s: the start page was not checked, try --run\n", r.DeployID)
		return
	}
	if p.State != "checked" {
		_, _ = fmt.Fprintf(w, "%s: %s: %s\n", r.DeployID, p.State, sanitizeServerText(p.Message))
		return
	}
	_, _ = fmt.Fprintf(w, "%s: %d bytes with %d own files (%d bytes of HTML); %d on other hosts not measured, %d past the limit\n",
		r.DeployID, p.TotalBytes, len(p.Assets), p.HTMLBytes, p.External, p.Skipped)
	for _, a := range p.Assets {
		size := "not measured"
		if a.Measured {
			size = strconv.FormatInt(a.Bytes, 10) + " bytes"
		}
		_, _ = fmt.Fprintf(w, "  %-10s %s  %s\n", a.Kind, sanitizeServerText(a.Path), size)
	}
	if p.InsecureCount > 0 {
		_, _ = fmt.Fprintf(w, "%d http addresses on an https page:\n", p.InsecureCount)
		for _, ref := range p.Insecure {
			_, _ = fmt.Fprintf(w, "  %-10s %s\n", ref.Kind, sanitizeServerText(ref.URL))
		}
	}
}

func runAppsQueuesHistory(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var prefix, window string
	cmd := apiCmd{
		label: "apps queues history", args: 3,
		usage: func(prog string) string {
			return fmt.Sprintf("Usage:\n  %s apps queues history <name> <database> <queue> [--window 24h] [--prefix bull] [flags]\n", prog)
		},
		setup: func(fs *flag.FlagSet) {
			fs.StringVar(&window, "window", "", "how far back, e.g. 6h (default 24h)")
			fs.StringVar(&prefix, "prefix", "", "queue key prefix (default bull)")
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			res, err := c.QueueHistory(ctx, pos[0], pos[1], pos[2], prefix, window)
			if err != nil {
				return nil, nil, err
			}
			return res, func(w io.Writer) { printQueueHistory(w, res) }, nil
		},
	}
	return runAPICmd(prog, cmd, args, stdout, stderr, lookupEnv)
}

func printQueueHistory(w io.Writer, r apiclient.QueueHistory) {
	if len(r.Points) == 0 {
		_, _ = fmt.Fprintln(w, "no readings yet")
		return
	}
	num := func(v *int64) string {
		if v == nil {
			return "-"
		}
		return strconv.FormatInt(*v, 10)
	}
	_, _ = fmt.Fprintf(w, "%-22s %8s %8s %8s %10s\n", "AT", "WAITING", "ACTIVE", "FAILED", "OLDEST(s)")
	for _, p := range r.Points {
		_, _ = fmt.Fprintf(w, "%-22s %8s %8s %8s %10s\n", p.At, num(p.Waiting), num(p.Active), num(p.Failed), num(p.OldestWaitingSeconds))
	}
}
