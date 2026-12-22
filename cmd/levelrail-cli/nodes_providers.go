package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
	"golang.org/x/term"
)

// Dispatches list/set-credential; the two-level verb shape matches iam policies.
func runNodesProviders(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, nodesProvidersUsage(prog))
		return exitUsage
	}

	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, nodesProvidersUsage(prog))
		return exitOK
	case "list":
		return runNodesProvidersList(prog, args[1:], stdout, stderr, lookupEnv)
	case "set-credential":
		return runNodesProvidersSetCredential(prog, args[1:], stdout, stderr, lookupEnv, false)
	case "connect":
		return runNodesProvidersSetCredential(prog, args[1:], stdout, stderr, lookupEnv, true)
	case "regions":
		return runNodesProvidersCatalog(prog, args[1:], stdout, stderr, lookupEnv, false)
	case "sizes":
		return runNodesProvidersCatalog(prog, args[1:], stdout, stderr, lookupEnv, true)
	case "servers":
		return runNodesProvidersServers(prog, args[1:], stdout, stderr, lookupEnv)
	case "test":
		return runNodesProvidersTest(prog, args[1:], stdout, stderr, lookupEnv)
	case "capabilities":
		return runNodesProvidersCapabilities(prog, args[1:], stdout, stderr, lookupEnv)
	case "modes":
		return runNodesProvidersModes(prog, args[1:], stdout, stderr, lookupEnv)
	case "hub":
		return runNodesProvidersHub(prog, args[1:], stdout, stderr, lookupEnv)
	case "readiness":
		return runNodesProvidersReadiness(prog, args[1:], stdout, stderr, lookupEnv)
	case "prepare":
		return runNodesProvidersPrepare(prog, args[1:], stdout, stderr, lookupEnv)
	case "disconnect":
		return runNodesProvidersDisconnect(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown nodes providers subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, nodesProvidersUsage(prog))
		return exitUsage
	}
}

func nodesProvidersUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s nodes providers list [flags]                                          list known cloud providers and whether each has a stored credential
  %[1]s nodes providers connect --provider NAME [--method METHOD] [flags]   connect a provider (tests it first unless --verify=false)
  %[1]s nodes providers regions --provider NAME [flags]                       list the provider's regions
  %[1]s nodes providers sizes --provider NAME [--region ID] [flags]           list the provider's sizes (oracle Flex sizes are ids like VM.Standard.A1.Flex:1:6)
  %[1]s nodes providers servers --provider NAME [--region ID] [--refresh] [flags]   list machines already in the account (for nodes import)
  %[1]s nodes providers test --provider NAME [flags]                          run a read-only connection test against the stored credential
  %[1]s nodes providers capabilities --provider NAME [--refresh] [flags]      show which permissions the stored token has (granted, missing, unknown)
  %[1]s nodes providers modes NAME [flags]                                    list a provider plugin's credential modes, fields and docs links
  %[1]s nodes providers hub --provider NAME [flags]                           one summary: plugin, credential state, servers, spend and recent activity
  %[1]s nodes providers readiness ID [--region ID] [flags]                    list what a provider plugin account still lacks before servers can be created
  %[1]s nodes providers prepare ID --check CHECK... [--region ID] [--yes]     create the missing free resources for those checks
  %[1]s nodes providers disconnect --provider NAME [--force] [flags]          remove the stored credential
  %[1]s nodes providers set-credential --provider NAME --provider-token TOKEN [flags]   store (or replace) a provider's API token without testing

NAME must be "hetzner", "digitalocean", "vultr", "linode", "hostinger", "aws", "azure", "gcp", "oracle" or "custom".
METHOD is api_token, access_key, assume_role, ambient, service_account_json,
workload_identity_federation or manual; omit it to infer one.

