package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"

	"github.com/glincker/levelrail/internal/api"
	ingressdriver "github.com/glincker/levelrail/internal/ingress"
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

func dashboardPort() string {
	_, port, err := net.SplitHostPort(httpAddr())
	if err != nil || port == "" {
		return "8080"
	}
	return port
}

// ensureSetupToken creates the first-admin setup token when no user exists
// yet. The token never goes to the log (journald keeps it); only its file
// and the subcommand that prints it do.
func ensureSetupToken(ctx context.Context, logger *slog.Logger, db *store.DB) {
	token, _, err := api.EnsureSetupToken(ctx, db, dataDirFromEnv())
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
}

// runSetupToken is the setup-token subcommand: it prints the current
// first-admin setup token, creating one if the file is missing.
func runSetupToken(ctx context.Context, stdout io.Writer, plain bool, openStore func(context.Context) (*store.DB, error)) error {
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

	token, _, err := api.EnsureSetupToken(ctx, db, dataDirFromEnv())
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
	host := publicHost()
	input := SetupLinkInput{
		PublicIP:      host,
		IngressOwns:   ingressOwnsWebPorts(),
		Coexist:       !ingressOwnsWebPorts(),
		Cert:          probeCertState(ctx, db, sslipName(host)),
		DashboardPort: dashboardPort(),
		SetupPath:     setupURLPath(token),
	}
	addrs, err := ingressdriver.HostInterfaceAddrs()
	if err != nil {
		addrs = nil // only the lan link needs them
	}
	link := chooseSetupLink(withIPHosting(ctx, db, runtimesettings.New(db, os.LookupEnv), input, addrs))
	_, _ = fmt.Fprintf(stdout, "open: %s\n%s\n", link.URL, token)
	if link.Reason != "" {
		_, _ = fmt.Fprintf(stdout, "note: %s\n", link.Reason)
	}
	if link.Command != "" {
		_, _ = fmt.Fprintf(stdout, "next: %s\n", link.Command)
	}
	if link.CAPEM != "" {
		_, _ = fmt.Fprintf(stdout, "root certificate (save as ca.crt on your machine):\n%s", link.CAPEM)
	}
	return nil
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
