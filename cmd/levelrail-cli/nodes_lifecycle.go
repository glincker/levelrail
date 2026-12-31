package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// lifecycleLabel is the state in words, "-" for a control plane that does not report one.
func lifecycleLabel(l *apiclient.ServerLifecycle) string {
	// ref: a1b9f1500a87
	if l == nil || l.State == "" {
		return "-"
	}
	return strings.ReplaceAll(l.State, "_", " ")
}

// lifecycleHint says what is going on with a delete that is not finished, empty for every other state.
func lifecycleHint(prog string, l *apiclient.ServerLifecycle) string {
	if l == nil {
		return ""
	}
	switch l.State {
	case "deleting":
		since := ""
		if l.Since != nil {
			since = " since " + l.Since.Format(time.RFC3339)
		}
		return "deleting" + since + ": " + l.ProviderAnswer + ". It is checked again on its own."
	case "delete_failed":
		return "delete failed, the server may still be billed: " + l.Reason + ". Run `" + prog + " " + l.NextStep + "` to try again."
	}
	return ""
}

func printLifecycleHuman(out io.Writer, label string, l *apiclient.ServerLifecycle) {
	if l == nil {
		return
	}
	_, _ = fmt.Fprintf(out, "%s%s\n", label, lifecycleLabel(l))
	if l.Since != nil {
		_, _ = fmt.Fprintf(out, "%-*s%s\n", len(label), "state since:", l.Since.Format(time.RFC3339))
	}
}

// serversWithoutNode are the created servers the node list does not show: not enrolled yet, or not deleted yet.
func serversWithoutNode(nodes []nodeResource, provisions []nodeProvisionResource) []nodeProvisionResource {
	shown := map[string]bool{}
	for _, n := range nodes {
		shown[n.ID] = true
		if n.Lifecycle != nil {
			shown[n.Lifecycle.ProvisionID] = true
		}
	}
	var out []nodeProvisionResource
	for _, p := range provisions {
		if p.Lifecycle == nil || shown[p.ID] || (p.NodeID != "" && shown[p.NodeID]) {
			continue
		}
		switch p.Lifecycle.State {
		case "creating", "enrolling", "deleting", "delete_failed":
			out = append(out, p)
		}
	}
	return out
}

// printServersWithoutNode follows an unfiltered node list. Without the right to read provisions the list stays as it was.
func printServersWithoutNode(ctx context.Context, out io.Writer, prog string, client *apiclient.Client, nodes []nodeResource, opts apiclient.ListNodesOptions) {
	if opts.Query != "" || opts.Offset > 0 || opts.Limit > 0 {
		return
	}
	provisions, err := client.ListNodeProvisions(ctx)
	if err != nil {
		return
	}
	rows := serversWithoutNode(nodes, provisions)
	if len(rows) == 0 {
		return
	}
	_, _ = fmt.Fprintln(out, "\nCloud servers without a node:")
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "PROVISION\tNAME\tPROVIDER\tSTATE\tCREATED")
	for _, p := range rows {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", p.ID, p.Name, p.Provider, lifecycleLabel(p.Lifecycle), p.CreatedAt.Format(time.RFC3339))
	}
	_ = tw.Flush()
	for _, p := range rows {
		if hint := lifecycleHint(prog, p.Lifecycle); hint != "" {
			_, _ = fmt.Fprintf(out, "%s: %s\n", p.Name, hint)
		}
	}
}