Run "%[1]s nodes providers <subcommand> -h" for a subcommand's own flags.
`, prog)
}

func runNodesProvidersList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes providers list", "print providers as a JSON array to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, nodesProvidersListUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	providers, err := client.ListNodeProviders(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list node providers: %w", err))
	}

	if err := renderResult(stdout, of.Format, of.Query, providers, func() { printNodeProvidersTable(stdout, providers) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func nodesProvidersListUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s nodes providers list [flags]

Lists every known cloud provider (hetzner, digitalocean, vultr, linode, hostinger, aws, azure, gcp, oracle), each
installed provider plugin and each installable listing from operator configured sources, with its source
(builtin, plugin or installable), whether it is installed, and whether a credential is currently stored for it.

Flags:
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print providers as a JSON array to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

func printNodeProvidersTable(out io.Writer, providers []nodeProviderResource) {
	if len(providers) == 0 {
		_, _ = fmt.Fprintln(out, "no providers")
		return
	}
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "PROVIDER\tSOURCE\tINSTALLED\tSTATUS\tMETHOD\tMETHODS\tCONNECTED BY\tLAST TESTED")
	for _, p := range providers {
		status := p.Status
		if status == "" {
			status = fmt.Sprintf("has_token=%t", p.HasToken)
		}
		tested := "never"
		if p.LastTestedAt != nil {
			tested = p.LastTestedAt.Format("2006-01-02 15:04")
		}
		source := p.Source
		if source == "" {
			source = "builtin"
		}
		installed := "yes"
		if p.Source != "" && !p.Installed {
			installed = "no"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", p.Provider, source, installed, status, p.Method, strings.Join(p.Methods, ","), p.ConnectedBy, tested)
	}
	_ = tw.Flush()
}

func runNodesProvidersSetCredential(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), verifyDefault bool) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes providers connect", "print the updated provider as JSON to stdout and nothing else", stderr)
	var provider, providerToken, secretAccessKey, sessionToken, region, roleARN string
	var useAmbient bool
	var oraclePEM string
	var method, label, location, notes string
	var modeFlag, fieldFile string
	fs.StringVar(&modeFlag, "mode", "", "provider plugins: the credential mode id (default: the recommended or only mode), see nodes providers modes")
	fs.StringVar(&fieldFile, "field-file", "", "provider plugins: a JSON object of the mode's field values, or - for stdin; missing required fields are prompted without echo, never taken from flags")
	verify := verifyDefault
	fs.StringVar(&method, "method", "", "connection method: api_token, access_key, assume_role, ambient, service_account_json, workload_identity_federation or manual (default: inferred)")
	fs.StringVar(&label, "label", "", "custom only: a name for the data center (required for custom)")
	fs.StringVar(&location, "location", "", "custom only: a location label")
	fs.StringVar(&notes, "notes", "", "custom only: free-form notes")
	fs.BoolVar(&verify, "verify", verifyDefault, "run a read-only connection test first and store nothing when it fails")
	fs.StringVar(&provider, "provider", "", "hetzner, digitalocean, vultr, linode, hostinger, aws, azure, gcp, oracle or custom (required)")
	fs.StringVar(&providerToken, "provider-token", "", "the provider's credential (an API token for hetzner/digitalocean/vultr/linode/hostinger, the AWS access key id for aws, a single-line JSON object for azure, a service account JSON key for gcp); prefer piping it on stdin or the interactive prompt instead, a flag value is visible in shell history and the process list")
	fs.StringVar(&secretAccessKey, "secret-access-key", "", "aws only: the secret access key matching --provider-token's access key id (required unless --use-ambient-credentials); prefer piping it on stdin or the interactive prompt instead, a flag value is visible in shell history and the process list")
	fs.StringVar(&sessionToken, "session-token", "", "aws only: a session token, for temporary credentials (optional)")
	fs.StringVar(&region, "region", "", "aws only: the region these credentials default to when a provision doesn't pick one explicitly (optional, default us-east-1)")
	fs.StringVar(&roleARN, "role-arn", "", "aws only: an IAM role ARN to assume via STS before use, so the stored key only needs sts:AssumeRole on this role rather than direct EC2 permissions (optional)")
	fs.BoolVar(&useAmbient, "use-ambient-credentials", false, "aws only: use this control plane's own AWS identity (env vars, shared config, or an EC2 instance profile) instead of a stored access key/secret")
	var tenancyOCID, userOCID, fingerprint, keyFile, compartmentOCID, subnetOCID string
	fs.StringVar(&tenancyOCID, "tenancy-ocid", "", "oracle only: the tenancy OCID")
	fs.StringVar(&userOCID, "user-ocid", "", "oracle only: the OCID of the user that owns the API key")
	fs.StringVar(&fingerprint, "fingerprint", "", "oracle only: the API key fingerprint shown by Oracle")
	fs.StringVar(&keyFile, "key-file", "", "oracle only: path to the PEM private key, or - to read it from stdin; the key is never accepted as a flag value")
	fs.StringVar(&compartmentOCID, "compartment-ocid", "", "oracle only: the compartment new servers are created in")
	fs.StringVar(&subnetOCID, "subnet-ocid", "", "oracle only: an existing subnet to reuse (optional)")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, nodesProvidersSetCredentialUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if provider == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--provider is required"))
	}
	if modeFlag != "" || fieldFile != "" || !builtinProviderNames[provider] {
		client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
		return connectPluginProvider(client, pluginConnectArgs{provider: provider, mode: modeFlag, fieldFile: fieldFile, label: label, location: location, notes: notes, verify: verify}, stdout, stderr, jsonOut, of)
	}
	if method == "ambient" {
		useAmbient = true
	}
	switch {
	case provider == "custom":
		if label == "" {
			return reportError(stdout, stderr, jsonOut, newValidationError("--label is required for custom: a name for this data center"))
		}
	case provider == "oracle":
		if tenancyOCID == "" || userOCID == "" || fingerprint == "" || compartmentOCID == "" || region == "" {
			return reportError(stdout, stderr, jsonOut, newValidationError("--tenancy-ocid, --user-ocid, --fingerprint, --compartment-ocid and --region are required for oracle"))
		}
		pem, err := readOraclePrivateKey(keyFile, os.Stdin)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		oraclePEM = pem
	case provider == "aws" && useAmbient:
		// Nothing further to collect: the control plane resolves its own
		// ambient AWS identity, optionally narrowed by --role-arn.
	case provider == "aws":
		if providerToken == "" {
			read, err := readNodeProviderToken(stderr)
			if err != nil {
				return reportError(stdout, stderr, jsonOut, err)
			}
			providerToken = read
		}
		if secretAccessKey == "" {
			read, err := readNodeProviderSecret(stderr)
			if err != nil {
				return reportError(stdout, stderr, jsonOut, err)
			}
			secretAccessKey = read
		}
		if providerToken == "" || secretAccessKey == "" {
			return reportError(stdout, stderr, jsonOut, newValidationError("--provider-token (access key id) and --secret-access-key are required for aws, or pass --use-ambient-credentials"))
		}
	default:
		if providerToken == "" {
			read, err := readNodeProviderToken(stderr)
			if err != nil {
				return reportError(stdout, stderr, jsonOut, err)
			}
			providerToken = read
		}
		if providerToken == "" {
			return reportError(stdout, stderr, jsonOut, newValidationError("a provider token is required: pass --provider-token, pipe it on stdin, or run interactively"))
		}
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	req := setNodeProviderCredentialRequest{
		Provider: provider, Token: providerToken, Method: method, Verify: verify && provider != "custom",
		Label: label, Location: location, Notes: notes,
	}
	if provider == "aws" {
		req.SecretAccessKey, req.SessionToken, req.Region, req.RoleARN, req.UseAmbientCredentials = secretAccessKey, sessionToken, region, roleARN, useAmbient
	}
	if provider == "oracle" {
		req.Region, req.TenancyOCID, req.UserOCID, req.Fingerprint = region, tenancyOCID, userOCID, fingerprint
		req.PrivateKeyPEM, req.CompartmentOCID, req.SubnetOCID = oraclePEM, compartmentOCID, subnetOCID
		if req.Method == "" {
			req.Method = "api_key"
		}
	}
	updated, err := client.SetNodeProviderCredential(context.Background(), req)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("set credential for provider %q: %w", provider, err))
	}

	if err := renderResult(stdout, of.Format, of.Query, updated, func() {
		_, _ = fmt.Fprintf(stdout, "provider %q connected\n", updated.Provider)
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func nodesProvidersSetCredentialUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s nodes providers set-credential --provider NAME [--provider-token TOKEN] [flags]
  echo "$TOKEN" | %[1]s nodes providers set-credential --provider NAME

Stores (or replaces) a cloud provider's credential, encrypted the same way
every other integration credential in this platform is. It is never
echoed back.

For hetzner, digitalocean, vultr, linode and hostinger, --provider-token alone is the provider's
single bearer API token. AWS has no such single token: --provider-token
there is the access key id, paired with --secret-access-key (or pass
--use-ambient-credentials to use this control plane's own AWS identity
instead of a stored key, optionally narrowed with --role-arn either way).
For azure it is a single-line JSON object with tenant_id, client_id,
client_secret, subscription_id and resource_group (an Azure AD service
principal with Contributor access on that resource group); see docs for
an optional workload-identity-federation mode. For gcp it is a service
account JSON key's raw content, minified to one line; its project_id
field is used directly, no separate project flag exists.

--provider-token and --secret-access-key are both accepted for
scripting but their values end up in shell history and the process
list while the command runs. Prefer piping them on stdin (a
non-terminal stdin is read one line at a time, trimmed: the access key
id first if --provider-token was omitted, then the secret access key
if --secret-access-key was omitted), or omit them and run
interactively: a terminal stdin gets a no-echo prompt for each one in
turn instead.

Flags:
  --provider string             hetzner, digitalocean, vultr, linode, hostinger, aws, azure, gcp or oracle (required)
  --tenancy-ocid, --user-ocid, --fingerprint, --compartment-ocid string   oracle only: the API key identity and the compartment for new servers
  --key-file string             oracle only: PEM private key path, or - for stdin; never a flag value
  --subnet-ocid string          oracle only: reuse this subnet (optional)
  --provider-token string        the provider's credential, or the AWS access key id, see above
  --secret-access-key string    aws only: the secret access key (required unless --use-ambient-credentials); stdin/prompt fallback like --provider-token
  --session-token string        aws only: a session token, for temporary credentials (optional)
  --region string                aws default region (optional), oracle home or target region (required)
  REGION_PLACEHOLDER for these credentials (optional, default us-east-1)
  --role-arn string              aws only: an IAM role ARN to assume via STS before use (optional)
  --use-ambient-credentials      aws only: use this control plane's own AWS identity instead of a stored key
  --mode string                  provider plugins: the credential mode id (default: the recommended or only mode), see nodes providers modes
  --field-file string            provider plugins: JSON object of the mode's field values, or - for stdin; missing required fields are prompted without echo
  --method string                connection method: api_token, access_key, assume_role, ambient, service_account_json, workload_identity_federation or manual (default: inferred)
  --label string                 custom only: a name for the data center (required for custom)
  --location string              custom only: a location label
  --notes string                 custom only: free-form notes
  --verify                       run a read-only connection test first and store nothing when it fails (connect defaults to true, set-credential to false)
  --api-url string              control plane base URL (default: %[2]s env var, then %[3]s)
  --profile string              named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                           print the updated provider as JSON to stdout, nothing else
  --output string                 output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string                  JMESPath expression to filter the result before printing
  -h, --help                      show this help
`, prog, apiURLEnvHelp, defaultAPIURL)
}

