package api

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/sharemount"
	"github.com/glincker/levelrail/internal/store"
)

// networkShareTestTimeout bounds handleTestNetworkShare's synchronous
// dial, the same shape registryCredentialTestTimeout bounds its own
// synchronous auth check.
const networkShareTestTimeout = 10 * time.Second

// NetworkShareStore is the store surface the network share handlers need.
type NetworkShareStore interface {
	SaveNetworkShare(ctx context.Context, s store.NetworkShare) error
	GetNetworkShare(ctx context.Context, id string) (store.NetworkShare, error)
	GetNetworkShareByName(ctx context.Context, name string) (store.NetworkShare, error)
	ListNetworkShares(ctx context.Context) ([]store.NetworkShare, error)
	UpdateNetworkShare(ctx context.Context, id, name, protocol, host, remotePath, mountOptions, username string) error
	DeleteNetworkShare(ctx context.Context, id string) error
	ListAppShareMounts(ctx context.Context, serviceName string) ([]store.AppShareMount, error)
	ListShareMountsByShare(ctx context.Context, shareID string) ([]store.AppShareMount, error)
	SetAppShareMounts(ctx context.Context, serviceName string, mounts []store.AppShareMount) error
	SetAppShareMountStatus(ctx context.Context, serviceName, name, status, message, checkedAt string) error
}

// NetworkShareSecretsSetter is the surface network share create/update
// needs from internal/secrets.Manager, the same two-method shape
// RegistryCredentialSecretsSetter establishes: SetValue writes a CIFS
// share's password, never read back by any handler in this file.
type NetworkShareSecretsSetter interface {
	SetValue(ctx context.Context, serviceName, envKey, plaintext string) error
}

// networkShareResource is the wire shape for a stored network share.
// Deliberately no password field: accepted only through
// createNetworkShareRequest/updateNetworkShareRequest below and never
// echoed back, the same shape registryCredentialResource establishes.
type networkShareResource struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Protocol     string `json:"protocol"`
	Host         string `json:"host"`
	RemotePath   string `json:"remote_path"`
	MountOptions string `json:"mount_options,omitempty"`
	Username     string `json:"username,omitempty"`
	CreatedAt    string `json:"created_at"`
}

func toNetworkShareResource(s store.NetworkShare) networkShareResource {
	return networkShareResource{
		ID:           s.ID,
		Name:         s.Name,
		Protocol:     s.Protocol,
		Host:         s.Host,
		RemotePath:   s.RemotePath,
		MountOptions: s.MountOptions,
		Username:     s.Username,
		CreatedAt:    s.CreatedAt,
	}
}

// createNetworkShareRequest is handleCreateNetworkShare's request body:
// networkShareResource's fields plus the write-only Password field CIFS
// shares use.
type createNetworkShareRequest struct {
	Name         string `json:"name"`
	Protocol     string `json:"protocol"`
	Host         string `json:"host"`
	RemotePath   string `json:"remote_path"`
	MountOptions string `json:"mount_options,omitempty"`
	Username     string `json:"username,omitempty"`
	Password     string `json:"password,omitempty"`
}

// validateNetworkShareFields checks the fields create and update share.
// A CIFS share needs a username and password to authenticate; an NFS
// export authenticates by source IP/export rules on the server side, so
// neither is required there.
func validateNetworkShareFields(name, protocol, host, remotePath, username, password string, requirePassword bool) error {
	if name == "" {
		return errors.New("name is required")
	}
	if protocol != store.NetworkShareProtocolNFS && protocol != store.NetworkShareProtocolCIFS {
		return fmt.Errorf("protocol must be %q or %q", store.NetworkShareProtocolNFS, store.NetworkShareProtocolCIFS)
	}
	if host == "" {
		return errors.New("host is required")
	}
	if remotePath == "" {
		return errors.New("remote_path is required")
	}
	// These land in a comma-separated mount option string.
	if strings.ContainsAny(host, ",/ \n") || strings.ContainsAny(remotePath, ",\n") || strings.ContainsAny(username, ",\n") {
		return errors.New("host, remote_path and username must not contain commas or newlines, and host must be a bare hostname or address")
	}
	if !strings.HasPrefix(remotePath, "/") {
		return errors.New("remote_path must start with /")
	}
	if protocol == store.NetworkShareProtocolCIFS {
		if username == "" {
			return errors.New("username is required for a cifs share")
		}
		if requirePassword && password == "" {
			return errors.New("password is required for a cifs share")
		}
	}
	return nil
}

// handleListNetworkShares handles GET /api/v1/network-shares.
func (rt *Router) handleListNetworkShares(w http.ResponseWriter, r *http.Request) {
	shares, err := rt.networkShares.ListNetworkShares(r.Context())
	if err != nil {
		rt.internalError(w, "api: list network shares failed", err)
		return
	}
	out := make([]networkShareResource, 0, len(shares))
	for _, s := range shares {
		out = append(out, toNetworkShareResource(s))
	}
	writeJSON(w, http.StatusOK, out)
}

