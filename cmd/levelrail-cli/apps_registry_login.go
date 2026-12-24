package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"

	"golang.org/x/term"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/registrypin"
)

var registryLoginNameUnsafe = regexp.MustCompile(`[^a-z0-9-]+`)

func appsRegistryLoginUsage(prog string) string {
	// ref: d72e926dfaca
	return fmt.Sprintf(`Usage:
  %[1]s apps registry-login <app> --username USER [--name NAME] [--yes] [flags]
  %[1]s apps registry-login <app> --credential NAME [--yes] [flags]

Fixes a refused image pull in one step: reads the registry from the app's image,
saves a login (or uses a saved one with --credential), attaches it to the app and
redeploys. The password or access token is read from stdin, or asked for without
echo on a terminal. There is no password flag. --yes (or --confirm) applies the plan
without asking, also into a protected environment, and is required when stdin is
not a terminal.
%[2]s`, prog, commonFlagsHelp)
}

type registryLoginPlan struct {
	App        string `json:"app"`
	Image      string `json:"image"`
	Registry   string `json:"registry"`
	OldLogin   string `json:"previous_credential"`
	Credential string `json:"credential"`
	Created    bool   `json:"created"`
	Redeploy   string `json:"redeploy"`
}

func runAppsRegistryLogin(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader) int {
	var username, credential, newName string
	var yes bool
	c, code, ok := parseCLICall(prog, "apps registry-login", appsRegistryLoginUsage(prog), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&username, "username", "", "registry username for a new login")
		fs.StringVar(&credential, "credential", "", "name of a saved login to use instead of adding one")
		fs.StringVar(&newName, "name", "", "name for the new login (default: the registry host)")
		bindConfirmFlag(fs, &yes, "apply the plan without asking, also into a protected environment")
	})
	if !ok {
		return code
	}
	rest := c.fs.Args()
	if len(rest) != 1 {
		return c.invalid("expected one app name")
	}
	if (username == "") == (credential == "") {
		return c.invalid("pass exactly one of --username or --credential")
	}
	ctx := context.Background()
	plan, err := planRegistryLogin(ctx, c.client, rest[0], credential, newName)
	if err != nil {
		return c.fail(err)
	}

	old := plan.OldLogin
	if old == "" {
		old = "none"
	}
	source := "saved login"
	if plan.Created {
		source = "new login for user " + username
	}
	_, _ = fmt.Fprintf(stderr, "app:            %s\nimage:          %s\nregistry:       %s\nregistry login: %s -> %s (%s)\nthen:           redeploy %s\n",
		plan.App, plan.Image, plan.Registry, old, plan.Credential, source, plan.Image)
	if err := confirmAction(stdin, stderr, "Apply this plan", yes, "--yes"); err != nil {
		return c.fail(err)
	}

	var password string
	if plan.Created {
		if password, err = readRegistryPassword(stdin, stderr); err != nil {
			return c.fail(err)
		}
	}
	// The answer above covers what was shown, so a change since then stops here.
	current, err := c.client.GetApp(ctx, plan.App)
	if err != nil {
		return c.fail(fmt.Errorf("re-read app %q: %w", plan.App, err))
	}
	if current.Image != plan.Image || current.RegistryCredential != plan.OldLogin {
		return c.invalid("app %q changed since the plan was shown, nothing was changed: run the command again", plan.App)
	}

	saved := ""
	if plan.Created {
		if _, err := c.client.CreateRegistryCredential(ctx, apiclient.CreateRegistryCredentialRequest{
			Name: plan.Credential, RegistryHost: plan.Registry, Username: username, Password: password,
		}); err != nil {
			// A server message is not trusted to leave the password out.
			return c.fail(errors.New("nothing was changed, saving the login failed: " + strings.ReplaceAll(err.Error(), password, "***")))
		}
		saved = fmt.Sprintf("login %q was saved; ", plan.Credential)
	}
	if _, err := c.client.UpdateAppFields(ctx, plan.App, apiclient.AppFieldsUpdate{RegistryCredential: &plan.Credential}); err != nil {
		return c.fail(fmt.Errorf("%sattaching it to app %q failed: %w", saved, plan.App, err))
	}
	result, err := confirmProtectedEnvironment(yes, stdin, stderr, func(confirm bool) (deployTriggerResult, error) {
		return c.client.DeployAppWith(ctx, plan.App, apiclient.DeployTriggerRequest{Image: plan.Image, Confirm: confirm})
	})
	if err != nil {
		return c.fail(fmt.Errorf("%slogin %q is attached to app %q; the redeploy failed: %w", saved, plan.Credential, plan.App, err))
	}
	plan.Redeploy = "started"
	if result.PendingApproval != nil {
		plan.Redeploy = "pending_approval"
	}
	return c.render(plan, func() {
		if result.PendingApproval != nil {
			_, _ = fmt.Fprintf(stdout, "login %q attached to app %q; the redeploy is waiting for approval\n", plan.Credential, plan.App)
			printDeployApprovalPendingHuman(stderr, prog, *result.PendingApproval)
			return
		}
		_, _ = fmt.Fprintf(stdout, "login %q attached to app %q and redeploy started; check \"%s apps status %s\"\n", plan.Credential, plan.App, prog, plan.App)
	})
}

