package api

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"syscall"
	"time"

	"github.com/glincker/levelrail/internal/registrypin"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/safego"
	"github.com/glincker/levelrail/internal/sshprovision"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/version"
)

// sshNodeProvisionJoinTokenTTL mirrors nodeProvisionJoinTokenTTL's own
// reasoning: nobody is watching a background install goroutine the way
// an operator watches the manual copy-paste flow, so this needs more
// headroom than nodeJoinTokenTTL's 15 minutes. An SSH install has no
// provider boot queue to wait through, so it needs materially less than
// the cloud path's 60 minutes.
const sshNodeProvisionJoinTokenTTL = 30 * time.Minute

// sshNodeProvisionTimeoutEnv bounds both the provisioning goroutine's own
// context (sshprovision.Provisioner.Provision aborts once it elapses) and
// how long handleGetSSHNodeProvision waits for enrollment before
// reporting failed, the same dual role nodeProvisionTimeoutEnv plays for
// the cloud path.
const sshNodeProvisionTimeoutEnv = "APP_SSH_NODE_PROVISION_TIMEOUT"

const defaultSSHNodeProvisionTimeout = 10 * time.Minute

func sshNodeProvisionTimeout() time.Duration {
	return envDurationOr(sshNodeProvisionTimeoutEnv, defaultSSHNodeProvisionTimeout)
}

// SSHProvisioner is the surface *sshprovision.Provisioner satisfies,
// narrowed to what this package calls: a seam for this package's own
// tests to inject a fake that never dials a real network, the same
// "consumer-defined interface" shape NodeProvisioner already establishes
// for the cloud path.
type SSHProvisioner interface {
	Provision(ctx context.Context, creds sshprovision.Credentials, params sshprovision.InstallParams, onEvent func(sshprovision.Event)) (sshprovision.DetectedHost, error)
	ScanHostKeys(ctx context.Context, host string, port int) ([]sshprovision.HostKey, error)
}

// SSHNodeProvisionStore is the store surface the SSH node provisioning
// handlers need.
type SSHNodeProvisionStore interface {
	SaveSSHNodeProvision(ctx context.Context, p store.SSHNodeProvision) error
	GetSSHNodeProvision(ctx context.Context, id string) (store.SSHNodeProvision, error)
	ListSSHNodeProvisions(ctx context.Context) ([]store.SSHNodeProvision, error)
	UpdateSSHNodeProvisionProgress(ctx context.Context, id, status, detectedOS, detectedArch, log, nodeID, failureReason string, updatedAt time.Time) error
}

