package main

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	findingGPU     = "gpu"
	findingDevices = "devices"
)

// warnTemplateHardware warns when a template wants a GPU or host devices and the target has no GPU.
// Templates marked requires_gpu are skipped: the server already refuses those and names the nodes.
func warnTemplateHardware(client *apiclient.Client, stderr io.Writer, id string, detail apiclient.ServiceTemplateDetail, node string) {
	// ref: ca279fd1ed1d
	wants := slices.ContainsFunc(detail.Requirements.Findings, func(f apiclient.TemplateFinding) bool {
		return f.Code == findingGPU || f.Code == findingDevices
	})
	// A label selector leaves the target to the server, so there is nothing to check.
	if !wants || detail.RequiresGPU || strings.Contains(node, "=") {
		return
	}
	nodes, err := client.ListGPUNodes(context.Background())
	if err != nil {
		return
	}
	var with []string
	for _, n := range nodes {
		if !n.Present || n.GPUCount == 0 {
			continue
		}
		if (node == "" && n.IsLocal) || (node != "" && (n.NodeID == node || n.Name == node)) {
			return
		}
		with = append(with, n.Name)
	}
	hint := "no node reports a GPU"
	if len(with) > 0 {
		hint = "nodes with a GPU: " + strings.Join(with, ", ") + " (pick one with --node)"
	}
	_, _ = fmt.Fprintf(stderr, "warning: template %q asks for a GPU or host devices and the target server has no GPU; %s\n", id, hint)
}
