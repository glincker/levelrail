package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/localmode"
)

// devLoginLinkResult is the JSON the control plane's host login-link command prints.
type devLoginLinkResult struct {
	ID        string    `json:"id"`
	URL       string    `json:"url"`
	Path      string    `json:"path"`
	UserID    string    `json:"user_id"`
	Email     string    `json:"email"`
	ExpiresAt time.Time `json:"expires_at"`
	ExpiresIn int       `json:"expires_in"`
}

// devLoginLinkRun runs a control plane host command; tests replace it.
var devLoginLinkRun = func(ctx context.Context, bin string, env, args []string) ([]byte, []byte, error) {
	cmd := exec.CommandContext(ctx, bin, args...) //nolint:gosec // the binary is the operator's own control plane
	cmd.Env = env
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	return out.Bytes(), errOut.Bytes(), err
}

// mintDevLoginLink asks the control plane binary for a link; a refusal carries its own reason.
func mintDevLoginLink(prog string, o devOptions, st localmode.State, lookupEnv func(string) (string, bool)) (res devLoginLinkResult, err error) {
	self, _ := os.Executable()
	bin, err := controlPlaneBinary(prog, o.bin, lookupEnv, self, func(p string) bool { _, e := os.Stat(p); return e == nil }, exec.LookPath)
	if err != nil {
		return res, err
	}
	args := []string{"login-link", "--json"}
	if o.user != "" {
		args = append(args, "--user", o.user)
	}
	if o.ttl != 0 {
		args = append(args, "--ttl", o.ttl.String())
	}
	out, errOut, err := devLoginLinkRun(context.Background(), bin, controlPlaneEnv(st.DataDir), args)
	if err != nil {
		return res, controlPlaneError(out, errOut, err)
	}
	if err := json.Unmarshal(out, &res); err != nil || res.Path == "" {
		return res, fmt.Errorf("unexpected output from %s; is it the same version as this CLI?", bin)
	}
	return res, nil
}

// devLoginLink mints the link with the same host authority the server uses:
// this user owns the local data directory, so no API token is involved.
func devLoginLink(prog string, o devOptions, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: bcbbad6cbc50
	st, ok, err := localmode.ReadState(o.dataDir)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s dev login-link: %v\n", prog, err)
		return exitNetwork
	}
	if !ok || !supervisorAlive(st) {
		_, _ = fmt.Fprintf(stderr, "%s dev login-link: not running (data dir %s); start it with: %s dev\n", prog, o.dataDir, prog)
		return exitValidation
	}
	res, err := mintDevLoginLink(prog, o, st, lookupEnv)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s dev login-link: %v\n", prog, err)
		return exitValidation
	}
	res.URL = strings.TrimRight(st.Dashboard, "/") + res.Path
	if o.jsonOut {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(res); err != nil {
			return exitNetwork
		}
		return exitOK
	}
	_, _ = fmt.Fprintln(stdout, res.URL)
	_, _ = fmt.Fprintf(stderr, "signs in as %s, single use, expires in %s\n", res.Email, time.Duration(res.ExpiresIn)*time.Second)
	return exitOK
}

// controlPlaneEnv is this process's environment pointed at one instance's data directory.
func controlPlaneEnv(dataDir string) []string {
	env := make([]string, 0, len(os.Environ())+1)
	for _, kv := range os.Environ() {
		if k, _, _ := strings.Cut(kv, "="); envNameKey(k) != "APP_DATA_DIR" {
			env = append(env, kv)
		}
	}
	return append(env, "APP_DATA_DIR="+dataDir)
}

var controlPlaneErrorAttr = regexp.MustCompile(`\serror=("(?:[^"\\]|\\.)*"|\S+)`)

// controlPlaneError names why a host command failed: the error= log attribute, else the
// last stderr line. Other stdout is never repeated, as it can hold a secret.
func controlPlaneError(out, errOut []byte, err error) error {
	for _, stream := range [][]byte{errOut, out} {
		if m := controlPlaneErrorAttr.FindAllSubmatch(stream, -1); len(m) > 0 {
			reason := string(m[len(m)-1][1])
			if unquoted, uerr := strconv.Unquote(reason); uerr == nil {
				reason = unquoted
			}
			return errors.New(reason)
		}
	}
	lines := strings.Split(strings.TrimSpace(string(errOut)), "\n")
	if last := strings.TrimSpace(lines[len(lines)-1]); last != "" {
		return errors.New(last)
	}
	return err
}