// sshNodeProvisionResource is the wire shape for an SSH node provision.
// Deliberately no host/username/auth fields: the credential is never
// stored past the one provisioning call, so there is nothing to echo
// back even on the create response.
type sshNodeProvisionResource struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Role          string `json:"role"`
	Status        string `json:"status"`
	DetectedOS    string `json:"detected_os,omitempty"`
	DetectedArch  string `json:"detected_arch,omitempty"`
	NodeID        string `json:"node_id,omitempty"`
	FailureReason string `json:"failure_reason,omitempty"`
	Log           string `json:"log,omitempty"`
	// HostKeyFingerprint is the pinned SHA256 host key; empty means the check was skipped.
	HostKeyFingerprint string    `json:"host_key_fingerprint,omitempty"`
	HostKeyVerified    bool      `json:"host_key_verified"`
	Warnings           []string  `json:"warnings,omitempty"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

func toSSHNodeProvisionResource(p store.SSHNodeProvision) sshNodeProvisionResource {
	return sshNodeProvisionResource{
		ID: p.ID, Name: p.Name, Role: p.Role, Status: p.Status,
		DetectedOS: p.DetectedOS, DetectedArch: p.DetectedArch, NodeID: p.NodeID,
		FailureReason: p.FailureReason, Log: p.Log,
		HostKeyFingerprint: p.HostKeyFingerprint, HostKeyVerified: p.HostKeyFingerprint != "",
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
}

// sshInsecureHostKeyWarning is returned and audited whenever an operator skips host key verification.
const sshInsecureHostKeyWarning = "host key verification was skipped: a machine in the middle of this connection could capture the SSH credential and the join token"

// createSSHNodeProvisionAuthRequest is one of two credential shapes: a
// private key (optionally passphrase-protected) or a password. Neither
// is ever written to ssh_node_provisions or logged; both are held only
// for the lifetime of the background provisioning goroutine this
// request starts.
type createSSHNodeProvisionAuthRequest struct {
	Type       string `json:"type"` // "key" or "password"
	PrivateKey string `json:"private_key,omitempty"`
	Passphrase string `json:"passphrase,omitempty"`
	Password   string `json:"password,omitempty"`
}

type createSSHNodeProvisionRequest struct {
	Host     string                            `json:"host"`
	Port     int                               `json:"port,omitempty"`
	Username string                            `json:"username"`
	Auth     createSSHNodeProvisionAuthRequest `json:"auth"`
	Name     string                            `json:"name"`
	// Role is general or build. Empty defaults to general.
	Role string `json:"role,omitempty"`
	// ControlPlaneAddr is the host:port the adopted machine dials to
	// reach this control plane's agent gRPC listener, the same field
	// createNodeProvisionRequest already requires for the same reason
	// (see its own doc comment).
	ControlPlaneAddr string `json:"control_plane_addr"`
	// HostKeyFingerprint is the server's SHA256 host key fingerprint, as the
	// preflight returned it or ssh-keygen -l prints it. Required unless
	// InsecureSkipHostKeyCheck is set.
	HostKeyFingerprint       string `json:"host_key_fingerprint,omitempty"`
	InsecureSkipHostKeyCheck bool   `json:"insecure_skip_host_key_check,omitempty"`
}

// hostKeyPolicy validates the host key fields, returning the normalized
// fingerprint or an operator-facing validation message.
func (req createSSHNodeProvisionRequest) hostKeyPolicy() (string, string) {
	if req.InsecureSkipHostKeyCheck {
		if req.HostKeyFingerprint != "" {
			return "", "host_key_fingerprint and insecure_skip_host_key_check are mutually exclusive"
		}
		return "", ""
	}
	if req.HostKeyFingerprint == "" {
		return "", "host_key_fingerprint is required: call POST /api/v1/nodes/ssh-provision/preflight, confirm the fingerprint with the server, and send it back (or set insecure_skip_host_key_check)"
	}
	fp, ok := sshprovision.NormalizeFingerprint(req.HostKeyFingerprint)
	if !ok {
		return "", "host_key_fingerprint must be SHA256:... as ssh-keygen -l prints it"
	}
	return fp, ""
}

// credentials builds the sshprovision.Credentials this request describes,
// or an operator-facing validation message.
func (req createSSHNodeProvisionRequest) credentials() (sshprovision.Credentials, string) {
	creds := sshprovision.Credentials{Host: req.Host, Port: req.Port, Username: req.Username}
	switch req.Auth.Type {
	case string(sshprovision.AuthKey):
		if req.Auth.PrivateKey == "" {
			return sshprovision.Credentials{}, "auth.private_key is required for key auth"
		}
		creds.Auth = sshprovision.AuthKey
		creds.PrivateKey = req.Auth.PrivateKey
		creds.Passphrase = req.Auth.Passphrase
	case string(sshprovision.AuthPassword):
		if req.Auth.Password == "" {
			return sshprovision.Credentials{}, "auth.password is required for password auth"
		}
		creds.Auth = sshprovision.AuthPassword
		creds.Password = req.Auth.Password
	default:
		return sshprovision.Credentials{}, `auth.type must be "key" or "password"`
	}
	return creds, ""
}

// handleCreateSSHNodeProvision handles POST /api/v1/nodes/ssh-provision:
// adopts a machine the operator already has by dialing it over SSH and
// installing the node agent there, the SSH-driven counterpart to
// handleCreateNodeProvision's cloud-VM path. Mints a join token through
// the same code path both other enrollment routes use, records an
// ssh_node_provisions row, and returns immediately (201): the actual SSH
// session runs in a background goroutine a caller polls via
// handleGetSSHNodeProvision, the same "create returns fast, poll for
// progress" shape handleCreateNodeProvision already establishes.
func (rt *Router) handleCreateSSHNodeProvision(w http.ResponseWriter, r *http.Request) {
	var req createSSHNodeProvisionRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if req.Host == "" {
		writeError(w, http.StatusBadRequest, "host is required")
		return
	}
	if req.Username == "" {
		writeError(w, http.StatusBadRequest, "username is required")
		return
	}
	if msg := bareHostProblem("host", req.Host); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if strings.ContainsAny(req.Username, " \t\r\n:/") {
		writeError(w, http.StatusBadRequest, "username cannot contain spaces, \":\" or \"/\": enter only the login name")
		return
	}
	if req.Port < 0 || req.Port > 65535 {
		writeError(w, http.StatusBadRequest, "port must be between 1 and 65535")
		return
	}
	if !controlPlaneAddrRe.MatchString(req.ControlPlaneAddr) {
		writeError(w, http.StatusBadRequest, "control_plane_addr must be host:port")
		return
	}
	if !nodeProvisionNameRe.MatchString(req.Name) {
		writeError(w, http.StatusBadRequest, "name must start with a lowercase letter and contain only lowercase letters, digits and hyphens")
		return
	}
	role, msg := normalizeNodeRole(req.Role)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	creds, msg := req.credentials()
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	fingerprint, msg := req.hostKeyPolicy()
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	creds.HostKeyFingerprint = fingerprint
	creds.InsecureSkipHostKeyCheck = req.InsecureSkipHostKeyCheck

	rec, params, err := rt.prepareSSHProvision(r.Context(), req.Name, role, fingerprint, req.ControlPlaneAddr)
	if errors.Is(err, errSSHNameTaken) {
		writeError(w, http.StatusConflict, "a node or an in-progress provision already uses this name")
		return
	}
	if err != nil {
		rt.internalError(w, "api: ssh node provision: prepare failed", err)
		return
	}
	id := rec.ID
	go rt.runSSHNodeProvision(id, creds, params) //nolint:gosec // deliberate: the request context is gone by the time this goroutine finishes, runSSHNodeProvision derives its own bounded context (sshNodeProvisionTimeout) instead

	rt.logger.Info("api: ssh node provision created", slog.String("provision_id", id), slog.String("name", req.Name))
	resp := toSSHNodeProvisionResource(rec)
	if req.InsecureSkipHostKeyCheck {
		rt.logger.Warn("api: ssh node provision skips host key verification", slog.String("provision_id", id), slog.String("name", req.Name))
		rt.auditSSHHostKeySkipped(r, id)
		resp.Warnings = []string{sshInsecureHostKeyWarning}
	}
	writeJSON(w, http.StatusCreated, resp)
}

var errSSHNameTaken = errors.New("api: ssh node provision: name already in use")

// prepareSSHProvision mints the join token, saves the progress row and builds the install
// parameters. The manual route and the provider adoption share it so both show up the same way.
func (rt *Router) prepareSSHProvision(ctx context.Context, name, role, fingerprint, controlPlaneAddr string) (store.SSHNodeProvision, sshprovision.InstallParams, error) {
	taken, err := rt.nodeNameTaken(ctx, name)
	if err != nil {
		return store.SSHNodeProvision{}, sshprovision.InstallParams{}, fmt.Errorf("check name collision: %w", err)
	}
	if taken {
		return store.SSHNodeProvision{}, sshprovision.InstallParams{}, errSSHNameTaken
	}
	token, err := rt.mintNodeJoinToken(ctx, sshNodeProvisionJoinTokenTTL)
	if err != nil {
		return store.SSHNodeProvision{}, sshprovision.InstallParams{}, fmt.Errorf("mint join token: %w", err)
	}
	id, err := randomSSHNodeProvisionID()
	if err != nil {
		return store.SSHNodeProvision{}, sshprovision.InstallParams{}, err
	}
	now := time.Now()
	rec := store.SSHNodeProvision{
		ID: id, Name: name, Role: role, HostKeyFingerprint: fingerprint,
		Status: store.SSHNodeProvisionStatusConnecting, CreatedAt: now, UpdatedAt: now,
	}
	if err := rt.sshProvisions.SaveSSHNodeProvision(ctx, rec); err != nil {
		return store.SSHNodeProvision{}, sshprovision.InstallParams{}, fmt.Errorf("save: %w", err)
	}
	params := sshprovision.InstallParams{
		ControlPlaneAddr: controlPlaneAddr,
		JoinToken:        token.plaintext,
		CAFingerprint:    rt.agentCAFingerprint,
		NodeName:         name,
		AgentImage:       registrypin.Apply(sshProvisionAgentImage(rt.brand.AgentName()), rt.registryMirrorPrefix(ctx)),
		MeshEnabled:      rt.mesh != nil,
		MirrorFallbacks:  rt.registryMirrorFallbacks(ctx),
	}
	return rec, params, nil
}

// auditSSHHostKeySkipped writes a dedicated audit row so an insecure
// provision stands out from the ordinary request row next to it.
func (rt *Router) auditSSHHostKeySkipped(r *http.Request, provisionID string) {
	a := rt.accessActor(r)
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: ssh host key audit id failed", slog.String("error", err.Error()))
		return
	}
	entry := store.AuditEntry{
		ID: id, ActorType: a.kind, ActorID: a.id, ActorName: a.name,
		Ability: AbilityRoot, Method: r.Method, Path: r.URL.Path + "#" + provisionID, StatusCode: http.StatusCreated,
		RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action:     store.AuditActionSSHProvisionHostKeySkipped,
	}
	if err := rt.auditLog.SaveAuditEntry(r.Context(), entry); err != nil {
		rt.logger.Warn("api: ssh host key audit save failed", slog.String("error", err.Error()), slog.String("provision_id", provisionID))
	}
}

type sshProvisionPreflightRequest struct {
	Host string `json:"host"`
	Port int    `json:"port,omitempty"`
}

type sshHostKeyResource struct {
	Type        string `json:"type"`
	Fingerprint string `json:"fingerprint"`
}

type sshProvisionPreflightResource struct {
	Host     string               `json:"host"`
	Port     int                  `json:"port"`
	HostKeys []sshHostKeyResource `json:"host_keys"`
}

// sshPreflightTimeout caps the whole multi-handshake scan, not each dial.
const sshPreflightTimeout = 45 * time.Second

// handleSSHProvisionPreflight handles POST /api/v1/nodes/ssh-provision/preflight:
// reads the server's host keys without authenticating, so the operator can
// confirm a fingerprint before any credential leaves the control plane.
func (rt *Router) handleSSHProvisionPreflight(w http.ResponseWriter, r *http.Request) {
	var req sshProvisionPreflightRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if req.Host == "" {
		writeError(w, http.StatusBadRequest, "host is required")
		return
	}
	if msg := bareHostProblem("host", req.Host); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if req.Port == 0 {
		req.Port = 22
	}
	if req.Port < 1 || req.Port > 65535 {
		writeError(w, http.StatusBadRequest, "port must be between 1 and 65535")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), sshPreflightTimeout)
	defer cancel()
	keys, err := rt.sshProvisionerOrDefault().ScanHostKeys(ctx, req.Host, req.Port)
	if err != nil {
		rt.logger.Warn("api: ssh provision preflight failed", slog.String("host", req.Host), slog.String("error", err.Error()))
		writeError(w, http.StatusBadGateway, sshPreflightMessage(err))
		return
	}
	out := sshProvisionPreflightResource{Host: req.Host, Port: req.Port, HostKeys: make([]sshHostKeyResource, 0, len(keys))}
	for _, k := range keys {
		out.HostKeys = append(out.HostKeys, sshHostKeyResource{Type: k.Type, Fingerprint: k.Fingerprint})
	}
	writeJSON(w, http.StatusOK, out)
}

// sshPreflightMessage names the cause without the raw dial text, which carries resolved addresses.
func sshPreflightMessage(err error) string {
	var dnsErr *net.DNSError
	var netErr net.Error
	switch {
	case errors.As(err, &dnsErr):
		return "the host name could not be resolved. Check the spelling, or enter the server's IP address."
	case errors.Is(err, syscall.ECONNREFUSED):
		return "the server refused the connection. Check that SSH is running and that the port is correct."
	case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()):
		return "the server did not answer in time. Check the address, the port and any firewall in between."
	case errors.Is(err, syscall.EHOSTUNREACH) || errors.Is(err, syscall.ENETUNREACH):
		return "the server is not reachable from the control plane. Check the address and the network route."
	default:
		return "could not read an SSH host key from the server. Check that this port speaks SSH."
	}
}

func (rt *Router) sshProvisionerOrDefault() SSHProvisioner {
	if rt.sshProvisioner != nil {
		return rt.sshProvisioner
	}
	return sshprovision.New(rt.brand.AgentName(), rt.brand.Name)
}

// runSSHNodeProvision runs the SSH install in the background: creds live
// only on this goroutine's stack for its own lifetime, never reaching
// the store or a log line. Bounded by sshNodeProvisionTimeout via its own
// context rather than the request's (which is already gone by the time
// this runs), so a stuck remote command can't leak the goroutine
// forever.
func (rt *Router) runSSHNodeProvision(id string, creds sshprovision.Credentials, params sshprovision.InstallParams) {
	rt.runSSHNodeProvisionCtx(context.Background(), id, creds, params)
}

// runSSHNodeProvisionCtx is runSSHNodeProvision bounded by a parent that may cancel the install.
func (rt *Router) runSSHNodeProvisionCtx(parent context.Context, id string, creds sshprovision.Credentials, params sshprovision.InstallParams) {
	ctx, cancel := context.WithTimeout(parent, sshNodeProvisionTimeout())
	defer cancel()

	var log logAccumulator
	defer safego.RecoverThen("ssh node provision", func() {
		log.add("failed: " + panicRunMessage)
		rt.updateSSHNodeProvision(context.Background(), id, store.SSHNodeProvisionStatusFailed, "", "", log.String(), "", panicRunMessage)
	})
	provisioner := rt.sshProvisionerOrDefault()

	host, err := provisioner.Provision(ctx, creds, params, func(e sshprovision.Event) {
		log.add(string(e.Step) + ": " + e.Message)
		status := store.SSHNodeProvisionStatusInstalling
		switch e.Step {
		case sshprovision.StepConnect:
			status = store.SSHNodeProvisionStatusConnecting
		case sshprovision.StepDetect, sshprovision.StepPrereqs:
			status = store.SSHNodeProvisionStatusDetecting
		}
		// StepDone stays Installing here (no DetectedHost yet); Enrolling
		// is set exactly once below, with the real host, to avoid a
		// window where a reader sees Enrolling with blank detected_os/arch.
		rt.updateSSHNodeProvision(ctx, id, status, "", "", log.String(), "", "")
	})

	if err != nil {
		log.add("failed: " + err.Error())
		rt.recordSSHHostKeyMismatch(context.Background(), id, err)
		rt.updateSSHNodeProvision(context.Background(), id, store.SSHNodeProvisionStatusFailed, host.OS, host.Arch, log.String(), "", err.Error())
		return
	}
	rt.updateSSHNodeProvision(context.Background(), id, store.SSHNodeProvisionStatusEnrolling, host.OS, host.Arch, log.String(), "", "")
}

// updateSSHNodeProvision persists a progress write, logging (not
// panicking or blocking the goroutine on) a failure: this runs from a
// background goroutine with nothing else to report a store error to.
func (rt *Router) updateSSHNodeProvision(ctx context.Context, id, status, detectedOS, detectedArch, log, nodeID, failureReason string) {
	if err := rt.sshProvisions.UpdateSSHNodeProvisionProgress(ctx, id, status, detectedOS, detectedArch, log, nodeID, failureReason, time.Now()); err != nil {
		rt.logger.Error("api: ssh node provision: update progress failed", slog.String("provision_id", id), slog.String("error", err.Error()))
	}
}

// logAccumulator collects sshprovision.Event messages into one
// newline-joined log a store row's Log column holds in full each write
// (store.SSHNodeProvision.Log's own doc comment explains why replace,
// not append, is safe here): the provisioning goroutine is this value's
// only writer for the whole request, so no mutex is needed either.
type logAccumulator struct {
	lines []string
}

func (l *logAccumulator) add(line string) { l.lines = append(l.lines, line) }

func (l *logAccumulator) String() string {
	out := ""
	for i, line := range l.lines {
		if i > 0 {
			out += "\n"
		}
		out += line
	}
	return out
}

// sshProvisionAgentImage is the agent image matching this build. It does not
// reuse internal/provision, which SSH provisioning must not depend on.
func sshProvisionAgentImage(agentName string) string {
	return "ghcr.io/glincker/" + agentName + ":" + version.ImageTag(version.Version)
}

// handleListSSHNodeProvisions handles GET /api/v1/nodes/ssh-provisions:
// every SSH provision. Unfinished rows are refreshed first, so an install
// cut off by a restart times out here instead of showing as running.
func (rt *Router) handleListSSHNodeProvisions(w http.ResponseWriter, r *http.Request) {
	provisions, err := rt.sshProvisions.ListSSHNodeProvisions(r.Context())
	if err != nil {
		rt.internalError(w, "api: list ssh node provisions failed", err)
		return
	}
	out := make([]sshNodeProvisionResource, 0, len(provisions))
	for _, p := range provisions {
		if p.Status != store.SSHNodeProvisionStatusReady && p.Status != store.SSHNodeProvisionStatusFailed {
			p = rt.refreshSSHNodeProvision(r.Context(), p)
		}
		out = append(out, toSSHNodeProvisionResource(p))
	}
	writeJSON(w, http.StatusOK, out)
}

// handleGetSSHNodeProvision handles GET /api/v1/nodes/ssh-provisions/{id}:
// checks the node registry for the expected enrollment by name before
// returning, the same live-refresh shape handleGetNodeProvision uses,
// simplified since there is no provider API to also poll here: the
// install's own status/log is already kept current by the background
// goroutine's own writes (runSSHNodeProvision), this only adds the
// "has it actually enrolled yet" check that goroutine has no way to see.
func (rt *Router) handleGetSSHNodeProvision(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	p, err := rt.sshProvisions.GetSSHNodeProvision(r.Context(), id)
	if errors.Is(err, store.ErrSSHNodeProvisionNotFound) {
		writeError(w, http.StatusNotFound, "ssh node provision not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: get ssh node provision failed", err, slog.String("provision_id", id))
		return
	}

	if p.Status == store.SSHNodeProvisionStatusReady || p.Status == store.SSHNodeProvisionStatusFailed {
		writeJSON(w, http.StatusOK, toSSHNodeProvisionResource(p))
		return
	}

	updated := rt.refreshSSHNodeProvision(r.Context(), p)
	writeJSON(w, http.StatusOK, toSSHNodeProvisionResource(updated))
}

// refreshSSHNodeProvision checks whether a node named p.Name has
// enrolled yet, applying p.Role the same way refreshNodeProvision does
// (enrollment itself always starts a node as a plain app node, with no
// way to carry an operator's chosen role through the join-token
// exchange). Past sshNodeProvisionTimeout with no match, marks failed;
// otherwise returns p unchanged (the background goroutine's own writes
// already keep its status/log current while it's still running).
func (rt *Router) refreshSSHNodeProvision(ctx context.Context, p store.SSHNodeProvision) store.SSHNodeProvision {
	nodes, err := rt.nodes.ListNodes(ctx)
	if err != nil {
		rt.logger.Warn("api: ssh node provision: list nodes failed", slog.String("provision_id", p.ID), slog.String("error", err.Error()))
		return p
	}
	if n, ok := findProvisionedNode(nodes, p.Name, p.CreatedAt); ok {
		acceptsApp, acceptsBuild := p.Role != "build", p.Role == "build"
		if werr := rt.nodes.UpdateNodeWorkloads(ctx, n.ID, acceptsApp, acceptsBuild); werr != nil {
			rt.logger.Error("api: ssh node provision: apply role to node failed", slog.String("provision_id", p.ID), slog.String("node_id", n.ID), slog.String("error", werr.Error()))
		}
		return rt.saveSSHNodeProvisionUpdate(ctx, p, store.SSHNodeProvisionStatusReady, n.ID, p.FailureReason)
	}

	if p.Status != store.SSHNodeProvisionStatusFailed && time.Since(p.CreatedAt) > sshNodeProvisionTimeout() {
		return rt.saveSSHNodeProvisionUpdate(ctx, p, store.SSHNodeProvisionStatusFailed, "", "timed out waiting for the node to enroll")
	}
	return p
}

func (rt *Router) saveSSHNodeProvisionUpdate(ctx context.Context, p store.SSHNodeProvision, status, nodeID, failureReason string) store.SSHNodeProvision {
	if status == p.Status && nodeID == p.NodeID && failureReason == p.FailureReason {
		return p
	}
	now := time.Now()
	if err := rt.sshProvisions.UpdateSSHNodeProvisionProgress(ctx, p.ID, status, p.DetectedOS, p.DetectedArch, p.Log, nodeID, failureReason, now); err != nil {
		rt.logger.Error("api: ssh node provision: update status failed", slog.String("provision_id", p.ID), slog.String("error", err.Error()))
		return p
	}
	p.Status, p.NodeID, p.FailureReason, p.UpdatedAt = status, nodeID, failureReason, now
	return p
}

// findProvisionedNode matches by name like findNodeByName but ignores nodes that existed before the provision started, so a same-named older node is never adopted.
func findProvisionedNode(nodes []store.Node, name string, since time.Time) (store.Node, bool) {
	for _, n := range nodes {
		if n.Name == name && !n.CreatedAt.Before(since) {
			return n, true
		}
	}
	return store.Node{}, false
}

// findNodeByName returns the first node in nodes named name. Both
// NodeProvision and SSHNodeProvision correlate to the real store.Node
// they produce purely by Name (their own doc comments explain why), so
// both live-enrollment checks (this file's refreshSSHNodeProvision and
// node_provision.go's refreshNodeProvision) share this lookup.
func findNodeByName(nodes []store.Node, name string) (store.Node, bool) {
	for _, n := range nodes {
		if n.Name == name {
			return n, true
		}
	}
	return store.Node{}, false
}

// randomSSHNodeProvisionID mirrors randomNodeProvisionID's exact shape.
func randomSSHNodeProvisionID() (string, error) {
	buf := make([]byte, 9)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("api: generate ssh node provision id: %w", err)
	}
	return "sshp_" + base64.RawURLEncoding.EncodeToString(buf), nil
}

// registryMirrorPrefix reads the live mirror setting, falling back to env then empty.
func (rt *Router) registryMirrorPrefix(ctx context.Context) string {
	return rt.imageSettings().String(ctx, runtimesettings.KeyRegistryMirrorPrefix)
}

// registryMirrorFallbacks reads the live ordered fallback registries for agent image pulls.
func (rt *Router) registryMirrorFallbacks(ctx context.Context) []string {
	return rt.imageSettings().List(ctx, runtimesettings.KeyRegistryMirrorFallbacks)
}
