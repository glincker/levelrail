package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	installedServerDataDir = "/var/lib/levelrail-data"
	serverAddrFile         = "http_addr" // written by the server at start
)

// localServerFor is the address of the server running on this machine, or "" when an address was
// typed, set in the environment or saved, or when no trusted record of one exists.
// Callers must not hand it a saved or environment token: those keep the address they had.
func localServerFor(flagURL, prog, profile string, lookupEnv func(string) (string, bool)) string {
	// ref: 48c0a9464858
	r := apiclient.ResolveAPIURLOrigin(flagURL, lookupEnv, prog, profile)
	if _, refused := r.Refusal(); refused || r.Origin != apiclient.OriginDefault {
		return ""
	}
	if c, err := readCredentialsFile(prog, profile); err == nil && (c.Token != "" || c.InstanceID != "") {
		return ""
	}
	dir := installedServerDataDir
	if d, ok := lookupEnv(envDataDir); ok && d != "" {
		dir = d
	}
	return recordedServerURL(dir)
}

// recordedServerURL reads the address the server in dataDir recorded. Only a loopback address is
// returned, and only from a file nobody but root or this user can change, because a password may go there.
func recordedServerURL(dataDir string) string {
	path := filepath.Join(dataDir, serverAddrFile)
	if !trustedLocalFile(dataDir) || !trustedLocalFile(path) {
		return ""
	}
	raw, err := os.ReadFile(path) //nolint:gosec // fixed name in the server's data dir, ownership checked above
	if err != nil {
		return ""
	}
	host, port, err := net.SplitHostPort(strings.TrimSpace(string(raw)))
	if err != nil || port == "" || port == "0" {
		return ""
	}
	ip := net.ParseIP(host)
	switch {
	case host == "", ip != nil && ip.IsUnspecified():
		host = "127.0.0.1"
	case strings.EqualFold(host, "localhost"), ip != nil && ip.IsLoopback():
	default:
		return ""
	}
	return "http://" + net.JoinHostPort(host, port)
}

// preferLocalServer fills in the local server's address for a sign-in and says so.
func preferLocalServer(flagURL, prog, profile string, lookupEnv func(string) (string, bool), stderr io.Writer) string {
	u := localServerFor(flagURL, prog, profile, lookupEnv)
	if u == "" {
		return flagURL
	}
	_, _ = fmt.Fprintf(stderr, "Using the server on this machine: %s\n", u)
	return u
}

// publicURLOf is Client.PublicURL for commands that otherwise work without a server. It asks only
// with a login this profile already has, held to the same address and pin rules as every command.
func publicURLOf(prog, apiURLFlag, profileFlag string, lookupEnv func(string) (string, bool)) string {
	profile := resolveProfile(profileFlag, lookupEnv)
	token := resolveToken("", lookupEnv, prog, profile)
	if token == "" {
		return NewClient(resolveAPIURL(apiURLFlag, lookupEnv, prog, profile), "").PublicURL(context.Background())
	}
	return apiClientFromFlags(prog, apiURLFlag, token, profileFlag, lookupEnv).PublicURL(context.Background())
}

// printDashboardAddress names the dashboard after a sign-in, when it differs from the address the CLI uses.
func printDashboardAddress(out io.Writer, apiURL, token string) {
	if u := NewClient(apiURL, token).PublicURL(context.Background()); u != strings.TrimRight(apiURL, "/") {
		_, _ = fmt.Fprintf(out, "dashboard: %s\n", u)
	}
}
