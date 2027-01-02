package tailnet

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

// Backend states tailscaled reports.
const (
	StateRunning          = "Running"
	StateNeedsLogin       = "NeedsLogin"
	StateNeedsMachineAuth = "NeedsMachineAuth"
)

const (
	socketEnv        = "APP_TAILSCALE_SOCKET"
	socketTimeoutEnv = "APP_TAILSCALE_SOCKET_TIMEOUT"

	defaultSocketTimeout = 2 * time.Second
	maxStatusBytes       = 1 << 20
	funnelCapability     = "funnel"
	localAPIHost         = "local-tailscaled.sock"
)

// defaultSockets are the packaged daemon and the Synology package.
var defaultSockets = []string{"/var/run/tailscale/tailscaled.sock", "/var/packages/Tailscale/var/tailscaled.sock"}

// Status is one node as its own daemon reports it. Peers and users are never read.
type Status struct {
	State         string
	Tailnet       string
	DNSName       string
	IPs           []string
	MagicDNS      bool
	HTTPS         bool
	FunnelAllowed bool
	KeyExpiry     *time.Time
	Version       string
}

// Running reports whether the node is connected to its tailnet.
func (s Status) Running() bool { return s.State == StateRunning }

// ParseStatus reads the JSON of "tailscale status --json" or the local API.
func ParseStatus(r io.Reader) (Status, error) {
	// ref: 2f4a555a0790
	var raw struct {
		Version        string
		BackendState   string
		TailscaleIPs   []string
		CertDomains    []string
		CurrentTailnet *struct {
			Name            string
			MagicDNSEnabled bool
		}
		Self *struct {
			DNSName   string
			KeyExpiry *time.Time
			CapMap    map[string]json.RawMessage
		}
	}
	if err := json.NewDecoder(io.LimitReader(r, maxStatusBytes)).Decode(&raw); err != nil {
		return Status{}, fmt.Errorf("tailnet: read status: %w", err)
	}
	if raw.BackendState == "" {
		return Status{}, errors.New("tailnet: status has no backend state")
	}
	out := Status{State: raw.BackendState, IPs: raw.TailscaleIPs, HTTPS: len(raw.CertDomains) > 0}
	out.Version, _, _ = strings.Cut(raw.Version, "-")
	if raw.CurrentTailnet != nil {
		out.Tailnet, out.MagicDNS = raw.CurrentTailnet.Name, raw.CurrentTailnet.MagicDNSEnabled
	}
	if raw.Self != nil {
		out.DNSName = strings.TrimSuffix(raw.Self.DNSName, ".")
		_, out.FunnelAllowed = raw.Self.CapMap[funnelCapability]
		if t := raw.Self.KeyExpiry; t != nil && !t.IsZero() {
			out.KeyExpiry = t
		}
	}
	return out, nil
}

// ReadHost asks a Tailscale daemon already on this host for its status, read
// only. found is false when no daemon answers.
func ReadHost(ctx context.Context) (st Status, found bool) {
	sockets := defaultSockets
	if v := strings.TrimSpace(os.Getenv(socketEnv)); v != "" {
		sockets = []string{v}
	}
	for _, path := range sockets {
		if _, err := os.Stat(path); err != nil { //nolint:gosec // G703: a fixed path or the operator's own setting
			continue
		}
		if st, err := readSocket(ctx, path); err == nil {
			return st, true
		}
	}
	return Status{}, false
}

func readSocket(ctx context.Context, path string) (Status, error) {
	timeout := defaultSocketTimeout
	if d, err := time.ParseDuration(strings.TrimSpace(os.Getenv(socketTimeoutEnv))); err == nil && d > 0 {
		timeout = d
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	tr := &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", path)
	}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+localAPIHost+"/localapi/v0/status?peers=false", nil)
	if err != nil {
		return Status{}, fmt.Errorf("tailnet: status request: %w", err)
	}
	res, err := (&http.Client{Transport: tr}).Do(req)
	if err != nil {
		return Status{}, fmt.Errorf("tailnet: status socket %s: %w (check that tailscaled is running and this user can read the socket)", path, err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return Status{}, fmt.Errorf("tailnet: status socket answered %d (check the tailscaled logs and that this user may read its status)", res.StatusCode)
	}
	return ParseStatus(res.Body)
}
