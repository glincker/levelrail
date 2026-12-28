package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

func importK8sClusterUsage(prog string) string {
	// ref: c4cb56298ce2
	return fmt.Sprintf(`Usage: %[1]s import k8s-cluster CLUSTER --namespace NS --deployments a,b [flags]

Read Deployments from a connected cluster (read only, never Secrets) and create
apps from them, the same way "%[1]s import k8s" does from YAML.

Flags:
  --namespace NS           namespace to read (required)
  --deployments LIST       comma separated Deployment names (required)
  --dry-run                print the report, change nothing
  --app-prefix P           prefix every app name
  --project NAME           project for the environment documents
  --force                  apply even when the report holds blockers
  --json                   print the result as JSON
  --api-url, --profile     control plane to use
`, prog)
}

// runImportK8sCluster implements "import k8s-cluster".
func runImportK8sCluster(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var namespace, names, prefix, project, apiURL, profile string
	var dry, force, jsonOut bool
	fs := flag.NewFlagSet(prog+" import k8s-cluster", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, importK8sClusterUsage(prog)) }
	fs.StringVar(&namespace, "namespace", "", "namespace to read")
	fs.StringVar(&names, "deployments", "", "comma separated deployment names")
	fs.BoolVar(&dry, "dry-run", false, "change nothing")
	fs.StringVar(&prefix, "app-prefix", "", "prefix for every app name")
	fs.StringVar(&project, "project", "", "project for environment documents")
	fs.BoolVar(&force, "force", false, "apply even with blockers")
	fs.BoolVar(&jsonOut, "json", false, "print the result as JSON")
	fs.StringVar(&apiURL, "api-url", "", "control plane API base URL")
	fs.StringVar(&profile, "profile", "", "named credentials profile")
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		_, _ = fmt.Fprint(stdout, importK8sClusterUsage(prog))
		if len(args) == 0 {
			return exitUsage
		}
		return exitOK
	}
	if err := fs.Parse(reorderArgsFlagsFirst(fs, args)); err != nil {
		return exitUsage
	}
	var list []string
	for _, n := range strings.Split(names, ",") {
		if n = strings.TrimSpace(n); n != "" {
			list = append(list, n)
		}
	}
	if fs.NArg() != 1 || namespace == "" || len(list) == 0 {
		return reportError(stdout, stderr, jsonOut, newValidationError("import k8s-cluster needs CLUSTER, --namespace and --deployments"))
	}
	client := apiClientFromFlags(prog, apiURL, "", profile, lookupEnv)
	res, err := client.ImportK8sCluster(context.Background(), fs.Arg(0), namespace, list,
		apiclient.K8sImportOptions{DryRun: dry, Force: force, AppPrefix: prefix, Project: project})
	if err != nil && len(res.Findings) == 0 && len(res.Issues) == 0 {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("import k8s-cluster: %w", err))
	}
	if jsonOut {
		_ = writeJSONValue(stdout, res)
	} else {
		printK8sImport(stdout, res)
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: import refused: %d blockers, pass --force after reviewing the report\n", prog, res.Blockers)
		return exitCheckFailed
	}
	return exitOK
}
