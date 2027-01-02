package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/secretprovider"
)

const secretsProviderJSONUsage = "print the result as JSON to stdout and nothing else"

// runSecretsProvider dispatches add/list/test/remove for external secret providers.
func runSecretsProvider(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, secretsProviderUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, secretsProviderUsage(prog))
		return exitOK
	case "add":
		return runSecretsProviderAdd(prog, args[1:], stdout, stderr, lookupEnv)
	case "list":
		return runSecretsProviderList(prog, args[1:], stdout, stderr, lookupEnv)
	case "test":
		return runSecretsProviderTest(prog, args[1:], stdout, stderr, lookupEnv)
	case "remove":
		return runSecretsProviderRemove(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown secrets provider subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, secretsProviderUsage(prog))
		return exitUsage
	}
}

func secretsProviderUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s secrets provider add NAME --type doppler --project P --environment CONFIG --provider-token-file PATH|-
  %[1]s secrets provider add NAME --type infisical --project WORKSPACE_ID --environment ENV [--path /dir] [--base-url URL] --provider-token-file PATH|-
  %[1]s secrets provider add NAME --type infisical --project WORKSPACE_ID --environment ENV --client-id ID --client-secret-file PATH|-
  %[1]s secrets provider add NAME --type aws_secrets_manager --region REGION --access-key-id ID --secret-access-key-file PATH|- [--session-token-file PATH]
  %[1]s secrets provider add NAME --type aws_parameter_store --region REGION --access-key-id ID --secret-access-key-file PATH|- [--session-token-file PATH]
  %[1]s secrets provider add NAME --type azure_key_vault --project VAULT_NAME --tenant-id ID --client-id ID --client-secret-file PATH|-
  %[1]s secrets provider add NAME --type gcp_secret_manager --project PROJECT_ID --provider-token-file KEY_JSON|-
  %[1]s secrets provider add NAME --type scaleway_secret_manager --project PROJECT_ID --region fr-par [--path /dir] --provider-token-file PATH|-
  %[1]s secrets provider add NAME --type phase --project APP_ID --environment ENV [--path /dir] [--base-url URL] --provider-token-file PATH|-
  %[1]s secrets provider add NAME --type onepassword --base-url CONNECT_URL [--project VAULT] --provider-token-file PATH|-
  %[1]s secrets provider add vault --type vault --address URL --provider-token-file PATH|-
  %[1]s secrets provider list [flags]
  %[1]s secrets provider test NAME [flags]
  %[1]s secrets provider remove NAME [flags]

