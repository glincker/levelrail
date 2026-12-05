package localmode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Env names. They seed a first start; ports saved afterwards win.
const (
	EnvDashboardPort     = "APP_LOCAL_DASHBOARD_PORT"
	EnvHTTPPort          = "APP_LOCAL_HTTP_PORT"
	EnvHTTPSPort         = "APP_LOCAL_HTTPS_PORT"
	EnvAgentPort         = "APP_LOCAL_AGENT_PORT"
	EnvHTTPFallbackPort  = "APP_LOCAL_HTTP_FALLBACK_PORT"
	EnvHTTPSFallbackPort = "APP_LOCAL_HTTPS_FALLBACK_PORT"
	EnvPortScan          = "APP_LOCAL_PORT_SCAN"

	// EnvPublicHTTPPort is the port browsers use for apps when a forward sits in front of the ingress.
	EnvPublicHTTPPort = "APP_LOCAL_PUBLIC_HTTP_PORT"
)

const (
	// DefaultDashboardPort matches the CLI's default API address.
	DefaultDashboardPort     = 8080
	defaultHTTPPort          = 80
	defaultHTTPSPort         = 443
	defaultAgentPort         = 9443
	defaultHTTPFallbackPort  = 8081
	defaultHTTPSFallbackPort = 8443
	defaultPortScan          = 20
	// MaxPort is the highest TCP port.
	MaxPort = 65535
)

// Port roles.
const (
	RoleDashboard = "dashboard"
	RoleHTTP      = "app_http"
	RoleHTTPS     = "app_https"
	RoleAgent     = "agent"
)

// RoleLabel is the name people see for a role.
func RoleLabel(role string) string {
	switch role {
	case RoleDashboard:
		return "Dashboard"
	case RoleHTTP:
		return "App HTTP"
	case RoleHTTPS:
		return "App HTTPS"
	case RoleAgent:
		return "Agent"
	}
	return role
}

// Ports are the loopback ports a local instance listens on.
type Ports struct {
	Dashboard int `json:"dashboard"`
	HTTP      int `json:"http"`
	HTTPS     int `json:"https"`
	Agent     int `json:"agent"`
}

// PortFree reports whether port can be bound on loopback right now.
type PortFree func(port int) bool

// LoopbackFree is the real PortFree: a listen-and-close probe.
func LoopbackFree(port int) bool {
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return false
	}
	_ = ln.Close()
	return true
}

// PortState is what probing one port found.
type PortState string

// Port states.
const (
	PortFreeState PortState = "free"
	PortInUse     PortState = "in_use"
	// PortDenied means this account may not listen there.
	PortDenied PortState = "denied"
	// PortTooLow means the runtime itself does not use ports that low.
	PortTooLow PortState = "too_low"
	// PortOwned means the instance being changed already holds it.
	PortOwned PortState = "yours"
)

// Usable reports whether a role may take a port in this state.
func (s PortState) Usable() bool { return s == PortFreeState || s == PortOwned }

// PortEnv is what planning reads from the machine.
type PortEnv struct {
	Probe  func(ctx context.Context, port int) PortState
	Holder func(ctx context.Context, port int) string
	// Owned are ports the instance being changed holds now; a restart releases them.
	Owned map[int]bool
	// Min is the lowest port the runtime uses.
	Min  int
	Scan int
}

// RoleSpec asks for one role's port; ScanFrom is where the search for another starts.
type RoleSpec struct {
	Role      string
	Requested int
	ScanFrom  int
}

// RoleReport is the finding for one role.
type RoleReport struct {
	Role        string    `json:"role"`
	Label       string    `json:"label"`
	Requested   int       `json:"requested"`
	State       PortState `json:"state"`
	Holder      string    `json:"holder,omitempty"`
	Recommended int       `json:"recommended"`
	Reason      string    `json:"reason"`
}

// Check says whether port may be used, without regard to other roles.
func (e PortEnv) Check(ctx context.Context, port int) PortState {
	switch {
	case port < e.Min:
		return PortTooLow
	case e.Owned[port]:
		return PortOwned
	}
	return e.Probe(ctx, port)
}