var secretMountOptions = []string{"password", "password2", "pass", "credentials", "cred"}

// validateMountOptions keeps secrets out of options, which GET echoes back.
func validateMountOptions(options string) error {
	for _, part := range strings.Split(options, ",") {
		name, _, _ := strings.Cut(strings.TrimSpace(part), "=")
		if slices.Contains(secretMountOptions, strings.ToLower(name)) || strings.Contains(part, "\n") {
			return fmt.Errorf("mount_options must not set %q, use the password field", name)
		}
	}
	return nil
}

// handleGetNetworkShare handles GET /api/v1/network-shares/{id}.
func (rt *Router) handleGetNetworkShare(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	s, err := rt.networkShares.GetNetworkShare(r.Context(), id)
	if errors.Is(err, store.ErrNetworkShareNotFound) {
		writeError(w, http.StatusNotFound, "network share not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: get network share failed", err, slog.String("id", id))
		return
	}
	writeJSON(w, http.StatusOK, toNetworkShareResource(s))
}

// handleCreateNetworkShare handles POST /api/v1/network-shares.
// AbilityWriteSensitive, the same tier handleCreateRegistryCredential
// requires. The password is written to internal/secrets before the
// store row, not after: an orphaned secret is harmless, a share row with
// no working password behind it is the failure this ordering avoids. An
// NFS share writes no secret at all.
func (rt *Router) handleCreateNetworkShare(w http.ResponseWriter, r *http.Request) {
	var req createNetworkShareRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if err := validateNetworkShareFields(req.Name, req.Protocol, req.Host, req.RemotePath, req.Username, req.Password, true); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := validateMountOptions(req.MountOptions); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Protocol == store.NetworkShareProtocolCIFS && rt.networkShareSecrets == nil {
		writeError(w, http.StatusNotImplemented, "network shares with credentials are not configured on this control plane (no master key set)")
		return
	}

	_, err := rt.networkShares.GetNetworkShareByName(r.Context(), req.Name)
	if err == nil {
		writeError(w, http.StatusConflict, "a network share with this name already exists")
		return
	}
	if !errors.Is(err, store.ErrNetworkShareNotFound) {
		rt.internalError(w, "api: create network share: check existing failed", err, slog.String("name", req.Name))
		return
	}

	id, err := randomNetworkShareID()
	if err != nil {
		rt.internalError(w, "api: create network share: generate id failed", err)
		return
	}

	if req.Protocol == store.NetworkShareProtocolCIFS {
		if err := rt.networkShareSecrets.SetValue(r.Context(), store.NetworkShareSecretsKey(id), "password", req.Password); err != nil {
			rt.internalError(w, "api: create network share: set password failed", err, slog.String("id", id))
			return
		}
	}

	share := store.NetworkShare{
		ID:           id,
		Name:         req.Name,
		Protocol:     req.Protocol,
		Host:         req.Host,
		RemotePath:   req.RemotePath,
		MountOptions: req.MountOptions,
		Username:     req.Username,
		CreatedAt:    time.Now().UTC().Format(time.RFC3339),
	}
	if err := rt.networkShares.SaveNetworkShare(r.Context(), share); err != nil {
		rt.internalError(w, "api: create network share: save failed", err, slog.String("id", id))
		return
	}

	writeJSON(w, http.StatusCreated, toNetworkShareResource(share))
}

// updateNetworkShareRequest is handleUpdateNetworkShare's request body:
// networkShareResource's fields plus an optional Password, the same
// "blank keeps the existing secret, set to rotate it" shape
// updateRegistryCredentialRequest establishes.
type updateNetworkShareRequest struct {
	Name         string `json:"name"`
	Protocol     string `json:"protocol"`
	Host         string `json:"host"`
	RemotePath   string `json:"remote_path"`
	MountOptions string `json:"mount_options,omitempty"`
	Username     string `json:"username,omitempty"`
	Password     string `json:"password,omitempty"`
}

