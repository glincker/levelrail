package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// Dispatches the cluster verbs; the name is the first positional argument.
func runClusters(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, clustersUsage(prog))
		return exitUsage
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, clustersUsage(prog))
		return exitOK
	case "local":
		return runClustersLocal(prog, rest, stdout, stderr, lookupEnv)
	case "rbac":
		return runClustersRBAC(prog, rest, stdout, stderr)
	case "list":
		return runClustersVerb(prog, sub, false, rest, stdout, stderr, lookupEnv, clustersList)
	case "show", "test", "health", "nodes", "namespaces", "disconnect":
		return runClustersVerb(prog, sub, true, rest, stdout, stderr, lookupEnv, nil)
	case "deploy":
		return runClustersDeploy(prog, rest, stdout, stderr, lookupEnv)
	case "deployments", "status":
		return runClustersDeployVerb(prog, sub, rest, stdout, stderr, lookupEnv)
	case "workloads":
		return runClustersWorkloads(prog, rest, stdout, stderr, lookupEnv)
	case "logs":
		return runClustersLogs(prog, rest, stdout, stderr, lookupEnv)
	case "remove":
		return runClustersRemove(prog, rest, stdout, stderr, lookupEnv)
	case "rollout":
		return runClustersRollout(prog, rest, stdout, stderr, lookupEnv)
	case "pull-secret":
		return runClustersPullSecret(prog, rest, stdout, stderr, lookupEnv)
	case "connect":
		return runClustersConnect(prog, rest, stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown clusters subcommand %q\n\n", prog, sub)
		_, _ = fmt.Fprint(stderr, clustersUsage(prog))
		return exitUsage
	}
}

func clustersUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s clusters connect <name> (--kubeconfig FILE | --server URL --token-file FILE [--ca-file FILE]) [--context C] [--local] [--allow-cluster-admin] [flags]
  %[1]s clusters connect <name> --eks --region R --eks-cluster C --server URL --ca-file FILE --aws-key-id ID --aws-secret-file FILE [--aws-session-file FILE] [flags]
  %[1]s clusters connect <name> --gke --server URL --ca-file FILE --gcp-key-file FILE [flags]
  %[1]s clusters connect <name> --aks --server URL --ca-file FILE --azure-tenant ID --azure-client-id ID --azure-secret-file FILE [flags]
  %[1]s clusters connect <name> --agent [--namespace NS,...] [--cluster-read] [--writes] [--control-plane-addr HOST:PORT] [flags]  cluster behind a firewall (experimental)
  %[1]s clusters list [flags]                 connected Kubernetes clusters
  %[1]s clusters show <name> [flags]          one cluster
  %[1]s clusters test <name> [flags]          read-only connection test
  %[1]s clusters health <name> [flags]        server version, node count and ready ratio
  %[1]s clusters nodes <name> [flags]         nodes with readiness and roles
  %[1]s clusters namespaces <name> [flags]    namespaces
  %[1]s clusters workloads <name> [--namespace NS] [--limit N] [--continue TOKEN]  other workloads: Deployments not deployed from here (read-only)
  %[1]s clusters disconnect <name> [flags]    forget the stored credential
  %[1]s clusters deploy <name> --app A --image I --port N [--env-file F] [--replicas N] [--host H] [--namespace NS] [--allow-root] [--pull-secret NAME]
  %[1]s clusters deployments <name> [flags]   apps deployed to a cluster
  %[1]s clusters status <name> <app> [flags]  rollout state, conditions and ingress address
  %[1]s clusters logs <name> <app> [--tail N] [--pod P] [flags]  tail the logs of a deployed app
  %[1]s clusters remove <name> <app> [--yes]  delete the app's Deployment, Service and Ingress (the namespace stays)
  %[1]s clusters rollout history <name> <app> [flags]  revisions the cluster still keeps
  %[1]s clusters rollout undo <name> <app> --revision N [--yes]  return to an earlier revision (without --yes it only previews)
  %[1]s clusters pull-secret add <cluster> <name> --registry HOST --username U (--password-file FILE | --password-file -)  store a private registry credential
  %[1]s clusters pull-secret list <cluster> [flags]  stored registry credentials (names and hosts only)
  %[1]s clusters pull-secret remove <cluster> <name> [flags]  delete a stored registry credential
  %[1]s clusters local plan [flags]           print (never run) the k3s install and uninstall commands for this host
  %[1]s clusters rbac --namespace NS [--cluster-read] [--workloads] [flags]  print a namespace-scoped ServiceAccount, Role and RoleBinding (--cluster-read adds a read-only ClusterRole for nodes, namespaces and ingresses, needed for --host; --workloads adds one for deployments, needed for clusters workloads)

