package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"
)

// runRegistryCredentialsList implements "registry-credentials list": GET
// /api/v1/registry-credentials.
func runRegistryCredentialsList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "registry-credentials list", "print registry credentials as a JSON array to stdout and nothing else", stderr)
	q := fs.String("q", "", "only credentials whose name, host or username contains this text")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, registryCredentialsListUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	creds, err := client.ListRegistryCredentials(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list registry credentials: %w", err))
	}

	creds = filterItems(creds, *q != "", func(c registryCredentialResource) bool {
		return matchesText(*q, c.Name, c.RegistryHost, c.Username)
	})

	return renderOrFail(stdout, stderr, of, creds, func() { printRegistryCredentialsTable(stdout, creds) })
}

func printRegistryCredentialsTable(out io.Writer, creds []registryCredentialResource) {
	if len(creds) == 0 {
		_, _ = fmt.Fprintln(out, "no registry credentials")
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tNAME\tREGISTRY HOST\tUSERNAME\tCREATED\tEXPIRES")
	for _, c := range creds {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", c.ID, c.Name, c.RegistryHost, c.Username, c.CreatedAt, registryExpiry(c))
	}
	_ = tw.Flush()
	for _, c := range creds {
		if c.LastRefreshError != "" {
			_, _ = fmt.Fprintf(out, "%s: refresh failed: %s\n", c.Name, c.LastRefreshError)
		}
	}
}

// registryExpiry is the EXPIRES cell, marked when the server says the credential is expired or close to it.
func registryExpiry(c registryCredentialResource) string {
	if c.ExpiresAt == nil {
		return "-"
	}
	day := c.ExpiresAt.UTC().Format("2006-01-02")
	switch c.ExpiryStatus {
	case "expired":
		return day + " (EXPIRED)"
	case "expiring_soon":
		return day + " (expiring soon)"
	}
	return day
}

func registryCredentialsListUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s registry-credentials list [flags]

Lists every connected registry credential. Passwords are never included.

Flags:
  --q string               only credentials whose name, host or username contains this text
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print registry credentials as a JSON array to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
