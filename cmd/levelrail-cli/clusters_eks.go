package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

type eksFlags struct {
	server, caFile, region, cluster, keyID string
	secretFile, sessionFile                string
	kubeconfig, tokenFile, ctxName         string
	allowAdmin, local                      bool
}

type apiFlagVals struct {
	token, apiURL, profile string
	jsonOut                bool
	of                     outputFlags
}

// buildEKSRequest reads the secrets from a file or stdin only, never from an argument value.
func buildEKSRequest(name string, f eksFlags) (apiclient.ConnectK8sClusterRequest, error) {
	if f.kubeconfig != "" || f.tokenFile != "" {
		return apiclient.ConnectK8sClusterRequest{}, newValidationError("--eks does not take --kubeconfig or --token-file")
	}
	if f.local || f.ctxName != "" {
		return apiclient.ConnectK8sClusterRequest{}, newValidationError("--eks cannot be combined with --local or --context")
	}
	if f.region == "" || f.cluster == "" || f.server == "" || f.caFile == "" || f.keyID == "" || f.secretFile == "" {
		return apiclient.ConnectK8sClusterRequest{}, newValidationError("--eks needs --region, --eks-cluster, --server, --ca-file, --aws-key-id and --aws-secret-file")
	}
	if f.secretFile == "-" && f.sessionFile == "-" {
		return apiclient.ConnectK8sClusterRequest{}, newValidationError("only one input can read stdin")
	}
	secret, err := readSecretFileOrStdin(f.secretFile)
	if err != nil {
		return apiclient.ConnectK8sClusterRequest{}, newValidationError("%v", err)
	}
	e := &apiclient.ConnectK8sEKSParams{
		Region: f.region, ClusterName: f.cluster, AccessKeyID: f.keyID, SecretAccessKey: strings.TrimSpace(secret),
	}
	if f.sessionFile != "" {
		sess, err := readSecretFileOrStdin(f.sessionFile)
		if err != nil {
			return apiclient.ConnectK8sClusterRequest{}, newValidationError("%v", err)
		}
		e.SessionToken = strings.TrimSpace(sess)
	}
	ca, err := os.ReadFile(f.caFile) //nolint:gosec // operator-supplied path, reading it is the command's job
	if err != nil {
		return apiclient.ConnectK8sClusterRequest{}, newValidationError("read ca file: %v", err)
	}
	return apiclient.ConnectK8sClusterRequest{Name: name, Server: f.server, CA: string(ca), Auth: "aws_eks", EKS: e, AllowClusterAdmin: f.allowAdmin}, nil
}

func runClustersConnectEKS(prog, name string, f eksFlags, a apiFlagVals, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	req, err := buildEKSRequest(name, f)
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
