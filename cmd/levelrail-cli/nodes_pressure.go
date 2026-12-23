package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// nodePressureRow joins the latest usage reading with the node's heartbeat, the same two sources the dashboard pressure row reads.
type nodePressureRow struct {
	NodeID           string   `json:"node_id"`
	Name             string   `json:"name"`
	Status           string   `json:"status"`
	MemoryPercent    *float64 `json:"memory_percent,omitempty"`
	DiskPercent      *float64 `json:"disk_percent,omitempty"`
	HeartbeatAgeSecs *int64   `json:"heartbeat_age_seconds,omitempty"`
}

func runNodesPressure(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: c411e9548d92
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes pressure", "print node pressure as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s nodes pressure [flags]\n\nShows disk and memory percent plus heartbeat age for every node, the same\ndata as the dashboard pressure row.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	usage, err := client.GetFleetResourceUsage(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get fleet resource usage: %w", err))
	}
	nodes, err := client.ListNodes(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list nodes: %w", err))
	}
	rows := buildNodePressureRows(usage.Nodes, nodes, time.Now())
	if err := renderResult(stdout, of.Format, of.Query, rows, func() { printNodePressureTable(stdout, rows) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func buildNodePressureRows(usage []apiclient.NodeResourceUsageResource, nodes []apiclient.NodeResource, now time.Time) []nodePressureRow {
	byID := make(map[string]apiclient.NodeResource, len(nodes))
	for _, n := range nodes {
		byID[n.ID] = n
	}
	rows := make([]nodePressureRow, 0, len(usage))
	for _, u := range usage {
		row := nodePressureRow{
			NodeID:        u.NodeID,
			Name:          u.Name,
			MemoryPercent: memoryUsedPercent(u),
			DiskPercent:   usedPercent(u.DiskUsedBytes, u.DiskTotalBytes),
		}
		if u.IsLocal && u.NodeID == "local" {
			row.NodeID = "(this host)"
		}
		if n, found := byID[u.NodeID]; found {
			row.Status = n.Status
			if n.LastSeenAt != nil {
				age := int64(now.Sub(*n.LastSeenAt).Seconds())
				row.HeartbeatAgeSecs = &age
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// memoryUsedPercent prefers real host numbers (total minus available), the same rule the dashboard uses.
func memoryUsedPercent(u apiclient.NodeResourceUsageResource) *float64 {
	if u.MemoryTotalBytes != nil && u.MemoryAvailableBytes != nil {
		used := *u.MemoryTotalBytes - *u.MemoryAvailableBytes
		return usedPercent(&used, u.MemoryTotalBytes)
	}
	return usedPercent(u.MemoryUsageBytes, u.MemoryTotalBytes)
}

func usedPercent(used, total *float64) *float64 {
	if used == nil || total == nil || *total <= 0 {
		return nil
	}
	p := *used / *total * 100
	return &p
}

func printNodePressureTable(out io.Writer, rows []nodePressureRow) {
	if len(rows) == 0 {
		_, _ = fmt.Fprintln(out, "no nodes")
		return
	}
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "NODE\tSTATUS\tMEMORY\tDISK\tHEARTBEAT")
	for _, r := range rows {
		hb := "-"
		if r.HeartbeatAgeSecs != nil {
			hb = (time.Duration(*r.HeartbeatAgeSecs) * time.Second).String() + " ago"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", r.Name, orDash(r.Status), pctOrDash(r.MemoryPercent), pctOrDash(r.DiskPercent), hb)
	}
	_ = tw.Flush()
}

func pctOrDash(p *float64) string {
	if p == nil {
		return "-"
	}
	return fmt.Sprintf("%.1f%%", *p)
}