// readNodeProviderToken and readNodeProviderSecret are seams for tests;
// production callers get defaultReadNodeProviderToken/Secret.
var (
	readNodeProviderToken  = defaultReadNodeProviderToken
	readNodeProviderSecret = defaultReadNodeProviderSecret
)

// Shared so piped stdin can carry two lines without the second read losing buffered bytes.
var nodeProviderStdinReader = bufio.NewReader(os.Stdin)

// Reads a piped token from stdin, or prompts without echo on a terminal, so it never shows in output.
func defaultReadNodeProviderToken(stderr io.Writer) (string, error) {
	return readNodeProviderProtectedValue(stderr, "Provider token: ", "provider token")
}

// Protected input, so the secret never has to be passed as a flag visible in shell history.
func defaultReadNodeProviderSecret(stderr io.Writer) (string, error) {
	return readNodeProviderProtectedValue(stderr, "Secret access key: ", "secret access key")
}

func readNodeProviderProtectedValue(stderr io.Writer, prompt, label string) (string, error) {
	fd := int(os.Stdin.Fd()) //nolint:gosec // a file descriptor always fits in int
	if !term.IsTerminal(fd) {
		line, err := nodeProviderStdinReader.ReadString('\n')
		if err != nil && line == "" {
			return "", newValidationError("read %s from stdin: %v", label, err)
		}
		return strings.TrimSpace(line), nil
	}
	_, _ = fmt.Fprint(stderr, prompt)
	b, err := term.ReadPassword(fd)
	_, _ = fmt.Fprintln(stderr)
	if err != nil {
		return "", newValidationError("read %s: %v", label, err)
	}
	return strings.TrimSpace(string(b)), nil
}

