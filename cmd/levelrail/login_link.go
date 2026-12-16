package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/authengine"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

var errLoginLinkHelp = errors.New("login-link help requested")

const loginLinkUsage = `Usage: levelrail login-link [--user <email>] [--ttl 5m] [--json]

Prints a single-use dashboard sign-in link. Run it on the server host as root or
the service user: opening the data directory is the authority, no session is
needed. The link is shown once, stored only as a hash, audited with actor "host",
and a second factor the account enrolled is still asked.

Flags:
  --user string     email or user id to sign in as (default: the setup admin)
  --ttl duration    how long the link stays usable (default and maximum: the
                    auth.login_link_ttl_seconds setting, never over 15m)
  --json            print id, url, path, email and expiry as JSON
`

type hostLoginLinkResult struct {
	ID        string    `json:"id"`
	URL       string    `json:"url"`
	Path      string    `json:"path"`
	UserID    string    `json:"user_id"`
	Email     string    `json:"email"`
	ExpiresAt time.Time `json:"expires_at"`
	ExpiresIn int       `json:"expires_in"`
	// Note says where the link points when that is not this host's listen address.
	Note string `json:"note,omitempty"`
}

// runLoginLink is the login-link host command. It mirrors approve-signin:
// reading the data directory proves root or service-user access on the host.
func runLoginLink(ctx context.Context, args []string, stdout, stderr io.Writer, openStore func(context.Context) (*store.DB, error)) error {
	// ref: 440577b2f02e
	fs := flag.NewFlagSet("login-link", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	user := fs.String("user", "", "email or user id to sign in as")
	ttl := fs.Duration("ttl", 0, "how long the link stays usable")
	jsonOut := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return errLoginLinkHelp
		}
		return fmt.Errorf("parse login-link args: %w", err)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q\n%s", fs.Arg(0), loginLinkUsage)
	}
	if *ttl < 0 || (*ttl > 0 && *ttl < time.Second) || *ttl > api.HostLoginLinkMaxTTL {
		return api.ErrHostLoginLinkTTL
	}
	dbPath := filepath.Join(dataDirFromEnv(), storeFilename)
	if _, err := os.Stat(dbPath); err != nil {
		return fmt.Errorf("cannot read the control plane database at %s; run as root or the service user, with APP_DATA_DIR set to the server's data directory: %w", dbPath, err)
	}
	db, err := openStore(ctx)
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	defer func() { _ = db.Close() }()

	eng, err := authengine.New(db.DB, authengine.Config{BaseURL: "http://localhost", Directory: authengine.NewDirectory(db.DB)})
	if err != nil {
		return fmt.Errorf("start auth engine: %w", err)
	}
	link, err := api.MintHostLoginLink(ctx, db, eng, runtimesettings.New(db, nil), *user, *ttl, time.Now())
	if err != nil {
		return err
	}
	path := api.LoginLinkPath(link.Token)
	base, note := hostLoginLinkBase(ctx, db)
	res := hostLoginLinkResult{
		ID: link.ID, URL: base + path, Path: path, UserID: link.UserID, Email: link.Email,
		ExpiresAt: link.ExpiresAt, ExpiresIn: int(link.TTL / time.Second), Note: note,
	}
	if *jsonOut {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(res)
	}
	// The token is printed once here and never logged; the audit row carries only the id.
	_, _ = fmt.Fprintln(stdout, res.URL)
	_, _ = fmt.Fprintf(stderr, "signs in as %s, single use, expires in %s (id %s)\n", res.Email, link.TTL, res.ID)
	if note != "" {
		_, _ = fmt.Fprintln(stderr, note)
	}
	return nil
}

// hostLoginLinkBase prefers the saved dashboard URL, else the address setup-token would print.
func hostLoginLinkBase(ctx context.Context, db *store.DB) (base, note string) {
	if saved, err := db.GetDashboardURL(ctx); err == nil && saved != "" {
		return strings.TrimRight(saved, "/"), savedDashboardNote(saved, runningHTTPAddr(ctx, dataDirFromEnv()))
	}
	host := publicHost()
	link := chooseSetupLink(SetupLinkInput{
		PublicIP:      host,
		IngressOwns:   ingressOwnsWebPorts(),
		Coexist:       !ingressOwnsWebPorts(),
		Cert:          probeCertState(ctx, db, sslipName(host)),
		DashboardPort: listenPort(runningHTTPAddr(ctx, dataDirFromEnv())),
	})
	if link.Reason != "" {
		note = "note: " + link.Reason + "\nnext: " + link.Command
	}
	return link.URL, note
}

// savedDashboardNote names both hosts when the saved dashboard URL is not the local listen address.
func savedDashboardNote(saved, listenAddr string) string {
	u, err := url.Parse(saved)
	if err != nil || u.Hostname() == "" {
		return ""
	}
	listenHost, _, err := net.SplitHostPort(listenAddr)
	if err != nil {
		listenHost = listenAddr
	}
	if strings.EqualFold(u.Hostname(), listenHost) {
		return ""
	}
	return fmt.Sprintf("note: the link points at %s (saved dashboard URL), not at this host's listen address %s", u.Hostname(), listenAddr)
}
