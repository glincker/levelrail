package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runAppsDeploysBudget is "apps deploys budget get <app>" and "set <app> <duration|off>".
func runAppsDeploysBudget(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: e3aafceeb06d
	usage := fmt.Sprintf(`Usage:
  %[1]s apps deploys budget get <app> [flags]
  %[1]s apps deploys budget set <app> <duration|off> [flags]

The budget is how long one deploy of the app may take, waits included (for
example 90s or 5m). The deploy duration alert names apps that go over it.
`, prog)
	if len(args) == 0 || (args[0] != "get" && args[0] != "set") {
		_, _ = fmt.Fprint(stderr, usage)
		return exitUsage
	}
	set := args[0] == "set"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps deploys budget", "print the budget as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, usage) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args[1:], apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	want := 1
	if set {
		want = 2
	}
	rest := fs.Args()
	if len(rest) != want {
		_, _ = fmt.Fprint(stderr, usage)
		return exitUsage
	}
	var seconds int64
	if set && rest[1] != "off" {
		d, err := time.ParseDuration(rest[1])
		if err != nil || d < time.Second {
			return reportError(stdout, stderr, jsonOut, newValidationError("the budget must be a duration of at least 1s, such as 90s or 5m, or off"))
		}
		seconds = int64(d / time.Second)
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	var res apiclient.DeployBudget
	var err error
	if set {
		res, err = client.SetDeployBudget(context.Background(), rest[0], seconds)
	} else {
		res, err = client.GetDeployBudget(context.Background(), rest[0])
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("deploy budget for app %q: %w", rest[0], err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		if res.BudgetSeconds == 0 {
			_, _ = fmt.Fprintf(stdout, "Deploy budget: none\nnext: %s apps deploys budget set %s 5m\n", prog, res.App)
			return
		}
		_, _ = fmt.Fprintf(stdout, "Deploy budget: %s\n", time.Duration(res.BudgetSeconds)*time.Second)
	})
}
