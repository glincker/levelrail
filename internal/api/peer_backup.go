package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/diskguard"
	"github.com/glincker/levelrail/internal/peerbackup"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	envPeerCodeTTLMinutes = "APP_PEER_PAIR_CODE_TTL_MINUTES"
	envPeerPairPerMinute  = "APP_PEER_PAIR_PER_MINUTE"
	envPeerUploadIdleSecs = "APP_PEER_UPLOAD_IDLE_SECONDS"

	peerPairPath     = "/api/v1/peer-backups/pair"
	peerClientPrefix = "peer-"
	peerRemoteDir    = "backups"
)

type peerBackupStore interface {
	CreatePeerPairingCode(ctx context.Context, codeHash string, expiresAt time.Time) error
	RedeemPeerPairingCode(ctx context.Context, codeHash string, c store.PeerBackupClient, now time.Time) error
	GetPeerBackupClient(ctx context.Context, id string) (store.PeerBackupClient, error)
	ListPeerBackupClients(ctx context.Context) ([]store.PeerBackupClient, error)
	DeletePeerBackupClient(ctx context.Context, id string) error
}

type peerCodeRequest struct {
	// URL is how the other instance reaches this one; defaults to the configured dashboard URL.
	URL string `json:"url,omitempty"`
}

type peerCodeResponse struct {
	Code      string    `json:"code"`
	ExpiresAt time.Time `json:"expires_at"`
}

type peerRedeemRequest struct {
	Secret string `json:"secret"`
	Name   string `json:"name"`
}

type peerCredential struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type peerClientResource struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	CreatedAt string `json:"created_at"`
}

type pairPeerTargetRequest struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

func peerHash(s string) string {
	// ref: a73d41494dd3
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func peerRandom() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("api: peer backup: random: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func (rt *Router) peerStore(w http.ResponseWriter) (peerBackupStore, bool) {
	ps, ok := rt.backupTargets.(peerBackupStore)
	if !ok || rt.dataDir == "" {
		writeError(w, http.StatusNotImplemented, "this instance cannot receive peer backups")
		return nil, false
	}
	return ps, true
}

func (rt *Router) peerDir(id string) string {
	return filepath.Join(rt.dataDir, "peer-backups", id)
}

// auditPeer records who opened, used or closed access to this server's disk.
func (rt *Router) auditPeer(r *http.Request, action, subject string, status int) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: peer backup audit id failed", slog.String("error", err.Error()))
		return
	}
	a := rt.accessActor(r)
	entry := store.AuditEntry{
		ID: id, ActorType: a.kind, ActorID: a.id, ActorName: a.name, Ability: AbilityRoot,
		Method: r.Method, Path: r.URL.Path + " (" + subject + ")", StatusCode: status, RemoteAddr: clientIP(r),
		CreatedAt: store.FormatAuditTime(time.Now()), ClientKind: clientKindFromUserAgent(r.UserAgent()), Action: action,
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: peer backup audit save failed", slog.String("error", err.Error()))
		return
	}
	rt.emitAuditEvent(entry)
}

// handleCreatePeerBackupCode handles POST /api/v1/peer-backups/codes: a single use code another
// instance redeems to store backups here. Root only.
func (rt *Router) handleCreatePeerBackupCode(w http.ResponseWriter, r *http.Request) {
	ps, ok := rt.peerStore(w)
	if !ok {
		return
	}
	var req peerCodeRequest
	if !decodeReq(w, r, &req) {
		return
	}
	base := strings.TrimRight(strings.TrimSpace(req.URL), "/")
	if base == "" {
		base = strings.TrimRight(rt.dashboardURL(), "/")
	}
	if err := peerbackup.CheckURL(base); err != nil {
		writeError(w, http.StatusBadRequest, "url is how the other server reaches this one: "+err.Error())
		return
	}
	if err := validateWebDAVTarget(r.Context(), "peer", base, "", ""); err != nil {
		writeError(w, http.StatusBadRequest, "url must be the https address the other server uses to reach this one: "+err.Error())
		return
	}
	secret, err := peerRandom()
	if err != nil {
		rt.internalError(w, "api: peer backup code: generate failed", err)
		return
	}
	expires := time.Now().Add(time.Duration(envInt(envPeerCodeTTLMinutes, 15)) * time.Minute).UTC()
	if err := ps.CreatePeerPairingCode(r.Context(), peerHash(secret), expires); err != nil {
		rt.internalError(w, "api: peer backup code: save failed", err)
		return
	}
	rt.auditPeer(r, "peer_backup.code_create", base, http.StatusCreated)
	writeJSON(w, http.StatusCreated, peerCodeResponse{Code: peerbackup.Code{URL: base, Secret: secret}.Encode(), ExpiresAt: expires})
}

