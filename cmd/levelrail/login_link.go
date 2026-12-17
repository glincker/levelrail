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
	osuser "os/user"
	"path/filepath"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/authengine"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

var errLoginLinkHelp = errors.New("login-link help requested")

const loginLinkUsage = `Usage: levelrail login-link [--user <email>] [--ttl 5m] [--url https://dash.example.com] [--json]

Prints a single-use dashboard sign-in link. Run it on the server host as root or
the service user: opening the data directory is the authority, no session is
needed. The link is shown once, stored only as a hash, audited with actor "host",
and a second factor the account enrolled is still asked.

Flags:
  --user string     email or user id to sign in as (default: the setup admin)
  --ttl duration    how long the link stays usable (default and maximum: the
                    auth.login_link_ttl_seconds setting, never over 15m)
  --url string      dashboard base URL for the link, http or https with no path
                    (default: the saved dashboard URL, else the loopback listen
                    address, else the public address with a warning if plain http)
  --json            print id, url, base, path, email and expiry as JSON
`

// insecureLoginLinkWarning is printed whenever the link is plain http to a non-loopback host.
const insecureLoginLinkWarning = "plain http to a public address; pass --url https://<your dashboard> or set the dashboard URL"

type hostLoginLinkResult struct {
	ID        string    `json:"id"`
	URL       string    `json:"url"`
	Base      string    `json:"base"`
	Path      string    `json:"path"`
	UserID    string    `json:"user_id"`
	Email     string    `json:"email"`
	ExpiresAt time.Time `json:"expires_at"`
	ExpiresIn int       `json:"expires_in"`
	// Note says where the link points when that is not this host's listen address.
	Note        string `json:"note,omitempty"`
	InsecureURL bool   `json:"insecure_url"`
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
	baseFlag := fs.String("url", "", "dashboard base URL for the link")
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
	if *baseFlag != "" {
		if err := validLoginLinkBase(*baseFlag); err != nil {
			return err
		}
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
	link, err := api.MintHostLoginLinkAs(ctx, db, eng, runtimesettings.New(db, nil), *user, hostOSUser(), *ttl, time.Now())
	if err != nil {
		return err
	}
	path := api.LoginLinkPath(link.Token)
	saved, _ := db.GetDashboardURL(ctx)
	choice := chooseLoginLinkBase(loginLinkBaseInput{
		Flag: *baseFlag, Saved: saved, ListenAddr: loginLinkListenAddr(dataDirFromEnv()),
		Fallback: func() SetupLink { return hostSetupLink(ctx, db) },
	})
	res := hostLoginLinkResult{
		ID: link.ID, URL: choice.Base + path, Base: choice.Base, Path: path, UserID: link.UserID, Email: link.Email,
		ExpiresAt: link.ExpiresAt, ExpiresIn: int(link.TTL / time.Second), Note: choice.Note, InsecureURL: choice.Insecure,
	}
	if *jsonOut {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(res)
	}
	// The token is printed once here and never logged; the audit row carries only the id.
	_, _ = fmt.Fprintln(stdout, res.URL)
	_, _ = fmt.Fprintf(stderr, "signs in as %s, single use, expires in %s (id %s)\n", res.Email, link.TTL, res.ID)
	if choice.Note != "" {
		_, _ = fmt.Fprintln(stderr, choice.Note)
	}
	if choice.Insecure {
		_, _ = fmt.Fprintln(stderr, insecureLoginLinkWarning)
	}
	return nil
}

// hostOSUser names who ran the command: the sudo caller, else the process account.
func hostOSUser() string {
	if name := os.Getenv("SUDO_USER"); name != "" {
		return name
	}
	current, err := osuser.Current()
	if err != nil {
		return ""
	}
	return current.Username
}

type loginLinkBaseInput struct {
	Flag       string
	Saved      string
	ListenAddr string
	Fallback   func() SetupLink
}

type loginLinkBase struct {
	Base     string
	Note     string
	Insecure bool
}

// chooseLoginLinkBase picks --url, then the saved dashboard URL, then a loopback
// listen address, then the setup-token address; plain http to a public host is flagged.
func chooseLoginLinkBase(in loginLinkBaseInput) loginLinkBase {
	var out loginLinkBase
	switch {
	case in.Flag != "":
		out.Base = strings.TrimRight(in.Flag, "/")
	case in.Saved != "":
		out.Base = strings.TrimRight(in.Saved, "/")
		out.Note = savedDashboardNote(in.Saved, in.ListenAddr)
	case loopbackListen(in.ListenAddr):
		out.Base = "http://" + in.ListenAddr
	default:
		link := in.Fallback()
		out.Base = strings.TrimRight(link.URL, "/")
		if link.Reason != "" {
			out.Note = "note: " + link.Reason + "\nnext: " + link.Command
		}
	}
	out.Insecure = plainHTTPPublic(out.Base)
	return out
}

// hostSetupLink is the address setup-token would print for this host.
func hostSetupLink(ctx context.Context, db *store.DB) SetupLink {
	host := publicHost()
	return chooseSetupLink(SetupLinkInput{
		PublicIP:      host,
		IngressOwns:   ingressOwnsWebPorts(),
		Coexist:       !ingressOwnsWebPorts(),
		Cert:          probeCertState(ctx, db, sslipName(host)),
		DashboardPort: listenPort(loginLinkListenAddr(dataDirFromEnv())),
	})
}

// loginLinkListenAddr reads the address the running server recorded, else APP_HTTP_ADDR.
func loginLinkListenAddr(dataDir string) string {
	if b, err := os.ReadFile(filepath.Join(dataDir, listenAddrFile)); err == nil { //nolint:gosec // fixed file in the data dir
		if v := strings.TrimSpace(string(b)); v != "" {
			return v
		}
	}
	return os.Getenv("APP_HTTP_ADDR")
}

func loopbackListen(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil || host == "" {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func plainHTTPPublic(base string) bool {
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "http" {
		return false
	}
	host := u.Hostname()
	if strings.EqualFold(host, "localhost") || strings.HasSuffix(strings.ToLower(host), ".localhost") {
		return false
	}
	ip := net.ParseIP(host)
	return ip == nil || !ip.IsLoopback()
}

// validLoginLinkBase accepts an http or https origin with an optional trailing slash.
func validLoginLinkBase(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Hostname() == "" ||
		(u.Path != "" && u.Path != "/") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("--url %q must be http or https with a host and no path, for example https://dash.example.com", raw)
	}
	return nil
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