func runNodesProvidersTest(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes providers test", "print the test result as JSON to stdout and nothing else", stderr)
	var provider string
	fs.StringVar(&provider, "provider", "", "provider to test (required)")
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if provider == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--provider is required"))
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.TestNodeProvider(context.Background(), provider)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("test provider %q: %w", provider, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() {
		_, _ = fmt.Fprintln(stdout, res.Message)
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	if !res.OK {
		return exitAPIError
	}
	return exitOK
}

func runNodesProvidersDisconnect(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes providers disconnect", "print the result as JSON to stdout and nothing else", stderr)
	var provider string
	fs.StringVar(&provider, "provider", "", "provider to disconnect (required)")
	force := fs.Bool("force", false, "disconnect even when backup targets still use this provider's key")
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if provider == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--provider is required"))
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	disconnect := client.DisconnectNodeProvider
	if *force {
		disconnect = client.ForceDisconnectNodeProvider
	}
	if err := disconnect(context.Background(), provider); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("disconnect provider %q: %w", provider, err))
	}
	result := map[string]string{"provider": provider, "status": "disconnected"}
	if err := renderResult(stdout, of.Format, of.Query, result, func() {
		_, _ = fmt.Fprintf(stdout, "provider %q disconnected\n", provider)
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func runNodesProvidersCapabilities(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes providers capabilities", "print the capabilities as JSON to stdout and nothing else", stderr)
	var provider string
	var refresh bool
	fs.StringVar(&provider, "provider", "", "provider to check (required)")
	fs.BoolVar(&refresh, "refresh", false, "run a new read-only check instead of using the cached result")
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if provider == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--provider is required"))
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.GetNodeProviderCapabilities(context.Background(), provider, refresh)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("provider %q capabilities: %w", provider, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() { printProviderCapabilities(stdout, res) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

// printProviderCapabilities groups by state so the scopes to add come first.
func printProviderCapabilities(out io.Writer, res apiclient.ProviderCapabilities) {
	_, _ = fmt.Fprintf(out, "%s permissions, checked %s\n", res.Provider, res.CheckedAt.Format("2006-01-02 15:04"))
	if res.LiveCheckError != "" {
		_, _ = fmt.Fprintf(out, "note: %s\n", res.LiveCheckError)
	}
	tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "STATE\tCAPABILITY\tSCOPE\tUSED BY")
	for _, state := range []string{"missing", "unknown", "granted"} {
		for _, c := range res.Capabilities {
			if c.State != state {
				continue
			}
			scope := c.Needs
			if state == "missing" && scope != "" {
				scope = "add " + scope
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", c.State, c.ID, scope, strings.Join(c.UsedBy, ", "))
		}
	}
	_ = tw.Flush()
}
