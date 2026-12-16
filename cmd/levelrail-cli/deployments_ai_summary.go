package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// deployAISummaryStateText explains a state that carries no summary.
var deployAISummaryStateText = map[string]string{
	"disabled":    "AI failure summaries are off (runtime setting deploy.ai_failure_summary)",
	"no_provider": "no AI provider is configured",
	"not_failed":  "this deploy did not fail",
	"no_evidence": "the deploy left no error or log lines to summarize",
	"none":        "no summary yet; run again with --generate",
}

func runDeploymentsAISummary(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenP, apiURLP, profileP, jsonP, outputP, queryP := apiFlagSet(prog, "deploys ai-summary", "print the summary as JSON to stdout and nothing else", stderr)
	generate := fs.Bool("generate", false, "summarize the failed deploy now, replacing any earlier summary")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s deploys ai-summary <deploy-id> [--generate] [flags]\n", prog)
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiURLP, profileP, jsonP, outputP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, "deploys ai-summary", "a deploy id", 1)
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	var (
		sum apiclient.DeployAISummary
		err error
	)
	if *generate {
		sum, err = client.GenerateDeployAISummary(context.Background(), rest[0])
	} else {
		sum, err = client.DeployAISummary(context.Background(), rest[0])
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("deploy ai summary: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, sum, func() { printDeployAISummary(stdout, sum) })
}

func printDeployAISummary(out io.Writer, s apiclient.DeployAISummary) {
	_, _ = fmt.Fprintf(out, "deploy %s: %s\n", s.DeployID, s.State)
	if s.Summary == nil {
		if text, ok := deployAISummaryStateText[s.State]; ok {
			_, _ = fmt.Fprintf(out, "  %s\n", text)
		}
		return
	}
	if s.Summary.Error != "" {
		_, _ = fmt.Fprintf(out, "  error: %s\n", cleanWhyText(s.Summary.Error))
	}
	if s.Summary.Cause != "" {
		_, _ = fmt.Fprintf(out, "  cause: %s\n", cleanWhyText(s.Summary.Cause))
	}
	if s.Summary.NextStep != "" {
		_, _ = fmt.Fprintf(out, "  next:  %s\n", cleanWhyText(s.Summary.NextStep))
	}
	if s.Summary.Model != "" {
		_, _ = fmt.Fprintf(out, "  by %s/%s, AI written: check before acting\n", s.Summary.Provider, s.Summary.Model)
	}
}
