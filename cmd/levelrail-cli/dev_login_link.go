package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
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

// devLoginLinkRun runs the control plane binary; tests replace it.
var devLoginLinkRun = func(ctx context.Context, bin string, env, args []string) ([]byte, []byte, error) {
	cmd := exec.CommandContext(ctx, bin, args...) //nolint:gosec // the binary is the operator's own control plane
	cmd.Env = env
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	return out.Bytes(), errOut.Bytes(), err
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
	if !ok || !processAlive(st.PID) {
		_, _ = fmt.Fprintf(stderr, "%s dev login-link: not running (data dir %s); start it with: %s dev\n", prog, o.dataDir, prog)
		return exitValidation
	}
	self, _ := os.Executable()
	bin, err := controlPlaneBinary(prog, o.bin, lookupEnv, self, func(p string) bool { _, e := os.Stat(p); return e == nil }, exec.LookPath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s dev login-link: %v\n", prog, err)
		return exitValidation
	}
	args := []string{"login-link", "--json"}
	if o.user != "" {
		args = append(args, "--user", o.user)
	}
	if o.ttl != 0 {
		args = append(args, "--ttl", o.ttl.String())
	}
	env := make([]string, 0, len(os.Environ())+1)
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "APP_DATA_DIR=") {
			env = append(env, kv)
		}
	}
	env = append(env, "APP_DATA_DIR="+st.DataDir)
	out, errOut, err := devLoginLinkRun(context.Background(), bin, env, args)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "%s dev login-link: %v\n%s", prog, err, devLoginLinkReason(append(errOut, out...)))
		return exitValidation
	}
	var res devLoginLinkResult
	if err := json.Unmarshal(out, &res); err != nil || res.Path == "" {
		_, _ = fmt.Fprintf(stderr, "%s dev login-link: unexpected output from %s; is it the same version as this CLI?\n", prog, bin)
		return exitNetwork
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

// devLoginLinkReason keeps the child's last stderr line, which names the refusal.
func devLoginLinkReason(errOut []byte) string {
	lines := strings.Split(strings.TrimSpace(string(errOut)), "\n")
	if last := strings.TrimSpace(lines[len(lines)-1]); last != "" {
		return last + "\n"
	}
	return ""
}