// Explain turns a state into a sentence, naming the holder when it is known.
func (e PortEnv) Explain(ctx context.Context, port int, state PortState) (reason, holder string) {
	switch state {
	case PortFreeState:
		return fmt.Sprintf("port %d is free", port), ""
	case PortOwned:
		return fmt.Sprintf("port %d is held by this Levelrail instance", port), ""
	case PortTooLow:
		return fmt.Sprintf("port %d is below %d, the lowest this runtime uses", port, e.Min), ""
	case PortDenied:
		return fmt.Sprintf("this account is not allowed to listen on port %d (tested just now)", port), ""
	}
	if e.Holder != nil {
		holder = e.Holder(ctx, port)
	}
	if holder == "" {
		return fmt.Sprintf("port %d is used by another program whose name is not visible without elevated rights", port), ""
	}
	return fmt.Sprintf("port %d is used by %s", port, holder), holder
}

// PlanPorts reports each role and recommends distinct usable ports. A role that
// has none gets Recommended 0 and the error names it.
func PlanPorts(ctx context.Context, e PortEnv, specs []RoleSpec, reserved ...int) ([]RoleReport, error) {
	used := map[int]string{}
	for _, p := range reserved {
		used[p] = "another part of this instance"
	}
	out := make([]RoleReport, len(specs))
	// Usable requests are claimed first, so a fallback search never takes one of them.
	for i, s := range specs {
		r := RoleReport{Role: s.Role, Label: RoleLabel(s.Role), Requested: s.Requested, State: e.Check(ctx, s.Requested)}
		r.Reason, r.Holder = e.Explain(ctx, s.Requested, r.State)
		if r.State.Usable() {
			if other, taken := used[s.Requested]; taken {
				r.Reason = fmt.Sprintf("port %d is already chosen for %s", s.Requested, other)
			} else {
				r.Recommended = s.Requested
				used[s.Requested] = strings.ToLower(r.Label)
			}
		}
		out[i] = r
	}
	var missing []string
	for i, s := range specs {
		if out[i].Recommended != 0 {
			continue
		}
		from := max(s.ScanFrom, e.Min, 1)
		for c := from; c < from+e.Scan && c <= MaxPort; c++ {
			if _, taken := used[c]; !taken && e.Check(ctx, c).Usable() {
				out[i].Recommended = c
				used[c] = strings.ToLower(out[i].Label)
				break
			}
		}
		if out[i].Recommended == 0 {
			missing = append(missing, fmt.Sprintf("%s (searched %d ports from %d)", strings.ToLower(out[i].Label), e.Scan, from))
		}
	}
	if len(missing) > 0 {
		return out, fmt.Errorf("localmode: no usable port for %s", strings.Join(missing, ", "))
	}
	return out, nil
}

// PortPrefs are the ports a first start asks for and where it searches next.
type PortPrefs struct {
	Want, From Ports
	Scan       int
}

// PortPrefsFromEnv layers the seed env values over the defaults.
func PortPrefsFromEnv(lookup func(string) (string, bool)) (PortPrefs, error) {
	p := PortPrefs{
		Want: Ports{Dashboard: DefaultDashboardPort, HTTP: defaultHTTPPort, HTTPS: defaultHTTPSPort, Agent: defaultAgentPort},
		From: Ports{HTTP: defaultHTTPFallbackPort, HTTPS: defaultHTTPSFallbackPort},
		Scan: defaultPortScan,
	}
	for _, f := range []struct {
		name string
		dst  *int
	}{
		{EnvDashboardPort, &p.Want.Dashboard}, {EnvHTTPPort, &p.Want.HTTP}, {EnvHTTPSPort, &p.Want.HTTPS}, {EnvAgentPort, &p.Want.Agent},
		{EnvHTTPFallbackPort, &p.From.HTTP}, {EnvHTTPSFallbackPort, &p.From.HTTPS}, {EnvPortScan, &p.Scan},
	} {
		raw, _ := lookup(f.name)
		if raw = strings.TrimSpace(raw); raw == "" {
			continue
		}
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > MaxPort {
			return p, fmt.Errorf("localmode: %s must be a number from 1 to %d, got %q", f.name, MaxPort, raw)
		}
		*f.dst = n
	}
	p.From.Dashboard, p.From.Agent = p.Want.Dashboard, p.Want.Agent
	return p, nil
}

// Specs lists the three roles people choose, asking for want.
func (p PortPrefs) Specs(want Ports) []RoleSpec {
	return []RoleSpec{
		{Role: RoleDashboard, Requested: want.Dashboard, ScanFrom: p.From.Dashboard},
		{Role: RoleHTTP, Requested: want.HTTP, ScanFrom: p.From.HTTP},
		{Role: RoleHTTPS, Requested: want.HTTPS, ScanFrom: p.From.HTTPS},
	}
}

