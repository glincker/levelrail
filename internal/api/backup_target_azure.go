package api

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/store"
)

// backupProviderAzure is the API-only provider name for an Azure Blob container; stored as custom with an azure+ endpoint.
const backupProviderAzure = "azure"

const azureDefaultSuffix = ".blob.core.windows.net"

// azureEndpoint returns the submitted Blob service URL, or the public one of the account.
func azureEndpoint(endpoint, account string) (string, error) {
	// ref: b83ed5408110
	if endpoint != "" {
		return endpoint, nil
	}
	ok := len(account) >= 3 && len(account) <= 24
	for _, c := range account {
		ok = ok && (c >= 'a' && c <= 'z' || c >= '0' && c <= '9')
	}
	if !ok {
		return "", errors.New("endpoint is required unless access_key_id is a storage account name (3 to 24 lowercase letters or digits)")
	}
	return "https://" + account + azureDefaultSuffix, nil
}

// validateAzureTarget checks the container, the endpoint and, when sent, the account credentials.
func validateAzureTarget(ctx context.Context, name, endpoint, container, account, key string) error {
	if name == "" {
		return errors.New("name is required")
	}
	if !backup.ValidAzureContainer(container) {
		return backup.ErrAzureBadContainer
	}
	if key != "" {
		if raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(key)); err != nil || len(raw) == 0 {
			return backup.ErrAzureBadKey
		}
	}
	full, err := azureEndpoint(endpoint, account)
	if err != nil {
		return err
	}
	u, err := url.Parse(full)
	if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("endpoint must be the Blob service URL without credentials or a SAS token")
	}
	// The stored azure+ form would pass the host check below and be prefixed twice.
	if u.Scheme != "https" && u.Scheme != "http" {
		return errors.New("endpoint must be an http or https URL")
	}
	return backup.ValidateAzureHost(ctx, full)
}

// azureStored maps an API azure target onto the stored custom provider shape.
func azureStored(t *store.BackupTarget, endpoint, container, account string) {
	full, _ := azureEndpoint(endpoint, account)
	t.Provider, t.Endpoint, t.Region, t.Bucket = store.BackupProviderCustom, store.AzureEndpointScheme+full, "", container
}

// refuseAzureTarget answers 400 when targetID is Azure Blob and feature only speaks S3.
func (rt *Router) refuseAzureTarget(w http.ResponseWriter, r *http.Request, targetID, feature string) bool {
	return rt.refuseTarget(w, r, targetID, feature, true)
}

// refuseNonS3Target is refuseAzureTarget for features no other kind of storage can serve either.
func (rt *Router) refuseNonS3Target(w http.ResponseWriter, r *http.Request, targetID, feature string) bool {
	return rt.refuseTarget(w, r, targetID, feature, false)
}

// refuseTarget leaves an unknown target to the caller's own lookup.
func (rt *Router) refuseTarget(w http.ResponseWriter, r *http.Request, targetID, feature string, onlyAzure bool) bool {
	if targetID == "" || rt.backupTargets == nil {
		return false
	}
	t, err := rt.backupTargets.GetBackupTarget(r.Context(), targetID)
	if errors.Is(err, store.ErrBackupTargetNotFound) {
		return false
	}
	if err != nil {
		rt.internalError(w, "api: load backup target failed", err)
		return true
	}
	kind := store.NonS3TargetKind(t.Endpoint)
	if kind == "" || (onlyAzure && !strings.HasPrefix(t.Endpoint, store.AzureEndpointScheme)) {
		return false
	}
	writeError(w, http.StatusBadRequest, feature+" needs an S3 compatible backup target, not "+kind)
	return true
}

// refuseMoveOffS3 answers 409 when an S3 target used by S3 only features would become another kind.
// Call it before new credentials are stored, or those features would pick them up.
func (rt *Router) refuseMoveOffS3(w http.ResponseWriter, r *http.Request, current, moved store.BackupTarget) bool {
	kind := store.NonS3TargetKind(moved.Endpoint)
	if kind == "" || store.NonS3TargetKind(current.Endpoint) != "" {
		return false
	}
	toAzure := strings.HasPrefix(moved.Endpoint, store.AzureEndpointScheme)
	users, err := rt.backupTargets.BackupTargetS3Users(r.Context(), current.ID, toAzure)
	if err != nil {
		rt.internalError(w, "api: update backup target: list S3 users failed", err)
		return true
	}
	// Read through the settings service: the standby target can come from the environment.
	if toAzure && rt.runtimeSettings != nil && rt.runtimeSettings.CPStandby(r.Context()).TargetID == current.ID {
		users = append(users, "the control plane standby copy")
	}
	if len(users) == 0 {
		return false
	}
	msg := "this target cannot become " + kind + " while it is used over S3 by " + strings.Join(users, "; ") + "; detach them first"
	// Disabling keeps the base backup schedule, which blocks the move on its own.
	if slices.ContainsFunc(users, func(u string) bool {
		return strings.Contains(u, "point-in-time") || strings.Contains(u, "WAL archive")
	}) {
		msg += "; for point-in-time recovery run `levelrail-cli pitr disable <database>`, and clear a base backup schedule with `levelrail-cli pitr enable <database> --base-backup-cron \"\"`"
	}
	writeError(w, http.StatusConflict, msg)
	return true
}
