package main

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/glincker/levelrail/internal/apiclient"
)

type gkeFlags struct {
	server, caFile, keyFile        string
	kubeconfig, tokenFile, ctxName string
	allowAdmin, local, eks         bool
}

// buildGKERequest reads the key from a file or stdin only, never from an argument value.
func buildGKERequest(name string, f gkeFlags) (apiclient.ConnectK8sClusterRequest, error) {
	if f.eks {
		return apiclient.ConnectK8sClusterRequest{}, newValidationError("--gke cannot be combined with --eks")
	}
	if f.kubeconfig != "" || f.tokenFile != "" {
		return apiclient.ConnectK8sClusterRequest{}, newValidationError("--gke does not take --kubeconfig or --token-file")
	}
	if f.local || f.ctxName != "" {
		return apiclient.ConnectK8sClusterRequest{}, newValidationError("--gke cannot be combined with --local or --context")
	}
	if f.server == "" || f.caFile == "" || f.keyFile == "" {
		return apiclient.ConnectK8sClusterRequest{}, newValidationError("--gke needs --server, --ca-file and --gcp-key-file")
	}
	key, err := readSecretFileOrStdin(f.keyFile)
	if err != nil {
		return apiclient.ConnectK8sClusterRequest{}, newValidationError("%v", err)
	}
	ca, err := os.ReadFile(f.caFile) //nolint:gosec // operator-supplied path, reading it is the command's job
	if err != nil {
		return apiclient.ConnectK8sClusterRequest{}, newValidationError("read ca file: %v", err)
	}
	return apiclient.ConnectK8sClusterRequest{
		Name: name, Server: f.server, CA: string(ca), Auth: "gcp_gke",
		GKE: &apiclient.ConnectK8sGKEParams{ServiceAccountKey: key}, AllowClusterAdmin: f.allowAdmin,
	}, nil
}

func runClustersConnectGKE(prog, name string, f gkeFlags, a apiFlagVals, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	req, err := buildGKERequest(name, f)
	if err != nil {
		return reportError(stdout, stderr, a.jsonOut, err)
	}
	client := apiClientFromFlags(prog, a.apiURL, a.token, a.profile, lookupEnv)
	res, err := client.ConnectK8sCluster(context.Background(), req)
	if err != nil {
		return reportError(stdout, stderr, a.jsonOut, fmt.Errorf("connect cluster %q: %w", name, err))
	}
	if err := renderResult(stdout, a.of.Format, a.of.Query, res, func() {
		printClustersTable(stdout, []apiclient.K8sClusterResource{res})
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}
