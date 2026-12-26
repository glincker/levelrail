package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	envAdminPassword = "APP_ADMIN_PASSWORD" //nolint:gosec // env var name, not a credential
	envSetupToken    = "APP_SETUP_TOKEN"    //nolint:gosec // env var name, not a credential

	envSetupProbeTimeout     = "APP_SETUP_PROBE_TIMEOUT"
	defaultSetupProbeTimeout = 5 * time.Second
)

// runSetupAdmin creates the first admin through POST /auth/register using the
// token the host prints with "setup-token". Secrets come from env or a
// prompt, never from flag values.
func runSetupAdmin(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs := flag.NewFlagSet(prog+" setup admin", flag.ContinueOnError)
	fs.SetOutput(stderr)
	username := fs.String("username", "admin", "username for the first admin")
	apiURL := fs.String("api-url", "", "control plane base URL (default: "+apiURLEnvHelp+" env var, then "+defaultAPIURL+")")
	profile := fs.String("profile", "", "credentials profile (overrides "+envProfile+")")
	skipCheck := fs.Bool("skip-setup-check", false, "go on without asking when an older server cannot say whether it still needs an admin")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s setup admin [--username U] [--api-url URL] [--profile NAME] [--skip-setup-check]\n\nCreates the first admin on a fresh server. Run \"setup-token\" on the host to get the token, then set %s and %s (or answer the prompts).\n\nFlags:\n", prog, envSetupToken, envAdminPassword)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return exitUsage
	}
	*apiURL = preferLocalServer(*apiURL, prog, resolveProfile(*profile, lookupEnv), lookupEnv, stderr)
	base := resolveAPIURL(*apiURL, lookupEnv, prog, resolveProfile(*profile, lookupEnv))
	if err := apiclient.CheckCleartextHTTP(base, false, lookupEnv); err != nil {
		return reportError(stdout, stderr, false, newValidationError("%s", err.Error()))
	}
	client, err := newAuthSessionClient(base)
	if err != nil {
		return reportError(stdout, stderr, false, err)
	}
	// Before any prompt, so nobody types a secret for a server that cannot take it.
	if err := checkNeedsSetup(client, prog, base, *skipCheck, stderr, lookupEnv); err != nil {
		return reportError(stdout, stderr, false, err)
	}
	if stdinIsTerminal() {
		_, _ = fmt.Fprintf(stderr, "Creating the first admin at %s\n", base)
	}
	token := firstEnv(lookupEnv, envSetupToken)
	password := firstEnv(lookupEnv, envAdminPassword)
	if token == "" || password == "" {
		if !stdinIsTerminal() {
			return reportError(stdout, stderr, false, newValidationError("set %s and %s, or run in a terminal to be prompted", envSetupToken, envAdminPassword))
		}
		var err error
		if token == "" {
			if token, err = promptSecret(stderr, "Setup token (from \"setup-token\" on the server): "); err != nil {
				return reportError(stdout, stderr, false, err)
			}
		}
		if password == "" {
			if password, err = promptSecret(stderr, "New admin password: "); err != nil {
				return reportError(stdout, stderr, false, err)
			}
		}
	}
	body := map[string]string{"username": *username, "password": password, "setup_token": token}
	if err := client.do(context.Background(), "POST", "/api/v1/auth/register", body, nil); err != nil {
		if setupTokenRefused(err) {
			// Not wrapped: the generic 403 guidance is about token abilities.
			return reportError(stdout, stderr, false, newValidationError("the server refused the setup token. next: run \"setup-token\" on the server for a fresh one, old ones expire"))
		}
		return reportError(stdout, stderr, false, fmt.Errorf("create first admin (it is refused once an admin exists): %w", err))
	}
	_, _ = fmt.Fprintf(stdout, "admin %q created at %s; sign in with: %s login --api-url %s --device\n", *username, base, prog, base)
	return exitOK
}

// checkNeedsSetup goes on only when the server says it needs an admin. An older
// server without the endpoint needs skipCheck or a yes at the terminal.
func checkNeedsSetup(client *authSessionClient, prog, base string, skipCheck bool, stderr io.Writer, lookupEnv func(string) (string, bool)) error {
	timeout, err := time.ParseDuration(firstEnv(lookupEnv, envSetupProbeTimeout))
	if err != nil || timeout <= 0 {
		timeout = defaultSetupProbeTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var status struct {
		NeedsSetup *bool `json:"needs_setup"`
	}
	err = client.do(ctx, http.MethodGet, "/api/v1/auth/setup-status", nil, &status)
	var apiErr *apiError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
		return confirmAction(stdinSource, stderr, base+" cannot say whether it needs an admin (an older server, or not this product). Send the setup token and password there", skipCheck, "--skip-setup-check")
	}
	if err != nil {
		return fmt.Errorf("check that %s needs an admin: %w", base, err)
	}
	if status.NeedsSetup == nil {
		return newValidationError("%s did not say whether it needs an admin. next: check --api-url", base)
	}
	if !*status.NeedsSetup {
		return newValidationError("this server already has an admin. next: %s login --api-url %s --device, or run \"recover-admin\" on the server", prog, base)
	}
	return nil
}

func setupTokenRefused(err error) bool {
	var apiErr *apiError
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusForbidden &&
		apiErr.Firewall == nil && strings.Contains(apiErr.Message, "setup token")
}

func firstEnv(lookupEnv func(string) (string, bool), key string) string {
	v, _ := lookupEnv(key)
	return v
}

func promptSecret(stderr io.Writer, label string) (string, error) {
	_, _ = fmt.Fprint(stderr, label)
	b, err := term.ReadPassword(int(os.Stdin.Fd()))
	_, _ = fmt.Fprintln(stderr)
	if err != nil || len(b) == 0 {
		return "", newValidationError("a value is required")
	}
	return string(b), nil
}