// planRegistryLogin reads what the fix would change and refuses when a login cannot help.
func planRegistryLogin(ctx context.Context, client *apiclient.Client, name, credential, newName string) (registryLoginPlan, error) {
	app, err := client.GetApp(ctx, name)
	if err != nil {
		return registryLoginPlan{}, fmt.Errorf("load app %q: %w", name, err)
	}
	var apiErr *apiclient.APIError
	switch _, err := client.GetGitSource(ctx, name); {
	case err == nil:
		return registryLoginPlan{}, newValidationError("app %q is built from git, so attaching a pull login does not fix its build", name)
	case !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusNotFound:
		return registryLoginPlan{}, fmt.Errorf("check the git source of app %q: %w", name, err)
	}
	host := registrypin.RegistryHost(app.Image)
	if host == "" {
		return registryLoginPlan{}, newValidationError("app %q has no image with a readable registry host", name)
	}
	logins, err := client.ListRegistryCredentials(ctx)
	if err != nil {
		return registryLoginPlan{}, fmt.Errorf("list registry logins: %w", err)
	}
	plan := registryLoginPlan{App: name, Image: app.Image, Registry: host, OldLogin: app.RegistryCredential, Credential: credential}
	if credential != "" {
		for _, l := range logins {
			if l.Name != credential {
				continue
			}
			if !registrypin.CredentialFitsImage(l.RegistryHost, app.Image) {
				return registryLoginPlan{}, newValidationError("login %q is for %s, but the image pulls from %s", credential, l.RegistryHost, host)
			}
			return plan, nil
		}
		return registryLoginPlan{}, newValidationError("there is no saved login named %q", credential)
	}
	plan.Created = true
	plan.Credential = newName
	if plan.Credential == "" {
		plan.Credential = registryLoginNameUnsafe.ReplaceAllString(strings.ToLower(host), "-")
	}
	for _, l := range logins {
		if newName == "" && l.RegistryHost != "" && registrypin.CredentialFitsImage(l.RegistryHost, app.Image) {
			return registryLoginPlan{}, newValidationError("login %q is already saved for %s: use --credential %s, or --name NEW to add another", l.Name, host, l.Name)
		}
		if l.Name == plan.Credential {
			return registryLoginPlan{}, newValidationError("a login named %q already exists: pick another with --name", l.Name)
		}
	}
	return plan, nil
}

func readRegistryPassword(stdin io.Reader, stderr io.Writer) (string, error) {
	var raw string
	if f, ok := stdin.(*os.File); ok && term.IsTerminal(int(f.Fd())) { //nolint:gosec // a terminal file descriptor always fits an int
		typed, err := promptHidden(stderr, "Registry password or token: ")
		if err != nil {
			return "", err
		}
		raw = typed
	} else {
		data, err := io.ReadAll(io.LimitReader(stdin, 64<<10))
		if err != nil {
			return "", fmt.Errorf("read password from stdin: %w", err)
		}
		raw = string(data)
	}
	password := strings.TrimRight(raw, "\r\n")
	if password == "" {
		return "", newValidationError("no password was given on stdin")
	}
	return password, nil
}