Credentials come from a file, or "-" for stdin, never from an argument.
`, prog)
}

// clustersList is the only verb without a name, kept in the same shape as the named ones.
func clustersList(ctx context.Context, c *Client, _ string) (any, func(io.Writer), error) {
	rows, err := c.ListK8sClusters(ctx)
	if err != nil {
		return nil, nil, err
	}
	return rows, func(w io.Writer) { printClustersTable(w, rows) }, nil
}

type clusterVerbFn func(ctx context.Context, c *Client, name string) (any, func(io.Writer), error)

func clusterVerbFor(verb string) clusterVerbFn {
	switch verb {
	case "show":
		return func(ctx context.Context, c *Client, name string) (any, func(io.Writer), error) {
			r, err := c.GetK8sCluster(ctx, name)
			if err != nil {
				return r, nil, err
			}
			// Health is best effort: a credential without node access still shows the row.
			h, herr := c.GetK8sClusterHealth(ctx, name)
			if herr != nil {
				return r, func(w io.Writer) { printClustersTable(w, []apiclient.K8sClusterResource{r}) }, nil
			}
			res := struct {
				apiclient.K8sClusterResource
				Health apiclient.K8sHealth `json:"health"`
			}{r, h}
			return res, func(w io.Writer) {
				printClustersTable(w, []apiclient.K8sClusterResource{r})
				printClusterHealth(w, h)
			}, nil
		}
	case "test":
		return func(ctx context.Context, c *Client, name string) (any, func(io.Writer), error) {
			r, err := c.TestK8sCluster(ctx, name)
			return r, func(w io.Writer) {
				_, _ = fmt.Fprintf(w, "ok=%t class=%s cluster_admin=%t\n", r.OK, r.Class, r.ClusterAdmin)
			}, err
		}
	case "health":
		return func(ctx context.Context, c *Client, name string) (any, func(io.Writer), error) {
			h, err := c.GetK8sClusterHealth(ctx, name)
			return h, func(w io.Writer) { printClusterHealth(w, h) }, err
		}
	case "nodes":
		return func(ctx context.Context, c *Client, name string) (any, func(io.Writer), error) {
			rows, err := c.ListK8sNodes(ctx, name)
			return rows, func(w io.Writer) { printClusterNodes(w, rows) }, err
		}
	case "namespaces":
		return func(ctx context.Context, c *Client, name string) (any, func(io.Writer), error) {
			rows, err := c.ListK8sNamespaces(ctx, name)
			return rows, func(w io.Writer) { printClusterNamespaces(w, rows) }, err
		}
	default:
		return func(ctx context.Context, c *Client, name string) (any, func(io.Writer), error) {
			err := c.DisconnectK8sCluster(ctx, name)
			res := map[string]string{"cluster": name, "status": "disconnected"}
			return res, func(w io.Writer) { _, _ = fmt.Fprintf(w, "cluster %q disconnected\n", name) }, err
		}
	}
}

// splitClusterName lets the name come before or after the flags.
func splitClusterName(args []string) (string, []string) {
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		return args[0], args[1:]
	}
	return "", args
}

func runClustersVerb(prog, verb string, needName bool, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), fn clusterVerbFn) int {
	name, rest := splitClusterName(args)
	fs, tokenP, apiURLP, profileP, jsonOutP, outputP, queryP := apiFlagSet(prog, "clusters "+verb, "print the result as JSON to stdout and nothing else", stderr)
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, rest, apiFlagPtrs{tokenP, apiURLP, profileP, jsonOutP, outputP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if needName {
		if name == "" && fs.NArg() > 0 {
			name = fs.Arg(0)
		}
		if name == "" {
			return reportError(stdout, stderr, jsonOut, newValidationError("a cluster name is required"))
		}
	}
	if fn == nil {
		fn = clusterVerbFor(verb)
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	data, human, err := fn(context.Background(), client, name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("clusters %s: %w", verb, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, data, func() { human(stdout) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func runClustersConnect(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	name, rest := splitClusterName(args)
	fs, tokenP, apiURLP, profileP, jsonOutP, outputP, queryP := apiFlagSet(prog, "clusters connect", "print the cluster as JSON to stdout and nothing else", stderr)
	var kubeconfig, ctxName, server, tokenFile, caFile string
	var allowAdmin, local, eks bool
	var region, eksCluster, awsKeyID, awsSecretFile, awsSessionFile string
	var gke bool
	var gcpKeyFile string
	var aks, agentMode, clusterRead, writes bool
	var namespaces, cpAddr string
	var azureTenant, azureClientID, azureSecretFile string
	fs.StringVar(&kubeconfig, "kubeconfig", "", "kubeconfig file to read, or - for stdin; sent once, never stored locally")
	fs.StringVar(&ctxName, "context", "", "kubeconfig context to use (default: the current one)")
	fs.StringVar(&server, "server", "", "API server URL, for a service-account token instead of a kubeconfig")
	fs.StringVar(&tokenFile, "token-file", "", "file holding the service-account token, or - for stdin")
	fs.StringVar(&caFile, "ca-file", "", "file holding the cluster CA certificate (PEM)")
	fs.BoolVar(&allowAdmin, "allow-cluster-admin", false, "accept a cluster-admin credential; also needs the server setting k8s.allow_cluster_admin")
	fs.BoolVar(&local, "local", false, "mark this cluster local: its loopback or private API server is allowed for this row only")
	fs.BoolVar(&eks, "eks", false, "connect an Amazon EKS cluster; needs --region, --eks-cluster, --server, --ca-file, --aws-key-id and --aws-secret-file")
	fs.StringVar(&region, "region", "", "AWS region of the EKS cluster")
	fs.StringVar(&eksCluster, "eks-cluster", "", "EKS cluster name, signed into every token")
	fs.StringVar(&awsKeyID, "aws-key-id", "", "AWS access key id (not secret)")
	fs.StringVar(&awsSecretFile, "aws-secret-file", "", "file holding the AWS secret access key, or - for stdin")
	fs.StringVar(&awsSessionFile, "aws-session-file", "", "file holding an AWS session token, or - for stdin (optional)")
	fs.BoolVar(&gke, "gke", false, "connect a Google GKE cluster; needs --server, --ca-file and --gcp-key-file")
	fs.StringVar(&gcpKeyFile, "gcp-key-file", "", "file holding the Google service account key JSON, or - for stdin")
	fs.BoolVar(&aks, "aks", false, "connect an Azure AKS cluster; needs --server, --ca-file, --azure-tenant, --azure-client-id and --azure-secret-file")
	fs.StringVar(&azureTenant, "azure-tenant", "", "Microsoft Entra tenant id (a GUID or a verified domain)")
	fs.StringVar(&azureClientID, "azure-client-id", "", "service principal application (client) id (not secret)")
	fs.StringVar(&azureSecretFile, "azure-secret-file", "", "file holding the service principal client secret, or - for stdin")
	fs.BoolVar(&agentMode, "agent", false, "reach a cluster behind a firewall through an outbound agent; prints an install manifest to apply with your own kubectl")
	fs.StringVar(&namespaces, "namespace", "", "agent: comma separated target namespaces (default: the server default namespace)")
	fs.BoolVar(&clusterRead, "cluster-read", false, "agent: also allow read-only node, namespace and ingress lists")
	fs.BoolVar(&writes, "writes", false, "agent: let the agent create and change workloads (default: observe only)")
	fs.StringVar(&cpAddr, "control-plane-addr", "", "agent: host:port the agent dials (default: the server advertise address)")
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, rest, apiFlagPtrs{tokenP, apiURLP, profileP, jsonOutP, outputP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if name == "" && fs.NArg() > 0 {
		name = fs.Arg(0)
	}
	if name == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("a cluster name is required"))
	}
	if agentMode {
		req := apiclient.ConnectK8sClusterRequest{Name: name, ClusterRead: clusterRead, Writes: writes, ControlPlaneAddr: cpAddr}
		for _, ns := range strings.Split(namespaces, ",") {
			if ns = strings.TrimSpace(ns); ns != "" {
				req.Namespaces = append(req.Namespaces, ns)
			}
		}
		client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
		res, err := client.ConnectK8sAgentCluster(context.Background(), req)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("connect cluster %q: %w", name, err))
		}
		if err := renderResult(stdout, of.Format, of.Query, res, func() {
			_, _ = fmt.Fprint(stdout, res.Manifest)
			_, _ = fmt.Fprintf(stderr, "Apply the manifest above with your own kubectl before %s. It holds a one-time join token: do not store it.\n", res.JoinTokenExpiresAt.Format("15:04:05 MST"))
		}); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return exitCodeForError(err)
		}
		return exitOK
	}
	if aks {
		return runClustersConnectAKS(prog, name, aksFlags{
			server: server, caFile: caFile, tenant: azureTenant, clientID: azureClientID, secretFile: azureSecretFile,
			kubeconfig: kubeconfig, tokenFile: tokenFile, ctxName: ctxName, allowAdmin: allowAdmin, local: local, eks: eks, gke: gke,
		}, apiFlagVals{tokenFlag, apiURLFlag, profileFlag, jsonOut, of}, stdout, stderr, lookupEnv)
	}
	if gke {
		return runClustersConnectGKE(prog, name, gkeFlags{
			server: server, caFile: caFile, keyFile: gcpKeyFile, kubeconfig: kubeconfig, tokenFile: tokenFile,
			ctxName: ctxName, allowAdmin: allowAdmin, local: local, eks: eks,
		}, apiFlagVals{tokenFlag, apiURLFlag, profileFlag, jsonOut, of}, stdout, stderr, lookupEnv)
	}
	if eks {
		return runClustersConnectEKS(prog, name, eksFlags{
			server: server, caFile: caFile, region: region, cluster: eksCluster, keyID: awsKeyID,
			secretFile: awsSecretFile, sessionFile: awsSessionFile, kubeconfig: kubeconfig, tokenFile: tokenFile,
			allowAdmin: allowAdmin, local: local, ctxName: ctxName,
		}, apiFlagVals{tokenFlag, apiURLFlag, profileFlag, jsonOut, of}, stdout, stderr, lookupEnv)
	}
	if (kubeconfig == "") == (server == "") {
		return reportError(stdout, stderr, jsonOut, newValidationError("pass exactly one of --kubeconfig or --server"))
	}
	if kubeconfig == "-" && tokenFile == "-" {
		return reportError(stdout, stderr, jsonOut, newValidationError("only one input can read stdin"))
	}
	req := apiclient.ConnectK8sClusterRequest{Name: name, Context: ctxName, Server: server, AllowClusterAdmin: allowAdmin}
	if local {
		req.Kind = "local"
	}
	var err error
	if kubeconfig != "" {
		req.Kubeconfig, err = readSecretFileOrStdin(kubeconfig)
	} else {
		if tokenFile == "" {
			return reportError(stdout, stderr, jsonOut, newValidationError("--server needs --token-file"))
		}
		if req.Token, err = readSecretFileOrStdin(tokenFile); err == nil {
			req.Token = strings.TrimSpace(req.Token)
		}
		if err == nil && caFile != "" {
			var b []byte
			b, err = os.ReadFile(caFile) //nolint:gosec // operator-supplied path, reading it is the command's job
			req.CA = string(b)
		}
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, newValidationError("%v", err))
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.ConnectK8sCluster(context.Background(), req)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("connect cluster %q: %w", name, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() {
		printClustersTable(stdout, []apiclient.K8sClusterResource{res})
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func printClustersTable(out io.Writer, rows []apiclient.K8sClusterResource) {
	if len(rows) == 0 {
		_, _ = fmt.Fprintln(out, "no clusters")
		return
	}
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "NAME\tKIND\tSERVER\tAUTH\tLAST CHECK")
	for _, c := range rows {
		check := c.LastCheckClass
		if check == "" {
			check = "never"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", c.Name, kindLabel(c.Kind), c.Server, c.AuthMode, check)
	}
	_ = tw.Flush()
}

func printClusterHealth(out io.Writer, h apiclient.K8sHealth) {
	_, _ = fmt.Fprintf(out, "version=%s nodes=%d ready=%d/%d healthy=%t\n", h.ServerVersion, h.NodeCount, h.NodesReady, h.NodeCount, h.Healthy)
}

func printClusterNodes(out io.Writer, rows []apiclient.K8sNodeRow) {
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "NAME\tREADY\tROLES\tKUBELET")
	for _, n := range rows {
		_, _ = fmt.Fprintf(tw, "%s\t%t\t%s\t%s\n", n.Name, n.Ready, strings.Join(n.Roles, ","), n.Kubelet)
	}
	_ = tw.Flush()
}

func printClusterNamespaces(out io.Writer, rows []apiclient.K8sNamespaceRow) {
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "NAME\tPHASE")
	for _, n := range rows {
		_, _ = fmt.Fprintf(tw, "%s\t%s\n", n.Name, n.Phase)
	}
	_ = tw.Flush()
}

func kindLabel(k string) string {
	if k == "" {
		return "remote"
	}
	return k
}
