package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/localmode"
	"github.com/glincker/levelrail/internal/vmruntime"
)

// devLogin is the local counterpart of vm login. Neither the link, the session nor the token is printed.
func devLogin(prog string, o devOptions, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fail := func(code int, err error) int {
		_, _ = fmt.Fprintf(stderr, "%s dev login: %v\n", prog, err)
		return code
	}
	days, err := vmLoginDays(lookupEnv)
	if err != nil {
		return fail(exitValidation, err)
	}
	st, ok, err := localmode.ReadState(o.dataDir)
	if err != nil {
		return fail(exitNetwork, err)
	}
	if !ok || !supervisorAlive(st) {
		return fail(exitValidation, fmt.Errorf("not running (data dir %s); start it with: %s dev", o.dataDir, prog))
	}
	// The instance listens on IPv4 only; "localhost" could reach another program on [::1] first.
	dash, err := url.Parse(st.Dashboard)
	if err != nil || dash.Port() == "" {
		return fail(exitValidation, fmt.Errorf("the saved dashboard address %q has no port", st.Dashboard))
	}
	base := "http://127.0.0.1:" + dash.Port()
	release, err := vmruntime.BeginOperation(filepath.Join(st.DataDir, vmLoginLock), "login")
	var busy *vmruntime.BusyError
	if errors.As(err, &busy) {
		return fail(exitValidation, errors.New("another dev login is in progress; wait for it to finish"))
	}
	if err != nil {
		return fail(exitValidation, err)
	}
	defer release()
	// The link and the session are secrets: they go only to the control plane this instance runs.
	port, err := strconv.Atoi(dash.Port())
	if err != nil {
		return fail(exitValidation, err)
	}
	if err := localmode.VerifyDevListener(context.Background(), st.DataDir, port); err != nil {
		return fail(exitValidation, err)
	}
	defer apiclient.GuardDevOrigin(base, st.DataDir)()
	previous, err := previousDevLogin(prog, base, st.DataDir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fail(exitValidation, err)
	}
	link, err := mintDevLoginLink(prog, o, st, lookupEnv)
	if err != nil {
		return fail(exitValidation, err)
	}
	_, token, found := strings.Cut(link.Path, "#link=")
	if !found || token == "" {
		return fail(exitNetwork, errors.New("the control plane returned a link without a token; is it the same version as this CLI?"))
	}
	ctx := context.Background()
	cookie, err := apiclient.RedeemLoginLink(ctx, base, token, cliUserAgent())
	if err != nil {
		return fail(exitNetwork, err)
	}
	got, err := apiclient.IssueLocalLogin(ctx, apiclient.LocalLoginRequest{
		BaseURL: base, Session: cookie, Days: days, UserAgent: cliUserAgent(), PreviousTokenID: previous,
		Save: func(c apiclient.Credentials) error {
			c.LocalDevDataDir = st.DataDir
			return writeCredentialsFile(prog, apiclient.LocalProfile, c)
		},
	})
	if err != nil {
		return fail(exitNetwork, err)
	}
	for _, w := range got.Warnings {
		_, _ = fmt.Fprintf(stderr, "warning: %s\n", w)
	}
	res := vmLoginResult{Profile: apiclient.LocalProfile, APIURL: base, ExpiresAt: got.ExpiresAt, Abilities: got.Abilities, Grant: got.Grant, Revoked: got.Revoked}
	if o.jsonOut {
		err = writeJSONValue(stdout, res)
	} else {
		_, err = fmt.Fprintf(stdout, "Saved profile %q for %s (expires %s).\nAccess: %s, plus %s.\nUse it with --profile %s.\n",
			res.Profile, res.APIURL, res.ExpiresAt, strings.Join(res.Abilities, ", "), res.Grant, res.Profile)
	}
	if err != nil {
		return fail(exitNetwork, err)
	}
	return exitOK
}

// previousDevLogin also replaces this instance's own login after its port changed.
func previousDevLogin(prog, base, dataDir string) (string, error) {
	creds, err := apiclient.ReadCredentialsFile(prog, apiclient.LocalProfile)
	if err == nil && creds.LocalDevDataDir == dataDir {
		return creds.TokenID, nil
	}
	return previousLocalLogin(prog, base)
}
