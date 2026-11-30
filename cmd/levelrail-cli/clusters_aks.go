package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

type aksFlags struct {
	server, caFile, tenant, clientID, secretFile string
	kubeconfig, tokenFile, ctxName               string
	allowAdmin, local, eks, gke                  bool
}

// buildAKSRequest reads the client secret from a file or stdin only, never from an argument value.
func buildAKSRequest(name string, f aksFlags) (apiclient.ConnectK8sClusterRequest, error) {
	if f.eks || f.gke {
		return apiclient.ConnectK8sClusterRequest{}, newValidationError("--aks cannot be combined with --eks or --gke")
	}
	if f.kubeconfig != "" || f.tokenFile != "" {
		return apiclient.ConnectK8sClusterRequest{}, newValidationError("--aks does not take --kubeconfig or --token-file")
	}
	if f.local || f.ctxName != "" {
		return apiclient.ConnectK8sClusterRequest{}, newValidationError("--aks cannot be combined with --local or --context")
	}
	if f.server == "" || f.caFile == "" || f.tenant == "" || f.clientID == "" || f.secretFile == "" {
		return apiclient.ConnectK8sClusterRequest{}, newValidationError("--aks needs --server, --ca-file, --azure-tenant, --azure-client-id and --azure-secret-file")
	}
	secret, err := readSecretFileOrStdin(f.secretFile)
	if err != nil {
		return apiclient.ConnectK8sClusterRequest{}, newValidationError("%v", err)
	}
	ca, err := os.ReadFile(f.caFile) //nolint:gosec // operator-supplied path, reading it is the command's job
	if err != nil {
		return apiclient.ConnectK8sClusterRequest{}, newValidationError("read ca file: %v", err)
	}
	return apiclient.ConnectK8sClusterRequest{
		Name: name, Server: f.server, CA: string(ca), Auth: "azure_aks", AllowClusterAdmin: f.allowAdmin,
		AKS: &apiclient.ConnectK8sAKSParams{TenantID: f.tenant, ClientID: f.clientID, ClientSecret: strings.TrimSpace(secret)},
	}, nil
}

func runClustersConnectAKS(prog, name string, f aksFlags, a apiFlagVals, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	req, err := buildAKSRequest(name, f)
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