Connects read-only external secret providers. An app secret whose value is
doppler://NAME/SECRET, infisical://NAME/[dir/]SECRET or
op://NAME/[VAULT/]ITEM/FIELD, awssm://NAME/SECRET-ID, awsps://NAME/PARAMETER or
azkv://NAME/SECRET, gcpsm://NAME/SECRET[/VERSION], scwsm://NAME/[dir/]SECRET or
phase://NAME/[dir/]KEY is read live from the provider when its container is created. For onepassword, --environment is not used and --project is the
default vault. For infisical, --client-id with --client-secret-file stores a machine
identity instead of an access token. Credentials are stored encrypted and never
shown. For Vault, NAME is ignored and the existing vault settings are used.
`, prog)
}

func secretsProviderName(prog string, fs interface{ Arg(int) string }, stderr io.Writer) (string, bool) {
	name := fs.Arg(0)
	if name == "" {
		_, _ = fmt.Fprintf(stderr, "%s: a provider NAME is required\n", prog)
		return "", false
	}
	return name, true
}

func runSecretsProviderAdd(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "secrets provider add", secretsProviderJSONUsage, stderr)
	var typeFlag, projectFlag, envFlag, pathFlag, baseURLFlag, tokenFileFlag, addressFlag, clientIDFlag, clientSecretFileFlag string
	var regionFlag, accessKeyIDFlag, secretKeyFileFlag, sessionTokenFileFlag, tenantIDFlag string
	fs.StringVar(&tenantIDFlag, "tenant-id", "", "Azure tenant ID for --type azure_key_vault (use with --client-id and --client-secret-file)")
	fs.StringVar(&typeFlag, "type", "", "provider type: doppler, infisical, onepassword, aws_secrets_manager, aws_parameter_store, azure_key_vault, gcp_secret_manager, scaleway_secret_manager, phase or vault")
	fs.StringVar(&projectFlag, "project", "", "Doppler project, Infisical workspace ID, default 1Password vault, Azure key vault name, Google or Scaleway project ID, or Phase app ID")
	fs.StringVar(&envFlag, "environment", "", "Doppler config, or Infisical environment slug (not used by onepassword)")
	fs.StringVar(&pathFlag, "path", "", "Infisical, Scaleway or Phase folder path (default /)")
	fs.StringVar(&baseURLFlag, "base-url", "", "self-hosted Infisical or Phase URL, or the 1Password Connect URL (required); private addresses are allowed only here")
	fs.StringVar(&addressFlag, "address", "", "Vault address (--type vault)")
	fs.StringVar(&tokenFileFlag, "provider-token-file", "", "file holding the provider token, or - for stdin; omit to keep the stored token")
	fs.StringVar(&clientIDFlag, "client-id", "", "Infisical machine identity or Azure client ID (use with --client-secret-file)")
	fs.StringVar(&clientSecretFileFlag, "client-secret-file", "", "file holding the Infisical or Azure client secret, or - for stdin")
	fs.StringVar(&regionFlag, "region", "", "AWS or Scaleway region, such as us-east-1 or fr-par")
	fs.StringVar(&accessKeyIDFlag, "access-key-id", "", "AWS access key ID (use with --secret-access-key-file)")
	fs.StringVar(&secretKeyFileFlag, "secret-access-key-file", "", "file holding the AWS secret access key, or - for stdin")
	fs.StringVar(&sessionTokenFileFlag, "session-token-file", "", "file holding an optional AWS session token")
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, secretsProviderUsage(prog)+"\nFlags:\n")
		fs.PrintDefaults()
	}
	args, name := splitLeadingName(args)
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if name == "" {
		name = fs.Arg(0)
	}
	var providerToken string
	if tokenFileFlag != "" {
		v, err := readSecretFileOrStdin(tokenFileFlag)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "%s: read provider token: %v\n", prog, err)
			return exitUsage
		}
		providerToken = strings.TrimSpace(v)
	}
	if clientIDFlag != "" || clientSecretFileFlag != "" || tenantIDFlag != "" {
		var cred string
		var err error
		if typeFlag == "azure_key_vault" || tenantIDFlag != "" {
			cred, err = azureProviderCredential(typeFlag, tenantIDFlag, clientIDFlag, clientSecretFileFlag, tokenFileFlag)
		} else {
			cred, err = infisicalIdentityCredential(typeFlag, clientIDFlag, clientSecretFileFlag, tokenFileFlag)
		}
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "%s: %v\n", prog, err)
			return exitUsage
		}
		providerToken = cred
	}
	if accessKeyIDFlag != "" || secretKeyFileFlag != "" || sessionTokenFileFlag != "" {
		cred, err := awsProviderCredential(typeFlag, accessKeyIDFlag, secretKeyFileFlag, sessionTokenFileFlag, tokenFileFlag)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "%s: %v\n", prog, err)
			return exitUsage
		}
		providerToken = cred
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	if typeFlag == "vault" {
		settings, err := client.SetVault(context.Background(), updateVaultSettingsRequest{Enabled: true, Address: addressFlag, AuthMethod: "token", Credential: providerToken})
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("set vault settings: %w", err))
		}
		return renderOrFail(stdout, stderr, of, settings, func() { printVaultSettings(stdout, settings); printWarnings(stderr, settings.Warnings) })
	}
	if name == "" {
		_, _ = fmt.Fprintf(stderr, "%s: a provider NAME is required\n", prog)
		return exitUsage
	}
	res, err := client.PutSecretProvider(context.Background(), name, apiclient.PutSecretProviderRequest{
		Type: typeFlag, Project: projectFlag, Environment: envFlag, Path: pathFlag, BaseURL: baseURLFlag, Region: regionFlag, Token: providerToken,
	})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("save secret provider: %w", err))
	}
	return renderOrFail(stdout, stderr, of, res, func() {
		printSecretProviders(stdout, []apiclient.SecretProviderResource{res})
		printWarnings(stderr, res.Warnings)
	})
}

// awsProviderCredential joins the key pair into the single stored credential; the parts never reach logs.
func awsProviderCredential(typ, keyID, secretFile, sessionFile, tokenFile string) (string, error) {
	switch {
	case typ != "aws_secrets_manager" && typ != "aws_parameter_store":
		return "", fmt.Errorf("--access-key-id, --secret-access-key-file and --session-token-file apply to the aws provider types only")
	case tokenFile != "":
		return "", fmt.Errorf("use either --provider-token-file or the access key pair, not both")
	case keyID == "" || secretFile == "":
		return "", fmt.Errorf("--access-key-id and --secret-access-key-file must be given together")
	case strings.ContainsAny(keyID, ": \t\r\n"):
		return "", fmt.Errorf("--access-key-id must not contain colons or whitespace")
	}
	secret, err := readSecretFileOrStdin(secretFile)
	if err != nil {
		return "", fmt.Errorf("read secret access key: %w", err)
	}
	cred := keyID + ":" + strings.TrimSpace(secret)
	if sessionFile != "" {
		session, err := readSecretFileOrStdin(sessionFile)
		if err != nil {
			return "", fmt.Errorf("read session token: %w", err)
		}
		cred += ":" + strings.TrimSpace(session)
	}
	return cred, nil
}

// azureProviderCredential joins tenant, client ID and secret into the single stored credential.
func azureProviderCredential(typ, tenantID, clientID, secretFile, tokenFile string) (string, error) {
	switch {
	case typ != "azure_key_vault":
		return "", fmt.Errorf("--tenant-id applies to --type azure_key_vault only")
	case tokenFile != "":
		return "", fmt.Errorf("use either --provider-token-file or the client credentials, not both")
	case tenantID == "" || clientID == "" || secretFile == "":
		return "", fmt.Errorf("--tenant-id, --client-id and --client-secret-file must be given together")
	case strings.ContainsAny(tenantID+clientID, ": \t\r\n"):
		return "", fmt.Errorf("--tenant-id and --client-id must not contain colons or whitespace")
	}
	v, err := readSecretFileOrStdin(secretFile)
	if err != nil {
		return "", fmt.Errorf("read client secret: %w", err)
	}
	secret := strings.TrimSpace(v)
	if secret == "" {
		return "", fmt.Errorf("client secret is empty")
	}
	return tenantID + ":" + clientID + ":" + secret, nil
}

// infisicalIdentityCredential builds the prefixed credential the server stores for universal auth.
func infisicalIdentityCredential(typ, clientID, secretFile, tokenFile string) (string, error) {
	switch {
	case typ != "infisical":
		return "", fmt.Errorf("--client-id and --client-secret-file apply to --type infisical only")
	case tokenFile != "":
		return "", fmt.Errorf("use either --provider-token-file or the client ID and secret pair, not both")
	case clientID == "" || secretFile == "":
		return "", fmt.Errorf("--client-id and --client-secret-file must be given together")
	case strings.ContainsAny(clientID, ": \t\r\n"):
		return "", fmt.Errorf("--client-id must not contain colons or whitespace")
	}
	v, err := readSecretFileOrStdin(secretFile)
	if err != nil {
		return "", fmt.Errorf("read client secret: %w", err)
	}
	secret := strings.TrimSpace(v)
	if secret == "" {
		return "", fmt.Errorf("client secret is empty")
	}
	return secretprovider.IdentityPrefix + clientID + ":" + secret, nil
}

func runSecretsProviderList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "secrets provider list", secretsProviderJSONUsage, stderr)
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	list, err := client.ListSecretProviders(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list secret providers: %w", err))
	}
	vaultSettings, vaultErr := client.GetVault(context.Background())
	return renderOrFail(stdout, stderr, of, list, func() {
		printSecretProviders(stdout, list)
		if vaultErr == nil && vaultSettings.Address != "" {
			_, _ = fmt.Fprintf(stdout, "vault\tvault\t%s\tenabled=%t\thas_credential=%t\n", vaultSettings.Address, vaultSettings.Enabled, vaultSettings.HasCredential)
			printWarnings(stderr, vaultSettings.Warnings)
		}
		for _, p := range list {
			printWarnings(stderr, p.Warnings)
		}
	})
}

func runSecretsProviderTest(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "secrets provider test", secretsProviderJSONUsage, stderr)
	args, name := splitLeadingName(args)
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if name == "" {
		if name, ok = secretsProviderName(prog, fs, stderr); !ok {
			return exitUsage
		}
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.TestSecretProvider(context.Background(), name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("test secret provider: %w", err))
	}
	code := renderOrFail(stdout, stderr, of, res, func() {
		defer printWarnings(stderr, res.Warnings)
		if res.OK {
			_, _ = fmt.Fprintf(stdout, "%s: connection ok\n", name)
			return
		}
		_, _ = fmt.Fprintf(stdout, "%s: connection failed: %s\n", name, res.Reason)
	})
	if code == exitOK && !res.OK {
		return exitCheckFailed
	}
	return code
}

func runSecretsProviderRemove(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "secrets provider remove", secretsProviderJSONUsage, stderr)
	var typeFlag string
	fs.StringVar(&typeFlag, "type", "", "pass vault to disconnect the Vault integration")
	args, name := splitLeadingName(args)
	tokenFlag, apiURLFlag, profileFlag, jsonOut, _, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	if typeFlag == "vault" {
		if _, err := client.DisconnectVault(context.Background()); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("disconnect vault: %w", err))
		}
		_, _ = fmt.Fprintln(stdout, "vault: disconnected")
		return exitOK
	}
	if name == "" {
		if name, ok = secretsProviderName(prog, fs, stderr); !ok {
			return exitUsage
		}
	}
	if err := client.DeleteSecretProvider(context.Background(), name); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("remove secret provider: %w", err))
	}
	_, _ = fmt.Fprintf(stdout, "%s: removed\n", name)
	return exitOK
}

// splitLeadingName lets NAME come before the flags, as in "add prod --type doppler".
func splitLeadingName(args []string) ([]string, string) {
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		return args[1:], args[0]
	}
	return args, ""
}

func printSecretProviders(out io.Writer, list []apiclient.SecretProviderResource) {
	if len(list) == 0 {
		_, _ = fmt.Fprintln(out, "no Doppler or Infisical providers configured")
		return
	}
	for _, p := range list {
		scope := p.Project + "/" + p.Environment
		if p.Path != "" {
			scope += p.Path
		}
		_, _ = fmt.Fprintf(out, "%s\t%s\t%s\thas_token=%t\n", p.Name, p.Type, scope, p.HasToken)
	}
}
