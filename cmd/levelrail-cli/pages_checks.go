package main

import (
	"context"
	"fmt"
	"io"
	"slices"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	pagesCheckOK   = "ok"
	pagesCheckWarn = "warn"
	pagesCheckFail = "fail"
)

// runPagesChecks prints a published site's health checks, so a CI deploy can gate on them.
func runPagesChecks(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: e13d35162497
	fs, tokenP, apiURLP, profileP, jsonP, outputP, queryP := apiFlagSet(prog, "pages checks", "print the result as JSON to stdout and nothing else", stderr)
	failOn := fs.String("fail-on", "", "exit non-zero when a finding is this bad: warn or fail")
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s pages checks <site> [--fail-on warn|fail] [flags]\n\nScores a published static site: broken links, large files, missing tags.\n\nFlags:\n", prog))
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiURLP, profileP, jsonP, outputP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	site, ok := requireOneArg(fs, stderr, prog, "pages checks", "site name")
	if !ok {
		return exitUsage
	}
	if *failOn != "" && *failOn != pagesCheckWarn && *failOn != pagesCheckFail {
		return usageError(stderr, prog, "--fail-on must be warn or fail")
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.StaticSiteChecks(context.Background(), site)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("check site %q: %w", site, err))
	}
	if code := writeResult(stdout, stderr, of, res, func() { printPagesChecks(stdout, res) }); code != exitOK {
		return code
	}
	if pagesChecksFail(res.Checks, *failOn) {
		return exitCheckFailed
	}
	return exitOK
}

func pagesChecksFail(checks []apiclient.StaticSiteCheck, level string) bool {
	if level == "" {
		return false
	}
	return slices.ContainsFunc(checks, func(c apiclient.StaticSiteCheck) bool {
		return c.Status == pagesCheckFail || (level == pagesCheckWarn && c.Status == pagesCheckWarn)
	})
}

func printPagesChecks(w io.Writer, res apiclient.StaticSiteChecks) {
	_, _ = fmt.Fprintf(w, "score %d, %d files scanned\n", res.Score, res.FilesScanned)
	if res.Truncated {
		_, _ = fmt.Fprintln(w, "the scan stopped at the file limit, so some files were not checked")
	}
	findings := slices.DeleteFunc(slices.Clone(res.Checks), func(c apiclient.StaticSiteCheck) bool { return c.Status == pagesCheckOK })
	if len(findings) == 0 {
		_, _ = fmt.Fprintln(w, "no findings")
		return
	}
	tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "STATUS\tFINDING\tPATH\tDETAIL")
	for _, c := range findings {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", sanitizeServerText(c.Status), sanitizeServerText(c.Title), orStr(sanitizeServerText(c.Path), "-"), sanitizeServerText(c.Detail))
	}
	_ = tw.Flush()
}
