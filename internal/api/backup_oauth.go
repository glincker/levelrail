package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const defaultCloudFolder = "backups"

// cloudSession is a sign-in waiting for approval; it lives in memory only.
type cloudSession struct {
	provider, name, folder, targetID string
	clientID, clientSecret, device   string
	expires                          time.Time
}

var cloudSessions = struct {
	sync.Mutex
	m map[string]cloudSession
}{m: map[string]cloudSession{}}

type cloudConnectRequest struct {
	Provider     string `json:"provider"`
	Name         string `json:"name"`
	Folder       string `json:"folder,omitempty"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret,omitempty"`
	// TargetID reconnects an existing target instead of creating one.
	TargetID string `json:"target_id,omitempty"`
}

type cloudConnectStarted struct {
	Session   string `json:"session"`
	URL       string `json:"url"`
	UserCode  string `json:"user_code,omitempty"`
	PasteCode bool   `json:"paste_code"`
	ExpiresIn int    `json:"expires_in"`
}

type cloudConnectFinish struct {
	Code string `json:"code,omitempty"`
}

type cloudConnectStatus struct {
	Status string                `json:"status"`
	Target *backupTargetResource `json:"target,omitempty"`
}

func validCloudFolder(f string) bool {
	// ref: 00f29e1d61ca
	return f != "" && len(f) <= 100 && !strings.ContainsAny(f, "/\\:*?\"<>|\r\n") && f != "." && f != ".."
}

// handleStartCloudConnect starts connecting a cloud drive backup target.
// handleStartCloudConnect handles POST /api/v1/backup-targets/cloud/connect.
func (rt *Router) handleStartCloudConnect(w http.ResponseWriter, r *http.Request) {
	if rt.backupSecrets == nil || rt.backupTargets == nil {
		writeError(w, http.StatusNotImplemented, "backup targets are not configured on this control plane (no master key set)")
		return
	}
	var req cloudConnectRequest
	if !decodeReq(w, r, &req) || rt.refuseHiddenTargetWrite(w, r) {
		return
	}
	if backup.CloudEndpoint(req.Provider) == "" {
		writeError(w, http.StatusBadRequest, "provider must be gdrive, dropbox or onedrive")
		return
	}
	req.ClientID, req.ClientSecret = strings.TrimSpace(req.ClientID), strings.TrimSpace(req.ClientSecret)
	if req.ClientID == "" {
		writeError(w, http.StatusBadRequest, "client_id of your own OAuth app is required")
		return
	}
	if req.ClientSecret == "" {
		if req.Provider != backup.CloudOneDrive {
			writeError(w, http.StatusBadRequest, "client_secret is required for this provider")
			return
		}
		req.ClientSecret = backup.CloudNoSecret
	}
	if req.Folder == "" {
		req.Folder = defaultCloudFolder
	}
	if !validCloudFolder(req.Folder) {
		writeError(w, http.StatusBadRequest, "folder must be a single folder name")
		return
	}
	if req.TargetID != "" {
		t, err := rt.callerBackupTarget(r, req.TargetID)
		if errors.Is(err, store.ErrBackupTargetNotFound) || (err == nil && backup.CloudProvider(t.Endpoint) != req.Provider) {
			writeError(w, http.StatusNotFound, "no such backup target of this provider")
			return
		}
		if err != nil {
			rt.internalError(w, "api: cloud connect: load target failed", err)
			return
		}
	} else if strings.TrimSpace(req.Name) == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	sign, err := backup.StartCloudSignIn(r.Context(), req.Provider, req.ClientID)
	if err != nil {
		writeError(w, http.StatusBadGateway, strings.TrimPrefix(err.Error(), "backup: "))
		return
	}
	ttl := rt.runtimeSettings.Duration(r.Context(), runtimesettings.KeyBackupCloudSignInTTL)
	if sign.ExpiresIn > 0 && sign.ExpiresIn < ttl {
		ttl = sign.ExpiresIn
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		rt.internalError(w, "api: cloud connect: session id failed", err)
		return
	}
	id := hex.EncodeToString(raw)
	cloudSessions.Lock()
	for k, s := range cloudSessions.m {
		if time.Now().After(s.expires) {
			delete(cloudSessions.m, k)
		}
	}
	cloudSessions.m[id] = cloudSession{
		provider: req.Provider, name: strings.TrimSpace(req.Name), folder: req.Folder, targetID: req.TargetID,
		clientID: req.ClientID, clientSecret: req.ClientSecret, device: sign.DeviceCode, expires: time.Now().Add(ttl),
	}
	cloudSessions.Unlock()
	writeJSON(w, http.StatusCreated, cloudConnectStarted{
		Session: id, URL: sign.URL, UserCode: sign.UserCode, PasteCode: req.Provider == backup.CloudDropbox, ExpiresIn: int(ttl.Seconds()),
	})
}