// handleUpdateNetworkShare handles PUT /api/v1/network-shares/{id}:
// AbilityWriteSensitive, same tier as create. A full replace of
// name/protocol/host/remote_path/mount_options/username; a CIFS
// password rotates only when the request includes one.
func (rt *Router) handleUpdateNetworkShare(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	if _, err := rt.networkShares.GetNetworkShare(r.Context(), id); errors.Is(err, store.ErrNetworkShareNotFound) {
		writeError(w, http.StatusNotFound, "network share not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: update network share: load failed", err, slog.String("id", id))
		return
	}

	var req updateNetworkShareRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if err := validateNetworkShareFields(req.Name, req.Protocol, req.Host, req.RemotePath, req.Username, req.Password, false); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := validateMountOptions(req.MountOptions); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if existing, err := rt.networkShares.GetNetworkShareByName(r.Context(), req.Name); err == nil && existing.ID != id {
		writeError(w, http.StatusConflict, "a network share with this name already exists")
		return
	} else if err != nil && !errors.Is(err, store.ErrNetworkShareNotFound) {
		rt.internalError(w, "api: update network share: check existing failed", err, slog.String("name", req.Name))
		return
	}

	if req.Password != "" {
		if rt.networkShareSecrets == nil {
			writeError(w, http.StatusNotImplemented, "network shares with credentials are not configured on this control plane (no master key set)")
			return
		}
		if err := rt.networkShareSecrets.SetValue(r.Context(), store.NetworkShareSecretsKey(id), "password", req.Password); err != nil {
			rt.internalError(w, "api: update network share: set password failed", err, slog.String("id", id))
			return
		}
	}

	if err := rt.networkShares.UpdateNetworkShare(r.Context(), id, req.Name, req.Protocol, req.Host, req.RemotePath, req.MountOptions, req.Username); err != nil {
		if errors.Is(err, store.ErrNetworkShareNotFound) {
			writeError(w, http.StatusNotFound, "network share not found")
			return
		}
		rt.internalError(w, "api: update network share failed", err, slog.String("id", id))
		return
	}

	updated, err := rt.networkShares.GetNetworkShare(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: update network share: reload after update failed", err, slog.String("id", id))
		return
	}
	writeJSON(w, http.StatusOK, toNetworkShareResource(updated))
}

// handleDeleteNetworkShare handles DELETE /api/v1/network-shares/{id}.
// AbilityWriteSensitive, same as create.
//
// Known gap, left honest rather than silently incomplete, the same one
// handleDeleteRegistryCredential's own doc comment flags for that
// resource: internal/secrets.Manager has no delete/revoke operation
// today, so a CIFS share's password remains in the secrets store,
// unreferenced but not actually erased at rest.
func (rt *Router) handleDeleteNetworkShare(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")

	apps, err := rt.shareInUse(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: delete network share: check mounts failed", err, slog.String("id", id))
		return
	}
	if apps != "" {
		writeError(w, http.StatusConflict, "the share is attached to: "+apps+". Detach it first")
		return
	}

	targets, err := rt.shareBackupTargets(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: delete network share: check backup destinations failed", err, slog.String("id", id))
		return
	}
	if targets != "" {
		writeError(w, http.StatusConflict, "the share holds backups for: "+targets+". Delete those destinations first")
		return
	}

	err = rt.networkShares.DeleteNetworkShare(r.Context(), id)
	if errors.Is(err, store.ErrNetworkShareNotFound) {
		writeError(w, http.StatusNotFound, "network share not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: delete network share failed", err, slog.String("id", id))
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// handleTestNetworkShare handles POST /api/v1/network-shares/{id}/test:
// dials the share's host on its protocol's standard port to confirm it
// is reachable before anyone attaches it to an app, the same "verify by
// actually reaching the real endpoint, on demand" shape
// handleTestRegistryCredential establishes. This is a reachability
// check, not an authentication check: it never resolves a CIFS
// password, since a closed port makes any later mount fail regardless
// of whether the credential is correct.
func (rt *Router) handleTestNetworkShare(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	share, err := rt.networkShares.GetNetworkShare(r.Context(), id)
	if errors.Is(err, store.ErrNetworkShareNotFound) {
		writeError(w, http.StatusNotFound, "network share not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: test network share: load failed", err, slog.String("id", id))
		return
	}

	addr := sharemount.Address(share)

	ctx, cancel := context.WithTimeout(r.Context(), networkShareTestTimeout)
	defer cancel()
	conn, err := rt.doctorDialContextOrDefault()(ctx, "tcp", addr)
	if err != nil {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("could not reach %s: %s", addr, err))
		return
	}
	_ = conn.Close()
	w.WriteHeader(http.StatusNoContent)
}

// randomNetworkShareID mirrors randomRegistryCredentialID's exact shape.
func randomNetworkShareID() (string, error) {
	buf := make([]byte, 9)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("api: generate network share id: %w", err)
	}
	return "ns_" + base64.RawURLEncoding.EncodeToString(buf), nil
}

// shareBackupTargets names the backup destinations stored on share id.
func (rt *Router) shareBackupTargets(ctx context.Context, id string) (string, error) {
	targets, err := rt.backupTargets.ListBackupTargets(ctx)
	if err != nil {
		return "", err
	}
	var names []string
	for _, t := range targets {
		if t.Endpoint == store.ShareEndpointScheme+id {
			names = append(names, t.Name)
		}
	}
	return strings.Join(names, ", "), nil
}
