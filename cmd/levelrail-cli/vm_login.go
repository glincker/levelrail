package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/vmruntime"
)

const (
	envVMLoginTTLDays        = "APP_VM_LOGIN_TTL_DAYS"
	envVMLoginTTLMaxDays     = "APP_VM_LOGIN_TTL_MAX_DAYS"
	defaultVMLoginTTLDays    = 1
	defaultVMLoginTTLMaxDays = 30
	vmLoginLock              = "login.lock"
)

type vmLoginResult struct {
	Profile   string   `json:"profile"`
	APIURL    string   `json:"api_url"`
	ExpiresAt string   `json:"expires_at"`
	Abilities []string `json:"abilities"`
	Grant     string   `json:"grant"`
	Revoked   int      `json:"revoked_previous"`
}

// login saves a short lived API token for this Mac. Neither the token nor the session is printed.
func (e *vmEnv) login(ctx context.Context, prog string, jsonOut bool, stdout, stderr io.Writer, lookupEnv vmruntime.Lookup) error {
	// ref: ed1ceca1b109
	days, err := vmLoginDays(lookupEnv)
	if err != nil {
		return err
	}
	s, err := e.load()
	if err != nil {
		return err
	}
	if err := e.requireRunning(ctx); err != nil {
		return err
	}
	// Its own lock, so a second login never revokes the token the first is about to save.
	release, err := vmruntime.BeginOperation(filepath.Join(e.dataDir, vmLoginLock), "login")
	var busy *vmruntime.BusyError
	if errors.As(err, &busy) {
		return errors.New("another vm login is in progress; wait for it to finish")
	}
	if err != nil {
		return err
	}
	defer release()
	base := strings.TrimSuffix(vmruntime.DashboardURL(s.DashboardPort), "/")
	previous, err := previousLocalLogin(prog, base)
	if err != nil {
		return err
	}
	cookie, _, err := e.desktopSession(ctx, s.DashboardPort, true)
	if errors.Is(err, vmruntime.ErrNoAccount) {
		return fmt.Errorf("create your account first with `%s vm open`, then run this again", prog)
	}
	if err != nil {
		return err
	}
	got, err := apiclient.IssueLocalLogin(ctx, apiclient.LocalLoginRequest{
		BaseURL: base, Session: cookie, Days: days, UserAgent: cliUserAgent(), PreviousTokenID: previous,
		Save: func(c apiclient.Credentials) error {
			return writeCredentialsFile(prog, apiclient.LocalProfile, c)
		},
	})
	if err != nil {
		return err
	}
	for _, w := range got.Warnings {
		_, _ = fmt.Fprintf(stderr, "warning: %s\n", w)
	}
	defaultIfOnlyProfile(prog, stderr)
	res := vmLoginResult{Profile: apiclient.LocalProfile, APIURL: base, ExpiresAt: got.ExpiresAt, Abilities: got.Abilities, Grant: got.Grant, Revoked: got.Revoked}
	if jsonOut {
		return writeJSONValue(stdout, res)
	}
	_, err = fmt.Fprintf(stdout, "Saved profile %q for %s (expires %s).\nAccess: %s, plus %s.\nUse it with --profile %s.\n",
		res.Profile, res.APIURL, res.ExpiresAt, strings.Join(res.Abilities, ", "), res.Grant, res.Profile)
	return err
}

// defaultIfOnlyProfile makes the VM's profile the default when there is nothing else it could mean.
func defaultIfOnlyProfile(prog string, stderr io.Writer) {
	all, err := listProfiles(prog)
	if err != nil || readCurrentContext(prog) != "" || len(all) != 1 || all[0].Name != apiclient.LocalProfile {
		return
	}
	makeProfileDefault(prog, apiclient.LocalProfile, stderr)
}

func vmLoginDays(lookupEnv vmruntime.Lookup) (int, error) {
	maxDays, err := vmruntime.IntEnv(lookupEnv, envVMLoginTTLMaxDays, defaultVMLoginTTLMaxDays)
	if err != nil || maxDays < 1 {
		return 0, fmt.Errorf("%s must be a whole number of days, at least 1", envVMLoginTTLMaxDays)
	}
	days, err := vmruntime.IntEnv(lookupEnv, envVMLoginTTLDays, defaultVMLoginTTLDays)
	if err != nil || days < 1 || days > maxDays {
		return 0, fmt.Errorf("%s must be a whole number of days from 1 to %d (%s)", envVMLoginTTLDays, maxDays, envVMLoginTTLMaxDays)
	}
	return days, nil
}

// previousLocalLogin returns the token id this machine saved for base, and refuses to replace a
// profile of the reserved name that points anywhere else.
func previousLocalLogin(prog, base string) (string, error) {
	creds, err := apiclient.ReadCredentialsFile(prog, apiclient.LocalProfile)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read the saved logins: %w", err)
	}
	if creds == (apiclient.Credentials{}) || strings.TrimRight(creds.APIURL, "/") == base {
		return creds.TokenID, nil
	}
	dir, err := apiclient.ConfigDir(prog)
	if err != nil {
		return "", err
	}
	return "", fmt.Errorf("profile %q already points at %q, not %s; nothing was changed. Remove its section from %s and run this again",
		apiclient.LocalProfile, creds.APIURL, base, filepath.Join(dir, apiclient.CredentialsFileName))
}
