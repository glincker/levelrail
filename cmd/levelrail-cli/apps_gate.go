package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runAppsGate handles "apps gate show|set|remove <app>".
func runAppsGate(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: b95c1d6f9de1
	usage := func() { _, _ = fmt.Fprint(stderr, appsGateUsage(prog)) }
	if len(args) == 0 || (args[0] != "show" && args[0] != "set" && args[0] != "remove") {
		usage()
		return exitUsage
	}
	verb := args[0]
	label := "apps gate " + verb
	fs, tokenP, apiURLP, profileP, jsonP, outputP, queryP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	var cfg apiclient.DeployGateConfig
	if verb == "set" {
		fs.StringVar(&cfg.URL, "url", "", "https URL asked before every deploy goes live")
		fs.IntVar(&cfg.TimeoutSeconds, "timeout", 0, "seconds to wait for an answer (default 30, max 120)")
		fs.StringVar(&cfg.OnTimeout, "on-timeout", "", "fail (default) or pass when the gate does not answer")
		fs.BoolVar(&cfg.RotateSecret, "rotate-secret", false, "issue a new signing secret")
	}
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsGateUsage(prog)) }
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args[1:], apiFlagPtrs{tokenP, apiURLP, profileP, jsonP, outputP, queryP}, stderr, singleArgCmd{prog, label, "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	ctx := context.Background()
	var gate apiclient.DeployGate
	var err error
	switch verb {
	case "show":
		gate, err = client.GetExternalGate(ctx, name)
	case "set":
		gate, err = client.SetExternalGate(ctx, name, cfg)
	case "remove":
		err = client.DeleteExternalGate(ctx, name)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s for app %q: %w", label, name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, gate, func() {
		if !gate.Configured {
			_, _ = fmt.Fprintln(stdout, "no external gate")
			return
		}
		_, _ = fmt.Fprintf(stdout, "%s (timeout %ds, on timeout %s)\n", gate.URL, gate.TimeoutSeconds, gate.OnTimeout)
		if gate.SigningSecret != "" {
			_, _ = fmt.Fprintf(stdout, "signing secret, shown once: %s\n", gate.SigningSecret)
		}
		for _, r := range gate.Runs {
			_, _ = fmt.Fprintf(stdout, "  %s  %s  %s\n", r.CreatedAt.Local().Format("2006-01-02 15:04"), r.Status, r.Reason)
		}
	})
}

func appsGateUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps gate show <app>
  %[1]s apps gate set <app> --url URL [--timeout 30] [--on-timeout fail|pass] [--rotate-secret]
  %[1]s apps gate remove <app>
`, prog)
}
