package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
)

type cliAgentBudget struct {
	MaxDeploysPerDay int    `json:"max_deploys_per_day"`
	MaxDeletesPerDay int    `json:"max_deletes_per_day"`
	OnExceed         string `json:"on_exceed"`
	UsedDeploys      int    `json:"used_deploys"`
	UsedDeletes      int    `json:"used_deletes"`
	Day              string `json:"day"`
	ResetsAt         string `json:"resets_at"`
}

func agentsBudgetUsage(prog string) string {
	// ref: 254dd16d2f9f
	return fmt.Sprintf(`  %[1]s agents budget <id> [--max-deploys N] [--max-deletes N] [--on-exceed refuse|hold] [--json]

budget shows an agent's daily caps and today's use. With --max-deploys or --max-deletes it sets
that cap (0 removes it); an agent past a cap is refused until 00:00 UTC or until the cap is raised.
--on-exceed hold makes it wait for approval instead: the request is held in the approvals queue
and runs once a person approves it.
`, prog)
}

func capText(n int) string {
	if n == 0 {
		return "no cap"
	}
	return fmt.Sprintf("%d per day", n)
}

func runAgentsBudget(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader) int {
	fs, usernameP, passwordP, apiURLP, profileP, jsonOutP, outputP, queryP := sessionFlagSet(prog, "agents budget", "print the result as JSON", stderr)
	maxDeploys := fs.Int("max-deploys", -1, "deploys, rollbacks and promotes allowed per day (0 for no cap)")
	maxDeletes := fs.Int("max-deletes", -1, "deletes allowed per day (0 for no cap)")
	onExceed := fs.String("on-exceed", "", "what happens past a cap: refuse (default) or hold for approval")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, agentsBudgetUsage(prog)) }
	if err := fs.Parse(reorderArgsFlagsFirst(fs, args)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}
	format, ferr := resolveOutputFormat(*jsonOutP, *outputP)
	if ferr != nil {
		_, _ = fmt.Fprintf(stderr, "%s: %s\n", prog, ferr)
		return exitValidation
	}
	if fs.NArg() != 1 {
		_, _ = fmt.Fprintf(stderr, "%s: agents budget requires an agent id\n\n%s", prog, agentsBudgetUsage(prog))
		return exitUsage
	}
	ctx := context.Background()
	sc, _, err := loggedInSessionClient(ctx, sessionFlags{*usernameP, *passwordP, *apiURLP, *profileP}, prog, lookupEnv, stdin, stderr)
	if err != nil {
		return reportError(stdout, stderr, *jsonOutP, err)
	}
	path := "/api/v1/agents/" + pathEscape(fs.Arg(0)) + "/budget"
	fail := func(err error) int {
		return reportError(stdout, stderr, *jsonOutP, fmt.Errorf("agents budget: %w", err))
	}
	var out cliAgentBudget
	if err := sc.do(ctx, http.MethodGet, path, nil, &out); err != nil {
		return fail(err)
	}
	if *onExceed != "" && *onExceed != "refuse" && *onExceed != "hold" {
		_, _ = fmt.Fprintf(stderr, "%s: --on-exceed must be refuse or hold\n", prog)
		return exitValidation
	}
	if *maxDeploys >= 0 || *maxDeletes >= 0 || *onExceed != "" {
		body := map[string]any{"max_deploys_per_day": out.MaxDeploysPerDay, "max_deletes_per_day": out.MaxDeletesPerDay, "on_exceed": *onExceed}
		if *maxDeploys >= 0 {
			body["max_deploys_per_day"] = *maxDeploys
		}
		if *maxDeletes >= 0 {
			body["max_deletes_per_day"] = *maxDeletes
		}
		if err := sc.do(ctx, http.MethodPut, path, body, &out); err != nil {
			return fail(err)
		}
	}
	return writeScheduledTaskResult(stdout, stderr, outputFlags{format, *queryP}, out, func() {
		_, _ = fmt.Fprintf(stdout, "deploys: %d used, %s\ndeletes: %d used, %s\non exceed: %s\nresets %s\n",
			out.UsedDeploys, capText(out.MaxDeploysPerDay), out.UsedDeletes, capText(out.MaxDeletesPerDay), refuseIfEmpty(out.OnExceed), out.ResetsAt)
	})
}

func refuseIfEmpty(s string) string {
	if s == "" {
		return "refuse"
	}
	return s
}
