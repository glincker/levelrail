package main

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runClustersWorkloads handles "workloads <cluster> [--namespace NS] [--limit N] [--continue TOKEN]".
func runClustersWorkloads(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	name, rest := splitClusterName(args)
	fs, tokenP, apiURLP, profileP, jsonOutP, outputP, queryP := apiFlagSet(prog, "clusters workloads", "print the result as JSON to stdout and nothing else", stderr)
	var namespace, cont string
	var limit int
	fs.StringVar(&namespace, "namespace", "", "only this namespace (default: every namespace)")
	fs.IntVar(&limit, "limit", 0, "page size (default and cap: the server k8s.workloads_page_size)")
	fs.StringVar(&cont, "continue", "", "continue token printed by the previous page")
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, rest, apiFlagPtrs{tokenP, apiURLP, profileP, jsonOutP, outputP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if pos := fs.Args(); name == "" && len(pos) > 0 {
		name = pos[0]
	}
	if name == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("a cluster name is required"))
	}
	if limit < 0 {
		return reportError(stdout, stderr, jsonOut, newValidationError("--limit must not be negative"))
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	page, err := client.ListK8sWorkloads(context.Background(), name, namespace, limit, cont)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("clusters workloads: %w", err))
	}
	return renderClusterOut(stdout, stderr, of, page, func() {
		printClusterWorkloads(stdout, page.Workloads)
		if page.Truncated && page.Continue != "" {
			nsFlag := ""
			if namespace != "" {
				nsFlag = " --namespace " + namespace
			}
			_, _ = fmt.Fprintf(stdout, "more workloads: run %s clusters workloads %s%s --continue %s\n", prog, name, nsFlag, strconv.Quote(page.Continue))
		}
	})
}

func printClusterWorkloads(out io.Writer, rows []apiclient.K8sWorkloadRow) {
	if len(rows) == 0 {
		_, _ = fmt.Fprintln(out, "no other workloads")
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "NAMESPACE\tNAME\tIMAGE\tREADY")
	for _, w := range rows {
		image := w.Image
		if w.ExtraContainers > 0 {
			image += fmt.Sprintf(" (+%d)", w.ExtraContainers)
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%d/%d\n", w.Namespace, w.Name, image, w.ReadyReplicas, w.DesiredReplicas)
	}
	_ = tw.Flush()
}
