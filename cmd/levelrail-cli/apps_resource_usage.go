package main

import (
	"context"
	"fmt"
	"io"
	"slices"
	"sort"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/footprint"
)

// The table sorts by CPU descending; --json keeps the server's name order.
func runAppsResourceUsage(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps resource-usage", "print resource usage as a JSON array to stdout and nothing else", stderr)
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s apps resource-usage [flags]\n\nLists every app's latest known CPU, memory, and network usage, ranked by\nCPU descending, the same ranking the dashboard shows.\n\nFlags:\n", prog))

	includeDatabases := fs.Bool("include-databases", false, "also list databases, with a KIND column")

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	list := client.ListAppResourceUsage
	if *includeDatabases {
		list = client.ListResourceUsageWithDatabases
	}
	usage, err := list(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list app resource usage: %w", err))
	}

	return writeResult(stdout, stderr, of, usage, func() { printAppResourceUsageTable(stdout, usage) })
}

func printAppResourceUsageTable(out io.Writer, usage []appResourceUsageResource) {
	if len(usage) == 0 {
		_, _ = fmt.Fprintln(out, "no apps")
		return
	}
	ranked := make([]appResourceUsageResource, len(usage))
	copy(ranked, usage)
	sort.Slice(ranked, func(i, j int) bool {
		return cpuPercentOrZero(ranked[i]) > cpuPercentOrZero(ranked[j])
	})

	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	withKind := slices.ContainsFunc(ranked, func(u appResourceUsageResource) bool { return u.Kind != "" })
	if withKind {
		_, _ = fmt.Fprint(tw, "KIND\t")
	}
	_, _ = fmt.Fprintln(tw, "NAME\tCPU\tMEMORY\tNET RX\tNET TX\tDISK R\tDISK W")
	for _, u := range ranked {
		if withKind {
			_, _ = fmt.Fprintf(tw, "%s\t", u.Kind)
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			u.Name, formatCPUPercent(u.CPUPercent), formatMemoryUsage(u.MemoryUsageBytes, u.MemoryLimitBytes),
			formatByteRate(u.NetworkRxBytes), formatByteRate(u.NetworkTxBytes),
			formatByteRate(u.DiskReadBytes), formatByteRate(u.DiskWriteBytes))
	}
	_ = tw.Flush()
}

func cpuPercentOrZero(u appResourceUsageResource) float64 {
	if u.CPUPercent == nil {
		return 0
	}
	return *u.CPUPercent
}

func formatCPUPercent(v *float64) string {
	if v == nil {
		return "-"
	}
	return footprint.FormatCPUPercent(*v)
}

func formatMemoryUsage(usage, limit *float64) string {
	if usage == nil {
		return "-"
	}
	used := formatRecommendationBytes(int64(*usage))
	if limit == nil || *limit <= 0 {
		return used
	}
	return fmt.Sprintf("%s / %s", used, formatRecommendationBytes(int64(*limit)))
}

func formatByteRate(v *float64) string {
	if v == nil {
		return "-"
	}
	return formatRecommendationBytes(int64(*v))
}
