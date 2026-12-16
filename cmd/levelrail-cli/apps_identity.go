package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

func appsIdentityUsage(prog string) string {
	// ref: a7573f84ef9b
	// ref: 85f0c3b21e9d
	return fmt.Sprintf(`Usage:
  %[1]s apps identity <app-name> [show] [flags]
  %[1]s apps identity <app-name> enable --audience AUD[,AUD] [--ttl SECONDS] [flags]
  %[1]s apps identity <app-name> disable [flags]

A running app with identity on finds a signed token per audience as files in
a read only directory, so it can reach a cloud provider or Vault with no stored
secret. "show" prints the issuer, the subject and trust setups for AWS, GCP,
Azure and Vault. Redeploy the app after the first enable to mount the files.

Flags:
  --audience string       comma separated token audiences (the cloud side expects these)
  --ttl int               token lifetime in seconds (default: the identity.token_ttl setting)
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string        control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string        named credentials profile to read
  --json                  print the result as JSON to stdout, nothing else
  -h, --help              show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

// runAppsIdentity implements "apps identity".
func runAppsIdentity(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := "apps identity"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	var audience string
	var ttl int
	fs.StringVar(&audience, "audience", "", "comma separated token audiences")
	fs.IntVar(&ttl, "ttl", 0, "token lifetime in seconds")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsIdentityUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest := fs.Args()
	if len(rest) < 1 || len(rest) > 2 {
		fs.Usage()
		return exitUsage
	}
	name, verb := rest[0], "show"
	if len(rest) == 2 {
		verb = rest[1]
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	var res apiclient.AppWorkloadIdentity
	var err error
	switch verb {
	case "show":
		res, err = client.GetAppWorkloadIdentity(ctx, name)
	case "disable":
		off := false
		res, err = client.SetAppWorkloadIdentity(ctx, name, apiclient.AppWorkloadIdentityUpdate{Enabled: &off})
	case "enable":
		on := true
		u := apiclient.AppWorkloadIdentityUpdate{Enabled: &on}
		if strings.TrimSpace(audience) != "" {
			auds := strings.Split(audience, ",")
			u.Audiences = &auds
		}
		if ttl > 0 {
			u.TTLSeconds = &ttl
		}
		res, err = client.SetAppWorkloadIdentity(ctx, name, u)
	default:
		return reportError(stdout, stderr, jsonOut, newValidationError("%s: unknown action %q, use show, enable or disable", label, verb))
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s %q: %w", label, name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() { printWorkloadIdentity(stdout, res) })
}

func printWorkloadIdentity(w io.Writer, res apiclient.AppWorkloadIdentity) {
	state := "off"
	if res.Enabled {
		state = "on"
	}
	_, _ = fmt.Fprintf(w, "app %q identity: %s\n  subject    %s\n", res.App, state, res.Subject)
	if len(res.Audiences) > 0 {
		_, _ = fmt.Fprintf(w, "  audiences  %s\n", strings.Join(res.Audiences, ", "))
	}
	if !res.Configured {
		_, _ = fmt.Fprintln(w, "  no reachable issuer URL: set the dashboard URL or APP_OIDC_ISSUER_URL")
		return
	}
	_, _ = fmt.Fprintf(w, "  issuer     %s\n  jwks       %s\n  files      %s\n", res.IssuerURL, res.JWKSURL, res.MountPath)
	for _, t := range res.Trust {
		_, _ = fmt.Fprintf(w, "\n%s\n%s\n", t.Title, t.Body)
	}
}
