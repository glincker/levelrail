package api

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// backupDraftChecker tests a destination that is not saved yet. backup.TargetTester implements it.
type backupDraftChecker interface {
	CheckDraft(ctx context.Context, dest backup.Destination, allowPrivate bool) backup.CheckReport
}

const msgCheckAddressRefused = "that address is not allowed for a destination"

// handleCheckBackupTarget tests an unsaved destination by writing, reading back and deleting one probe
// object, and stores nothing. Same ability as create, since it takes live keys.
func (rt *Router) handleCheckBackupTarget(w http.ResponseWriter, r *http.Request) {
	// ref: e563520ae120
	checker, ok := rt.backupTargetTester.(backupDraftChecker)
	if !ok {
		writeError(w, http.StatusNotImplemented, "backup target testing is not configured on this control plane (no master key set)")
		return
	}
	// Limited before validation, which already resolves the host name.
	if !rt.allowTargetCheck(r) {
		writeError(w, http.StatusTooManyRequests, "too many destination tests, try again in a minute")
		return
	}
	var req createBackupTargetRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if req.UseConnection == "" && rt.refuseHiddenTargetWrite(w, r) {
		return
	}
	if req.Name == "" {
		req.Name = "check"
	}
	setAuditDetail(w, map[string]string{"provider": req.Provider, "target_host": checkTargetHost(req)})
	if err := validateCreateBackupTargetRequest(r.Context(), req); err != nil {
		writeError(w, http.StatusBadRequest, withoutAddresses(err.Error()))
		return
	}
	dest, ok := rt.draftDestination(w, r, req)
	if !ok {
		return
	}
	allowPrivate := rt.runtimeSettings != nil && rt.runtimeSettings.Bool(r.Context(), runtimesettings.KeyBackupS3AllowPrivate)
	ctx, cancel := context.WithTimeout(r.Context(), backupTargetTestTimeout)
	defer cancel()
	writeJSON(w, http.StatusOK, checker.CheckDraft(ctx, dest, allowPrivate))
}

// draftDestination maps the request onto what create would store, without storing it.
func (rt *Router) draftDestination(w http.ResponseWriter, r *http.Request, req createBackupTargetRequest) (backup.Destination, bool) {
	target := store.BackupTarget{ID: "draft", Provider: req.Provider, Endpoint: req.Endpoint, Region: req.Region, Bucket: req.Bucket}
	dest := backup.Destination{AccessKeyID: req.AccessKeyID, SecretAccessKey: req.SecretAccessKey, CABundle: req.CABundle}
	if req.UseConnection != "" {
		rt.backupTargetKeyMu.Lock()
		defer rt.backupTargetKeyMu.Unlock()
		if !rt.authorizeTargetConnection(w, r, target, req.UseConnection) || rt.refuseHiddenTargetWrite(w, r) {
			return dest, false
		}
		id, secret, err := rt.storageCreds().Borrow(r.Context(), target, req.UseConnection)
		if err != nil {
			rt.internalError(w, "api: check backup target: read connection key failed", err)
			return dest, false
		}
		dest.AccessKeyID, dest.SecretAccessKey = id, secret
	}
	switch req.Provider {
	case backupProviderShare:
		shareID, ok := rt.resolveBackupShare(w, r, req.ShareID)
		if !ok {
			return dest, false
		}
		shareStored(&target, shareID, req.Bucket)
	case backupProviderLocal:
		clean, _ := backup.CleanLocalPath(req.Bucket)
		target.Provider, target.Endpoint, target.Region, target.Bucket = store.BackupProviderCustom, store.LocalEndpointScheme, "", clean
	case backupProviderSFTP:
		sftpStored(&target, req.Endpoint, req.Bucket, req.HostKey)
		if req.PrivateKey != "" {
			dest.SecretAccessKey, dest.PrivateKey, dest.KeyPassphrase = sftpKeyAuthMarker, req.PrivateKey, req.PrivateKeyPassphrase
		}
	case backupProviderWebDAV:
		webDAVStored(&target, req.Endpoint, req.Bucket)
	case backupProviderAzure:
		azureStored(&target, req.Endpoint, req.Bucket, req.AccessKeyID)
	}
	dest.Provider, dest.Endpoint, dest.Region, dest.Bucket = target.Provider, target.Endpoint, target.Region, target.Bucket
	return dest, true
}

// checkTargetHost is the audit row's destination: a host name only, never a URL that could carry a key.
func checkTargetHost(req createBackupTargetRequest) string {
	endpoint := req.Endpoint
	if !strings.Contains(endpoint, "://") {
		endpoint = "//" + endpoint
	}
	if u, err := url.Parse(endpoint); err == nil && u.Hostname() != "" {
		return u.Hostname()
	}
	return req.Provider
}

// withoutAddresses drops a validation error that names an IP address, such as a resolved internal one.
func withoutAddresses(msg string) string {
	for _, word := range strings.Fields(msg) {
		word = strings.Trim(word, `"'()[]:,.`)
		if host, _, err := net.SplitHostPort(word); err == nil {
			word = host
		}
		if net.ParseIP(word) != nil {
			return msgCheckAddressRefused
		}
	}
	return msg
}