const portsFileName = "local-ports.json"

// PortsFilePath is where a local instance keeps its chosen ports.
func PortsFilePath(dataDir string) string { return filepath.Join(dataDir, portsFileName) }

// LoadPorts reads the saved ports; ok is false when none were saved.
func LoadPorts(dataDir string) (p Ports, ok bool, err error) {
	ok, err = readJSON(PortsFilePath(dataDir), &p)
	if ok && (p.Dashboard <= 0 || p.HTTP <= 0 || p.HTTPS <= 0) {
		return Ports{}, false, nil
	}
	return p, ok, err
}

// SavePorts records the chosen ports.
func SavePorts(dataDir string, p Ports) error { return writeJSON(PortsFilePath(dataDir), p) }

func readJSON[T any](path string, v *T) (bool, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // path is under the operator's own data dir
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("localmode: read %s: %w", filepath.Base(path), err)
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return false, fmt.Errorf("localmode: decode %s: %w", filepath.Base(path), err)
	}
	return true, nil
}

// writeJSON replaces path atomically, so a reader never sees half a file.
func writeJSON[T any](path string, v T) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("localmode: encode %s: %w", filepath.Base(path), err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".local-*.tmp")
	if err != nil {
		return fmt.Errorf("localmode: write %s: %w", filepath.Base(path), err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	_, werr := tmp.Write(raw)
	if err := errors.Join(werr, tmp.Close()); err != nil {
		return fmt.Errorf("localmode: write %s: %w", filepath.Base(path), err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("localmode: write %s: %w", filepath.Base(path), err)
	}
	return nil
}

const (
	portRequestName = "ports-request.json"
	portResultName  = "ports-result.json"
)

// PortRequest asks a running supervisor to move to other ports.
type PortRequest struct {
	ID    string `json:"id"`
	Ports Ports  `json:"ports"`
}

// PortResult is the supervisor's answer. Healthy false means nothing is running.
type PortResult struct {
	ID       string `json:"id"`
	Applied  bool   `json:"applied"`
	Restored bool   `json:"restored"`
	Healthy  bool   `json:"healthy"`
	Reason   string `json:"reason,omitempty"`
	Ports    Ports  `json:"ports"`
}

// WritePortRequest leaves a request for the supervisor of dataDir.
func WritePortRequest(dataDir string, r PortRequest) error {
	_ = os.Remove(filepath.Join(dataDir, portResultName))
	return writeJSON(filepath.Join(dataDir, portRequestName), r)
}

// TakePortRequest consumes a waiting request.
func TakePortRequest(dataDir string) (PortRequest, bool) {
	var r PortRequest
	path := filepath.Join(dataDir, portRequestName)
	ok, err := readJSON(path, &r)
	if !ok && err == nil {
		return r, false
	}
	_ = os.Remove(path)
	return r, ok && err == nil
}

// WithdrawPortRequest removes a request nobody picked up and reports whether it was still there.
func WithdrawPortRequest(dataDir string) bool {
	return os.Remove(filepath.Join(dataDir, portRequestName)) == nil
}

// WritePortResult records the outcome of a request.
func WritePortResult(dataDir string, r PortResult) error {
	return writeJSON(filepath.Join(dataDir, portResultName), r)
}

// ReadPortResult returns the outcome of the request with id, once it exists.
func ReadPortResult(dataDir, id string) (PortResult, bool) {
	var r PortResult
	ok, err := readJSON(filepath.Join(dataDir, portResultName), &r)
	return r, ok && err == nil && r.ID == id
}

// ClearPortExchange drops requests and results left by an earlier run.
func ClearPortExchange(dataDir string) {
	_ = os.Remove(filepath.Join(dataDir, portRequestName))
	_ = os.Remove(filepath.Join(dataDir, portResultName))
}

// PublicHTTPPort is the forwarded app port from EnvPublicHTTPPort, or 0 when unset or invalid.
func PublicHTTPPort(getenv func(string) string) int {
	n, err := strconv.Atoi(strings.TrimSpace(getenv(EnvPublicHTTPPort)))
	if err != nil || n < 1 || n > MaxPort {
		return 0
	}
	return n
}
