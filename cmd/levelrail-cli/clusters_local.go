package main

import (
	"context"
	"fmt"
	"io"
	"strings"
)

// localPlan is printed only. Levelrail never runs these commands for the operator.
type localPlan struct {
	Version   string   `json:"version"`
	Install   []string `json:"install"`
	Uninstall []string `json:"uninstall"`
	Connect   []string `json:"connect"`
	Notes     []string `json:"notes"`
}

func buildLocalPlan(version string) localPlan {
	base := "https://github.com/k3s-io/k3s/releases/download/" + strings.ReplaceAll(version, "+", "%2B")
	return localPlan{
		Version: version,
		Install: []string{
			"curl -sfL https://get.k3s.io -o k3s-install.sh",
			"less k3s-install.sh",
			"sudo INSTALL_K3S_VERSION='" + version + "' INSTALL_K3S_SKIP_START=false sh k3s-install.sh --write-kubeconfig-mode 600",
			"sudo k3s kubectl get nodes",
		},
		Uninstall: []string{"sudo /usr/local/bin/k3s-uninstall.sh"},
		Connect: []string{
			"sudo cat /etc/rancher/k3s/k3s.yaml > k3s-kubeconfig.yaml",
			"levelrail-cli clusters connect local-k3s --local --kubeconfig ./k3s-kubeconfig.yaml",
		},
		Notes: []string{
			"Nothing here was run. Read each command, then run it yourself on the host.",
			"Checksum: compare the installer you downloaded with the one you reviewed, and the k3s binary with " + base + "/sha256sum-amd64.txt (use the file for your architecture).",
			"Connecting a local cluster needs the runtime setting k8s.local_clusters_enabled. The version comes from k8s.k3s_version.",
		},
	}
}

func runClustersLocal(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 || args[0] != "plan" {
		_, _ = fmt.Fprintf(stderr, "usage: %s clusters local plan [flags]\n", prog)
		return exitUsage
	}
	return runClustersVerb(prog, "local plan", false, args[1:], stdout, stderr, lookupEnv, clustersLocalPlan)
}

func clustersLocalPlan(ctx context.Context, c *Client, _ string) (any, func(io.Writer), error) {
	s, err := c.GetRuntimeSetting(ctx, "k8s.k3s_version")
	if err != nil {
		return nil, nil, err
	}
	version, _ := s.Value.(string)
	if version == "" {
		return nil, nil, newValidationError("the k8s.k3s_version setting is empty")
	}
	plan := buildLocalPlan(version)
	return plan, func(w io.Writer) {
		section := func(title string, lines []string) {
			_, _ = fmt.Fprintf(w, "%s\n", title)
			for _, l := range lines {
				_, _ = fmt.Fprintf(w, "  %s\n", l)
			}
			_, _ = fmt.Fprintln(w)
		}
		_, _ = fmt.Fprintf(w, "k3s %s (print only)\n\n", plan.Version)
		section("Install:", plan.Install)
		section("Connect:", plan.Connect)
		section("Uninstall:", plan.Uninstall)
		section("Notes:", plan.Notes)
	}, nil
}