// handleFinishCloudConnect finishes connecting a cloud drive backup target.
// handleFinishCloudConnect handles POST /api/v1/backup-targets/cloud/connect/{session}.
func (rt *Router) handleFinishCloudConnect(w http.ResponseWriter, r *http.Request) {
	if rt.backupSecrets == nil || rt.backupTargets == nil {
		writeError(w, http.StatusNotImplemented, "backup targets are not configured on this control plane (no master key set)")
		return
	}
	var req cloudConnectFinish
	if !decodeReq(w, r, &req) || rt.refuseHiddenTargetWrite(w, r) {
		return
	}
	id := r.PathValue("session")
	cloudSessions.Lock()
	s, ok := cloudSessions.m[id]
	cloudSessions.Unlock()
	if !ok || time.Now().After(s.expires) {
		writeError(w, http.StatusNotFound, "this sign-in expired, start again")
		return
	}
	code := s.device
	if s.provider == backup.CloudDropbox {
		if code = strings.TrimSpace(req.Code); code == "" {
			writeError(w, http.StatusBadRequest, "paste the code Dropbox showed you")
			return
		}
	}
	refresh, err := backup.FinishCloudSignIn(r.Context(), s.provider, s.clientID, s.clientSecret, code)
	if errors.Is(err, backup.ErrCloudPending) {
		writeJSON(w, http.StatusAccepted, cloudConnectStatus{Status: "pending"})
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), "backup: "))
		return
	}
	target, ok := rt.saveCloudTarget(w, r, s, refresh)
	if !ok {
		return
	}
	cloudSessions.Lock()
	delete(cloudSessions.m, id)
	cloudSessions.Unlock()
	rt.recordCloudHealth(r.Context(), target.ID, true)
	out := toBackupTargetResource(target)
	writeJSON(w, http.StatusCreated, cloudConnectStatus{Status: "connected", Target: &out})
}

// saveCloudTarget writes the credentials before the row, like createBackupTarget.
func (rt *Router) saveCloudTarget(w http.ResponseWriter, r *http.Request, s cloudSession, refresh string) (store.BackupTarget, bool) {
	var target store.BackupTarget
	if s.targetID != "" {
		t, err := rt.callerBackupTarget(r, s.targetID)
		if err != nil {
			rt.internalError(w, "api: cloud connect: load target failed", err)
			return target, false
		}
		target = t
	} else {
		id, err := randomBackupTargetID()
		if err != nil {
			rt.internalError(w, "api: cloud connect: generate id failed", err)
			return target, false
		}
		encrypt, ok := rt.resolveCreateEncryption(w, nil)
		if !ok {
			return target, false
		}
		target = store.BackupTarget{
			ID: id, Name: s.name, Provider: store.BackupProviderCustom, Endpoint: backup.CloudEndpoint(s.provider), Bucket: s.folder,
			CreatedAt: time.Now().UTC().Format(time.RFC3339), EncryptDumps: encrypt,
		}
	}
	key := store.BackupTargetSecretsKey(target.ID)
	for name, value := range map[string]string{"access_key_id": s.clientID, "secret_access_key": s.clientSecret, "refresh_token": refresh} {
		if err := rt.backupSecrets.SetValue(r.Context(), key, name, value); err != nil {
			rt.internalError(w, "api: cloud connect: store credential failed", err, slog.String("id", target.ID))
			return target, false
		}
	}
	if s.targetID == "" {
		if err := rt.backupTargets.SaveBackupTarget(r.Context(), target); err != nil {
			rt.internalError(w, "api: cloud connect: save target failed", err, slog.String("id", target.ID))
			return target, false
		}
	}
	return target, true
}

func (rt *Router) saveCloudRefreshToken(ctx context.Context, targetID, refresh string) {
	if rt.backupSecrets == nil {
		return
	}
	if err := rt.backupSecrets.SetValue(ctx, store.BackupTargetSecretsKey(targetID), "refresh_token", refresh); err != nil {
		rt.logger.Error("api: save rotated cloud drive token failed", slog.String("target_id", targetID), slog.String("error", err.Error()))
	}
}
