package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runTemplatesProof lists every template with its proof state and age.
func runTemplatesProof(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: e5f3bd855423
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "templates proof", "print the result as a JSON array to stdout and nothing else", stderr)
	var status string
	fs.StringVar(&status, "status", "", "only templates in this state: proven, stale, failed or none")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s templates proof [--status S] [flags]\n\nLists each template with its last live smoke result, the pass date and age,\nthe image size and the failure reason. Proven means a pass inside the\nfreshness window (setting catalog.proof_freshness_days).\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	all, err := client.ListServiceTemplates(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list service templates: %w", err))
	}
	result := filterProof(all, status)
	return writeScheduledTaskResult(stdout, stderr, of, result, func() { printProofTable(stdout, result) })
}

// filterProof keeps the templates in the wanted proof state; empty keeps all.
func filterProof(all []apiclient.ServiceTemplateListItem, status string) []apiclient.ServiceTemplateListItem {
	if status == "" {
		return all
	}
	kept := make([]apiclient.ServiceTemplateListItem, 0, len(all))
	for _, t := range all {
		if strings.EqualFold(t.ProofStatus, status) {
			kept = append(kept, t)
		}
	}
	return kept
}

func printProofTable(w io.Writer, items []apiclient.ServiceTemplateListItem) {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tPROOF\tPASSED\tAGE\tIMAGE\tFAILURE")
	for _, t := range items {
		age, size := "-", "-"
		if t.PassedAt != "" {
			age = fmt.Sprintf("%dd", t.ProofAgeDays)
		}
		if t.ImageBytes > 0 {
			size = fmt.Sprintf("%.0f MB", float64(t.ImageBytes)/1e6)
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", t.ID, t.ProofStatus, dashIfEmpty(t.PassedAt), age, size, dashIfEmpty(t.FailReason))
	}
	_ = tw.Flush()
}