// handleRedeemPeerBackupCode handles POST /api/v1/peer-backups/pair: trades a single use pairing code
// for a storage only credential. Unauthenticated, the code is the credential.
func (rt *Router) handleRedeemPeerBackupCode(w http.ResponseWriter, r *http.Request) {
	ps, ok := rt.peerStore(w)
	if !ok {
		return
	}
	if allowed, retry := allowAll(limiterCheck{rt.peerPair, "ip:" + clientIP(r)}); !allowed {
		writeRateLimited(w, retry)
		return
	}
	var req peerRedeemRequest
	if !decodeReqLimit(w, r, &req, 4<<10) {
		return
	}
	id, err := randomBackupTargetID()
	if err != nil {
		rt.internalError(w, "api: peer pair: generate id failed", err)
		return
	}
	password, err := peerRandom()
	if err != nil {
		rt.internalError(w, "api: peer pair: generate secret failed", err)
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || len(name) > 100 {
		name = "unnamed server"
	}
	client := store.PeerBackupClient{ID: peerClientPrefix + id, Name: name, SecretHash: peerHash(password), CreatedAt: time.Now().UTC().Format(time.RFC3339)}
	err = ps.RedeemPeerPairingCode(r.Context(), peerHash(req.Secret), client, time.Now())
	if errors.Is(err, store.ErrPeerPairingCodeInvalid) {
		rt.auditPeer(r, "peer_backup.redeem", name, http.StatusUnauthorized)
		writeError(w, http.StatusUnauthorized, "pairing code is invalid, used or expired")
		return
	}
	if err != nil {
		rt.internalError(w, "api: peer pair failed", err)
		return
	}
	rt.auditPeer(r, "peer_backup.redeem", client.ID+" "+client.Name, http.StatusCreated)
	writeJSON(w, http.StatusCreated, peerCredential{Username: client.ID, Password: password})
}

// handleListPeerBackupClients handles GET /api/v1/peer-backups/clients. Root only.
func (rt *Router) handleListPeerBackupClients(w http.ResponseWriter, r *http.Request) {
	ps, ok := rt.peerStore(w)
	if !ok {
		return
	}
	clients, err := ps.ListPeerBackupClients(r.Context())
	if err != nil {
		rt.internalError(w, "api: list peer backup clients failed", err)
		return
	}
	out := make([]peerClientResource, 0, len(clients))
	for _, c := range clients {
		out = append(out, peerClientResource{ID: c.ID, Name: c.Name, CreatedAt: c.CreatedAt})
	}
	writeJSON(w, http.StatusOK, out)
}

// handleDeletePeerBackupClient handles DELETE /api/v1/peer-backups/clients/{id}. Root only.
// With ?delete_files=true the files that server stored are removed too.
func (rt *Router) handleDeletePeerBackupClient(w http.ResponseWriter, r *http.Request) {
	ps, ok := rt.peerStore(w)
	if !ok {
		return
	}
	id := r.PathValue("id")
	err := ps.DeletePeerBackupClient(r.Context(), id)
	if errors.Is(err, store.ErrPeerBackupClientNotFound) {
		writeError(w, http.StatusNotFound, "peer not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: delete peer backup client failed", err)
		return
	}
	subject := id
	// id matched a stored row, so it is one this server generated and safe to use as a directory name.
	if r.URL.Query().Get("delete_files") == "true" {
		subject += " delete_files"
		if err := os.RemoveAll(rt.peerDir(id)); err != nil {
			rt.auditPeer(r, "peer_backup.revoke", subject, http.StatusInternalServerError)
			rt.internalError(w, "api: delete peer backup files failed", err, slog.String("id", id))
			return
		}
	}
	rt.auditPeer(r, "peer_backup.revoke", subject, http.StatusNoContent)
	w.WriteHeader(http.StatusNoContent)
}

// handlePeerBackupFiles serves a peer's own files. The directory comes from the credential, never from the URL.
func (rt *Router) handlePeerBackupFiles(w http.ResponseWriter, r *http.Request) {
	ps, ok := rt.peerStore(w)
	if !ok {
		return
	}
	user, pass, _ := r.BasicAuth()
	client, err := ps.GetPeerBackupClient(r.Context(), user)
	if err != nil && !errors.Is(err, store.ErrPeerBackupClientNotFound) {
		rt.internalError(w, "api: peer backup files: load client failed", err)
		return
	}
	if err != nil || subtle.ConstantTimeCompare([]byte(client.SecretHash), []byte(peerHash(pass))) != 1 {
		w.Header().Set("WWW-Authenticate", `Basic realm="peer backups"`)
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	peerbackup.Space{
		Dir:     rt.peerDir(client.ID),
		Quota:   int64(rt.runtimeSettings.Limit(r.Context(), runtimesettings.KeyBackupPeerQuotaMiB)) << 20,
		MaxPuts: rt.runtimeSettings.Limit(r.Context(), runtimesettings.KeyBackupPeerMaxPuts),
		Tracker: rt.peerUploads,
		Full: func() error {
			if rt.diskGuard == nil {
				return nil
			}
			return rt.diskGuard.Refuse(diskguard.OpBackup)
		},
		Idle: time.Duration(envInt(envPeerUploadIdleSecs, 60)) * time.Second,
	}.ServeHTTP(w, r)
}

// redeemRemotePeer trades a pairing code for a credential on the receiving instance.
func (rt *Router) redeemRemotePeer(ctx context.Context, code peerbackup.Code, name string) (peerCredential, error) {
	newClient := rt.peerHTTP
	if newClient == nil {
		newClient = backup.PeerHTTPClient
	}
	hc, err := newClient()
	if err != nil {
		return peerCredential{}, err
	}
	body, err := json.Marshal(peerRedeemRequest{Secret: code.Secret, Name: name}) //nolint:gosec // the pairing code is sent to the instance that issued it
	if err != nil {
		return peerCredential{}, fmt.Errorf("api: encode pair request: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, backupTargetTestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, code.URL+peerPairPath, bytes.NewReader(body))
	if err != nil {
		return peerCredential{}, fmt.Errorf("api: build pair request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		return peerCredential{}, fmt.Errorf("could not reach the other server: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusCreated {
		return peerCredential{}, fmt.Errorf("the other server refused the pairing code (%s)", resp.Status)
	}
	var cred peerCredential
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<10)).Decode(&cred); err != nil || cred.Username == "" || cred.Password == "" {
		return peerCredential{}, errors.New("the other server sent an invalid answer")
	}
	return cred, nil
}

// handlePairPeerBackupTarget handles POST /api/v1/backup-targets/pair-peer: the sending side.
// The result is an ordinary webdav target with dump encryption on.
func (rt *Router) handlePairPeerBackupTarget(w http.ResponseWriter, r *http.Request) {
	if rt.backupSecrets == nil {
		writeError(w, http.StatusNotImplemented, "backup targets are not configured on this control plane (no master key set)")
		return
	}
	if !rt.backupKeyAvailable() {
		writeError(w, http.StatusConflict, errNoBackupKey)
		return
	}
	if rt.refuseHiddenTargetWrite(w, r) {
		return
	}
	var req pairPeerTargetRequest
	if !decodeReq(w, r, &req) {
		return
	}
	code, err := peerbackup.Decode(req.Code)
	if err != nil {
		writeError(w, http.StatusBadRequest, "code is not a pairing code with an https address")
		return
	}
	endpoint := code.URL + strings.TrimSuffix(peerbackup.Prefix, "/")
	name := strings.TrimSpace(req.Name)
	if err := validateWebDAVTarget(r.Context(), name, endpoint, peerRemoteDir, ""); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	id, err := randomBackupTargetID()
	if err != nil {
		rt.internalError(w, "api: pair peer target: generate id failed", err)
		return
	}
	cred, err := rt.redeemRemotePeer(r.Context(), code, name)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	target := store.BackupTarget{ID: id, Name: name, Bucket: peerRemoteDir, CreatedAt: time.Now().UTC().Format(time.RFC3339), EncryptDumps: true, Peer: true}
	webDAVStored(&target, endpoint, peerRemoteDir)
	key := store.BackupTargetSecretsKey(id)
	for _, kv := range [][2]string{{"access_key_id", cred.Username}, {"secret_access_key", cred.Password}} {
		if err := rt.backupSecrets.SetValue(r.Context(), key, kv[0], kv[1]); err != nil {
			rt.internalError(w, "api: pair peer target: store credential failed", err, slog.String("id", id))
			return
		}
	}
	if err := rt.backupTargets.SaveBackupTarget(r.Context(), target); err != nil {
		rt.internalError(w, "api: pair peer target: save failed", err, slog.String("id", id))
		return
	}
	writeJSON(w, http.StatusCreated, toBackupTargetResource(target))
}
