package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const storeFilename = "levelrail.db"

var errAdminExists = errors.New("an admin account already exists, so there is no setup token; use recover-admin to regain access")

func dataDirFromEnv() string {
	if d := os.Getenv("APP_DATA_DIR"); d != "" {
		return d
	}
	return defaultDataDir
}

// setupURLPath is the login path that pre-fills the setup form with token.
func setupURLPath(token string) string {
	return "/login#setup=" + token
}

// listenAddrFile records the running server's listen address, which the
// shell running setup-token does not carry.
const listenAddrFile = "http_addr"

func recordListenAddr(logger *slog.Logger, dataDir, addr string) {
	if err := os.WriteFile(filepath.Join(dataDir, listenAddrFile), []byte(addr+"\n"), 0o600); err != nil {
		logger.Warn("could not record the listen address for setup-token", slog.String("error", err.Error()))
	}
}

// runningHTTPAddr prefers an explicit APP_HTTP_ADDR, then what the server recorded, then the unit.
func runningHTTPAddr(ctx context.Context, dataDir string) string {
	if v := os.Getenv("APP_HTTP_ADDR"); v != "" {
		return v
	}
	if b, err := os.ReadFile(filepath.Join(dataDir, listenAddrFile)); err == nil { //nolint:gosec // fixed file in the data dir
		if v := strings.TrimSpace(string(b)); v != "" {
			return v
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return httpAddr()
	}
	return serviceHTTPAddr(ctx, filepath.Base(exe))
}

func dashboardPort() string { return listenPort(httpAddr()) }

func listenPort(addr string) string {
	_, port, err := net.SplitHostPort(addr)
	if err != nil || port == "" {
		return "8080"
	}
	return port
}

// ensureSetupToken creates the first-admin setup token when no user exists
// yet. It never goes to the structured log; containers also get announceSetupLink.
func ensureSetupToken(ctx context.Context, logger *slog.Logger, db *store.DB) {
	recordListenAddr(logger, dataDirFromEnv(), httpAddr())
	token, _, err := api.EnsureSetupTokenTTL(ctx, db, dataDirFromEnv(), setupTokenTTL(ctx, db))
	if err != nil {
		logger.Error("setup token not available: first-admin registration is closed", slog.String("error", err.Error()))
		return
	}
	if token == "" {
		return
	}
	logger.Warn("no admin account exists yet: print the setup token with the setup-token subcommand",
		slog.String("file", api.SetupTokenPath(dataDirFromEnv())),
	)
	announceSetupLink(ctx, os.Stderr, db, runningInContainer())
}

// envSetupLinkLog turns off the container log setup link; no admin exists to change a setting yet.
const envSetupLinkLog = "APP_SETUP_LINK_LOG"

// announceSetupLink writes the one-time link to the container log, the only
// place a container user can read it without a terminal. Never on bare metal.
func announceSetupLink(ctx context.Context, w io.Writer, db *store.DB, inContainer bool) {
	if !inContainer {
		return
	}
	// Fails closed: any set value that is not explicitly true turns the link off.
	if v := os.Getenv(envSetupLinkLog); v != "" {
		if on, err := strconv.ParseBool(v); err != nil || !on {
			return
		}
	}
	// Returns "" once any user exists, and replaces an expired token.
	token, _, err := api.EnsureSetupTokenTTL(ctx, db, dataDirFromEnv(), setupTokenTTL(ctx, db))
	if err != nil || token == "" {
		return
	}
	link := chooseSetupLink(hostLinkInput(ctx, db, httpAddr(), setupURLPath(token)))
	_, _ = fmt.Fprintf(w, "first admin setup\nopen: %s\ntoken: %s\n", link.URL, token)
	if link.Reason != "" {
		_, _ = fmt.Fprintf(w, "note: %s\nnext: %s\n", link.Reason, link.Command)
	}
}

// setupTokenTTL reads the live lifetime from runtime settings; the store is the resolver's backing.
func setupTokenTTL(ctx context.Context, db *store.DB) time.Duration {
	return runtimesettings.New(db, nil).SetupTokenTTL(ctx)
}

// runSetupToken is the setup-token subcommand: it prints the current
// first-admin setup token, creating one if the file is missing.
func runSetupToken(ctx context.Context, stdout io.Writer, plain, rotate bool, openStore func(context.Context) (*store.DB, error)) error {
	dbPath := filepath.Join(dataDirFromEnv(), storeFilename)
	if _, err := os.Stat(dbPath); err != nil {
		return fmt.Errorf("no control plane database at %s; set APP_DATA_DIR to the control plane's data directory (tried %s; the installer uses %s): %w", dbPath, dataDirFromEnv(), installedDataDir, err)
	}
	db, err := openStore(ctx)
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	defer func() {
		_ = db.Close()
	}()

	var token string
	if rotate {
		token, err = api.RotateSetupToken(ctx, db, dataDirFromEnv())
	} else {
		token, _, err = api.EnsureSetupTokenTTL(ctx, db, dataDirFromEnv(), setupTokenTTL(ctx, db))
	}
	if err != nil {
		return err
	}
	if token == "" {
		return errAdminExists
	}
	// Scripts capture stdout whole, so --plain prints the bare token only.
	if plain {
		_, _ = fmt.Fprintln(stdout, token)
		return nil
	}
	link := reachableSetupLink(ctx, hostLinkInput(ctx, db, runningHTTPAddr(ctx, dataDirFromEnv()), setupURLPath(token)))
	_, _ = fmt.Fprintf(stdout, "open: %s\ntoken: %s\n", link.URL, token)
	if link.Reason != "" {
		_, _ = fmt.Fprintf(stdout, "note: %s\nnext: %s\n", link.Reason, link.Command)
	}
	return nil
}

const (
	envSetupLinkProbeTimeout     = "APP_SETUP_LINK_PROBE_TIMEOUT"
	defaultSetupLinkProbeTimeout = 3 * time.Second
)

// reachableSetupLink swaps a configured dashboard that does not answer for the local address.
func reachableSetupLink(ctx context.Context, in SetupLinkInput) SetupLink {
	if in.Dashboard == "" || dashboardAnswers(ctx, in.Dashboard) {
		return chooseSetupLink(in)
	}
	host := in.ListenHost
	if ip, err := netip.ParseAddr(host); host == "" || (err == nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
	}
	local := net.JoinHostPort(host, in.DashboardPort)
	return SetupLink{
		URL:     "http://" + local + in.SetupPath,
		Reason:  "the saved dashboard address " + in.Dashboard + " did not answer from this server",
		Command: "ssh -L " + in.DashboardPort + ":" + local + " <user>@<server-ip>",
	}
}

// dashboardAnswers probes the origin only, so the token never leaves this host.
// A 5xx counts as dead: it is what a proxy returns for a missing backend.
func dashboardAnswers(ctx context.Context, origin string) bool {
	timeout := envDurationOrDefault(slog.Default(), envSetupLinkProbeTimeout, defaultSetupLinkProbeTimeout)
	if timeout == 0 {
		timeout = defaultSetupLinkProbeTimeout
	}
	pctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(pctx, http.MethodGet, origin, nil)
	if err != nil {
		return false
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode < http.StatusInternalServerError
}

// allowInsecureLogin reads APP_ALLOW_INSECURE_LOGIN, the recovery escape
// hatch for the plain-HTTP login refusal.
func allowInsecureLogin(logger *slog.Logger) bool {
	raw := os.Getenv("APP_ALLOW_INSECURE_LOGIN")
	if raw == "" {
		return false
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		logger.Warn("invalid APP_ALLOW_INSECURE_LOGIN, defaulting to disabled", slog.String("value", raw), slog.String("error", err.Error()))
		return false
	}
	return v
}

func hasArg(flag string) bool {
	for _, a := range os.Args[2:] {
		if a == flag {
			return true
		}
	}
	return false
}

// warnLeftoverAdminPassword flags a password still sitting in the environment once the admin exists.
func warnLeftoverAdminPassword(logger *slog.Logger, usersAtBoot int) {
	if os.Getenv("APP_ADMIN_PASSWORD") == "" || usersAtBoot == 0 {
		return
	}
	logger.Warn("APP_ADMIN_PASSWORD is still set in the environment although the admin account exists: remove it from the unit or env file, it is no longer used")
}
