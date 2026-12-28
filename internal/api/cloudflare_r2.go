package api

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/store"
)

const (
	cloudflareR2BodyLimit    = 1 << 14
	cloudflareR2ListMax      = 200
	cloudflareR2DeleteReason = "deletes an R2 bucket"
	cloudflareR2PublicReason = "makes an R2 bucket readable from the internet"
	r2EndpointSuffix         = ".r2.cloudflarestorage.com"
)

func cloudflareR2Scope(*http.Request) store.CloudflareScope {
	// ref: 187522c83269
	return store.CloudflareScope{Area: "r2"}
}

type cloudflareR2BackupRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type cloudflareR2BucketView struct {
	cloudflarehub.R2Bucket
	Objects       *int64                  `json:"objects"`
	Bytes         *int64                  `json:"bytes"`
	Public        cloudflarehub.R2Public  `json:"public"`
	BackupTargets []cloudflareR2BackupRef `json:"backup_targets"`
}

type cloudflareR2List struct {
	Buckets []cloudflareR2BucketView `json:"buckets"`
	Sources map[string]string        `json:"sources"`
}

// r2Client returns the R2 client, or writes the coded answer naming why there is none.
func (rt *Router) r2Client(w http.ResponseWriter, r *http.Request) (*cloudflarehub.R2Client, bool) {
	if rt.cloudflareHub == nil {
		writeCloudflareError(w, http.StatusNotImplemented, "not_available", "cloudflare is not configured on this control plane")
		return nil, false
	}
	tok, err := rt.cloudflareHub.TokenFor(r.Context(), cloudflarehub.FeatureR2)
	if err != nil {
		rt.internalError(w, "api: cloudflare r2 token", err)
		return nil, false
	}
	if tok == "" {
		writeCloudflareError(w, http.StatusNotFound, "not_connected", "cloudflare is not connected or the token cannot use R2")
		return nil, false
	}
	c := cloudflarehub.NewConsole(tok)
	if cloudflareConsoleBase != "" {
		c = c.WithBase(cloudflareConsoleBase)
	}
	acct := rt.cloudflareAccountID(r.Context())
	if acct == "" {
		writeCloudflareError(w, http.StatusConflict, "account_unknown", rt.cloudflareAccountHint(r.Context()))
		return nil, false
	}
	return &cloudflarehub.R2Client{C: c, AccountID: acct}, true
}

// r2Error maps a Cloudflare failure to a coded answer; the token never reaches a message.
func (rt *Router) r2Error(w http.ResponseWriter, msg string, err error) {
	var forbidden *cloudflarehub.ForbiddenError
	var apiErr *cloudflarehub.APIError
	switch {
	case errors.As(err, &forbidden):
		writeCloudflareError(w, http.StatusForbidden, "cloudflare_forbidden", forbidden.Error())
	case errors.Is(err, cloudflarehub.ErrR2BucketExists):
		writeCloudflareError(w, http.StatusConflict, "bucket_exists", err.Error())
	case errors.Is(err, cloudflarehub.ErrR2BucketNotEmpty):
		writeCloudflareError(w, http.StatusConflict, "bucket_not_empty", "the bucket still holds objects; empty it first, Levelrail never deletes objects")
	case errors.Is(err, cloudflarehub.ErrNotFound):
		writeCloudflareError(w, http.StatusNotFound, "not_found", "no such bucket")
	case errors.Is(err, cloudflarehub.ErrRateLimited):
		writeCloudflareError(w, http.StatusTooManyRequests, "rate_limited", err.Error())
	case errors.As(err, &apiErr):
		writeCloudflareError(w, http.StatusBadGateway, "cloudflare_error", apiErr.Error())
	case errors.Is(err, cloudflarehub.ErrUnreachable):
		writeCloudflareError(w, http.StatusBadGateway, "cloudflare_unreachable", "cloudflare could not be reached, try again later")
	default:
		rt.internalError(w, msg, err)
	}
}

// r2BackupTargets lists the local backup targets that point at the account's buckets, keyed by bucket.
func (rt *Router) r2BackupTargets(r *http.Request, acct string) map[string][]cloudflareR2BackupRef {
	out := map[string][]cloudflareR2BackupRef{}
	if rt.backupTargets == nil {
		return out
	}
	if hidden, err := rt.backupTargetsHidden(r); err != nil || hidden {
		return out
	}
	targets, err := rt.backupTargets.ListBackupTargets(r.Context())
	if err != nil {
		return out
	}
	host := strings.ToLower(acct) + r2EndpointSuffix
	for _, t := range targets {
		if !r2TargetOnAccount(t, host) {
			continue
		}
		out[t.Bucket] = append(out[t.Bucket], cloudflareR2BackupRef{ID: t.ID, Name: t.Name})
	}
	return out
}

func (rt *Router) r2BucketTargets(ctx context.Context, acct, bucket string) ([]cloudflareR2BackupRef, error) {
	refs := []cloudflareR2BackupRef{}
	if rt.backupTargets == nil {
		return refs, nil
	}
	targets, err := rt.backupTargets.ListBackupTargets(ctx)
	if err != nil {
		return nil, err
	}
	host := strings.ToLower(acct) + r2EndpointSuffix
	for _, t := range targets {
		if t.Bucket == bucket && r2TargetOnAccount(t, host) {
			refs = append(refs, cloudflareR2BackupRef{ID: t.ID, Name: t.Name})
		}
	}
	return refs, nil
}

// r2TargetOnAccount is true for an r2 target with no custom endpoint, or any target on the account's R2 host.
func r2TargetOnAccount(t store.BackupTarget, accountHost string) bool {
	if t.Endpoint == "" {
		return t.Provider == store.BackupProviderR2
	}
	u, err := url.Parse(t.Endpoint)
	return err == nil && strings.ToLower(u.Hostname()) == accountHost
}

func (rt *Router) handleListCloudflareR2Buckets(w http.ResponseWriter, r *http.Request) {
	out := cloudflareR2List{Buckets: []cloudflareR2BucketView{}, Sources: map[string]string{"cloudflare": "ok"}}
	if rt.cloudflareHub == nil {
		out.Sources["cloudflare"] = "not_connected"
		writeJSON(w, http.StatusOK, out)
		return
	}
	tok, err := rt.cloudflareHub.TokenFor(r.Context(), cloudflarehub.FeatureR2)
	acct := rt.cloudflareAccountID(r.Context())
	switch {
	case err != nil:
		out.Sources["cloudflare"] = "unavailable"
	case tok == "":
		out.Sources["cloudflare"] = "not_connected"
	case acct == "":
		out.Sources["cloudflare"] = "unavailable"
	}
	if out.Sources["cloudflare"] != "ok" {
		writeJSON(w, http.StatusOK, out)
		return
	}
	c := cloudflarehub.NewConsole(tok)
	if cloudflareConsoleBase != "" {
		c = c.WithBase(cloudflareConsoleBase)
	}
	rc := &cloudflarehub.R2Client{C: c, AccountID: acct}
	buckets, err := rc.List(r.Context())
	if err != nil {
		out.Sources["cloudflare"] = certSourceState(err)
		writeJSON(w, http.StatusOK, out)
		return
	}
	sort.Slice(buckets, func(i, j int) bool { return buckets[i].Name < buckets[j].Name })
	local := rt.r2BackupTargets(r, acct)
	for i, b := range buckets {
		v := cloudflareR2BucketView{R2Bucket: b, Public: cloudflarehub.R2Public{Domains: []cloudflarehub.R2Domain{}}, BackupTargets: []cloudflareR2BackupRef{}}
		if i < cloudflareR2ListMax {
			u := rc.Usage(r.Context(), b.Name)
			v.Objects, v.Bytes = u.Objects, u.Bytes
			v.Public = rc.Public(r.Context(), b.Name)
		}
		if refs := local[b.Name]; len(refs) > 0 {
			v.BackupTargets = refs
		}
		out.Buckets = append(out.Buckets, v)
	}
	writeJSON(w, http.StatusOK, out)
}

type cloudflareR2CreateRequest struct {
	Name         string `json:"name"`
	Location     string `json:"location"`
	StorageClass string `json:"storage_class"`
	DryRun       bool   `json:"dry_run"`
}

func (rt *Router) handleCreateCloudflareR2Bucket(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[cloudflareR2CreateRequest](w, r, cloudflareR2BodyLimit)
	if !ok {
		return
	}
	if !cloudflarehub.ValidR2BucketName(req.Name) {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_bucket_name", "a bucket name is 3 to 63 characters of lowercase letters, digits and hyphens")
		return
	}
	if req.Location == "" {
		req.Location = "auto"
	}
	if req.StorageClass == "" {
		req.StorageClass = "Standard"
	}
	if !slices.Contains(cloudflarehub.R2Locations, req.Location) || !slices.Contains(cloudflarehub.R2StorageClasses, req.StorageClass) {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_request", "location must be auto, wnam, enam, weur, eeur, apac or oc and storage_class Standard or InfrequentAccess")
		return
	}
	rc, ok := rt.r2Client(w, r)
	if !ok {
		return
	}
	if wantsDryRun(r, req.DryRun) {
		writeJSON(w, http.StatusOK, cloudflareRevokeDryRun{Critical: false, StepUp: &cloudflareDNSStepUp{Required: false},
			Plan: map[string]any{"create": map[string]any{"name": req.Name, "location": req.Location, "storage_class": req.StorageClass}}})
		return
	}
	b, err := rc.Create(r.Context(), req.Name, req.Location, req.StorageClass)
	if err != nil {
		rt.r2Error(w, "api: cloudflare r2: create bucket", err)
		return
	}
	rt.auditCloud(r, "cloudflare.r2.bucket.create", map[string]any{"bucket": b.Name, "location": b.Location, "storage_class": b.StorageClass})
	writeJSON(w, http.StatusCreated, map[string]any{"bucket": b})
}

func (rt *Router) handleDeleteCloudflareR2Bucket(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !cloudflarehub.ValidR2BucketName(name) {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_bucket_name", "a bucket name is 3 to 63 characters of lowercase letters, digits and hyphens")
		return
	}
	rc, ok := rt.r2Client(w, r)
	if !ok {
		return
	}
	usage := rc.Usage(r.Context(), name)
	if u := usage; u.Objects != nil && *u.Objects > 0 {
		rt.r2Error(w, "", cloudflarehub.ErrR2BucketNotEmpty)
		return
	}
	// Safety check: list unfiltered and fail closed, a hidden target still holds the bucket.
	refs, err := rt.r2BucketTargets(r.Context(), rc.AccountID, name)
	if err != nil {
		rt.internalError(w, "api: cloudflare r2: list backup targets", err)
		return
	}
	force := r.URL.Query().Get("force") == "true"
	if len(refs) > 0 && !force {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "bucket_in_use", "message": "a backup target uses this bucket; remove it first or force the delete", "backup_targets": refs})
		return
	}
	if wantsDryRun(r, false) {
		writeJSON(w, http.StatusOK, cloudflareRevokeDryRun{Critical: true, StepUp: &cloudflareDNSStepUp{Required: true, Reason: cloudflareR2DeleteReason},
			Plan: map[string]any{"delete": map[string]any{"bucket": name, "objects": usage.Objects, "bytes": usage.Bytes}, "backup_targets": refs}})
		return
	}
	if !rt.requireHubStepUp(w, r, hubProviderCloudflare, true, cloudflareR2DeleteReason) {
		return
	}
	if err := rc.Delete(r.Context(), name); err != nil {
		rt.r2Error(w, "api: cloudflare r2: delete bucket", err)
		return
	}
	rt.auditCloud(r, "cloudflare.r2.bucket.delete", map[string]any{"bucket": name, "forced": force, "backup_targets": len(refs)})
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "bucket": name})
}

type cloudflareR2PublicRequest struct {
	R2Dev  *bool                   `json:"r2_dev"`
	Domain *cloudflarehub.R2Domain `json:"domain"`
	DryRun bool                    `json:"dry_run"`
}

func (rt *Router) handlePutCloudflareR2Public(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !cloudflarehub.ValidR2BucketName(name) {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_bucket_name", "a bucket name is 3 to 63 characters of lowercase letters, digits and hyphens")
		return
	}
	req, ok := decodeJSON[cloudflareR2PublicRequest](w, r, cloudflareR2BodyLimit)
	if !ok {
		return
	}
	if req.R2Dev == nil && req.Domain == nil {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_request", "give r2_dev, a domain or both")
		return
	}
	if d := req.Domain; d != nil {
		if !cloudflareCertHostRE.MatchString(strings.ToLower(d.Domain)) || strings.HasPrefix(d.Domain, "*.") {
			writeCloudflareError(w, http.StatusBadRequest, "invalid_domain", "the domain must be a plain hostname")
			return
		}
		if !cloudflareZoneIDRE.MatchString(d.ZoneID) {
			writeCloudflareError(w, http.StatusBadRequest, "invalid_zone_id", "the zone must be given as its 32 character id")
			return
		}
		d.Domain = strings.ToLower(d.Domain)
		if !rt.requireTunnelCNAMEZones(w, r, []string{d.ZoneID}) {
			return
		}
	}
	rc, ok := rt.r2Client(w, r)
	if !ok {
		return
	}
	critical := (req.R2Dev != nil && *req.R2Dev) || (req.Domain != nil && req.Domain.Enabled)
	if wantsDryRun(r, req.DryRun) {
		writeJSON(w, http.StatusOK, cloudflareRevokeDryRun{Critical: critical, StepUp: &cloudflareDNSStepUp{Required: critical, Reason: cloudflareR2PublicReason},
			Plan: r2PublicPlan(name, req, rc.Public(r.Context(), name))})
		return
	}
	if !rt.requireHubStepUp(w, r, hubProviderCloudflare, critical, cloudflareR2PublicReason) {
		return
	}
	detail := map[string]any{"bucket": name}
	applied := []string{}
	// A partial apply still changed exposure, so the row is written on the failure path too.
	fail := func(step, msg string, err error) {
		detail["applied"], detail["failed_step"] = applied, step
		rt.auditCloud(r, "cloudflare.r2.bucket.public.set", detail)
		rt.r2Error(w, msg, err)
	}
	if req.R2Dev != nil {
		if err := rc.SetR2Dev(r.Context(), name, *req.R2Dev); err != nil {
			fail("r2_dev", "api: cloudflare r2: set r2.dev", err)
			return
		}
		applied = append(applied, "r2_dev")
		detail["r2_dev"] = *req.R2Dev
	}
	if d := req.Domain; d != nil {
		var err error
		if r2DomainAction(rc.Public(r.Context(), name), *d) == "remove" {
			err = rc.RemoveDomain(r.Context(), name, d.Domain)
		} else {
			err = rc.SetDomain(r.Context(), name, *d)
		}
		if err != nil {
			fail("domain", "api: cloudflare r2: set domain", err)
			return
		}
		applied = append(applied, "domain")
		detail["domain"], detail["zone"], detail["enabled"] = d.Domain, d.ZoneID, d.Enabled
	}
	detail["applied"] = applied
	rt.auditCloud(r, "cloudflare.r2.bucket.public.set", detail)
	writeJSON(w, http.StatusOK, map[string]any{"bucket": name, "public": rc.Public(r.Context(), name)})
}

type cloudflareR2BackupTargetRequest struct {
	Name            string `json:"name"`
	AccessKeyID     string `json:"access_key_id"`
	SecretAccessKey string `json:"secret_access_key"`
	EncryptDumps    *bool  `json:"encrypt_dumps"`
	CreateBucket    bool   `json:"create_bucket"`
	DryRun          bool   `json:"dry_run"`
}

type cloudflareR2TestResult struct {
	OK      bool   `json:"ok"`
	Message string `json:"message,omitempty"`
}

func (rt *Router) handleCreateCloudflareR2BackupTarget(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeJSON[cloudflareR2BackupTargetRequest](w, r, cloudflareR2BodyLimit)
	if !ok {
		return
	}
	target, test, ok := rt.createCloudflareR2Target(w, r, req, nil)
	if !ok {
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"target": toBackupTargetResource(target), "test": test})
}

// createCloudflareR2Target answers every refusal and dry run itself; ok means a target was created.
// saved runs between saving the target and testing its key.
func (rt *Router) createCloudflareR2Target(w http.ResponseWriter, r *http.Request, req cloudflareR2BackupTargetRequest,
	saved func(context.Context, store.BackupTarget) error) (store.BackupTarget, cloudflareR2TestResult, bool) {
	var none store.BackupTarget
	var noTest cloudflareR2TestResult
	name := r.PathValue("name")
	if !cloudflarehub.ValidR2BucketName(name) {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_bucket_name", "a bucket name is 3 to 63 characters of lowercase letters, digits and hyphens")
		return none, noTest, false
	}
	// Grants alone decide for session users, so check the account ability the backup path needs.
	if _, _, abilities, err := rt.callerPrincipal(r); err != nil || !hasAbility(abilities, AbilityWriteSensitive) {
		writeCloudflareError(w, http.StatusForbidden, "forbidden", "creating a backup target needs the write:sensitive ability")
		return none, noTest, false
	}
	if hidden, err := rt.backupTargetsHidden(r); err != nil || hidden {
		writeCloudflareError(w, http.StatusNotFound, "not_found", "backup targets are not available")
		return none, noTest, false
	}
	if rt.backupSecrets == nil || rt.backupTargets == nil {
		writeCloudflareError(w, http.StatusNotImplemented, "not_available", "backup targets are not configured on this control plane (no master key set)")
		return none, noTest, false
	}
	req.Name = strings.TrimSpace(req.Name)
	// Both keys supplied means use them; neither means mint a bucket scoped token from the hub.
	mint := req.AccessKeyID == "" && req.SecretAccessKey == ""
	if req.Name == "" || (!mint && (req.AccessKeyID == "" || req.SecretAccessKey == "")) {
		writeCloudflareError(w, http.StatusBadRequest, "invalid_request", "name is required, and access_key_id and secret_access_key come together or not at all")
		return none, noTest, false
	}
	rc, ok := rt.r2Client(w, r)
	if !ok {
		return none, noTest, false
	}
	buckets, err := rc.List(r.Context())
	if err != nil {
		rt.r2Error(w, "api: cloudflare r2: list buckets", err)
		return none, noTest, false
	}
	found := false
	for _, b := range buckets {
		found = found || b.Name == name
	}
	if !found && !req.CreateBucket {
		writeCloudflareError(w, http.StatusNotFound, "not_found", "no such bucket")
		return none, noTest, false
	}
	existing, err := rt.backupTargets.ListBackupTargets(r.Context())
	if err != nil {
		rt.internalError(w, "api: cloudflare r2: list backup targets", err)
		return none, noTest, false
	}
	for _, t := range existing {
		if strings.EqualFold(t.Name, req.Name) {
			writeCloudflareError(w, http.StatusConflict, "target_exists", "a backup target with that name already exists")
			return none, noTest, false
		}
	}
	endpoint := "https://" + strings.ToLower(rc.AccountID) + r2EndpointSuffix
	credentials := "supplied"
	if mint {
		credentials = "minted"
	}
	if wantsDryRun(r, req.DryRun) {
		encrypt := req.EncryptDumps == nil || *req.EncryptDumps
		// The tester only checks saved targets, so a dry run cannot prove the keys.
		writeJSON(w, http.StatusOK, cloudflareRevokeDryRun{Critical: false, StepUp: &cloudflareDNSStepUp{Required: false},
			Plan: map[string]any{"target": map[string]any{"name": req.Name, "provider": store.BackupProviderR2, "endpoint": endpoint, "region": "auto", "bucket": name, "encrypt_dumps": encrypt},
				"create_bucket": !found, "credentials": credentials, "connection_test": "not_tested"}})
		return none, noTest, false
	}
	if !found {
		if _, err := rc.Create(r.Context(), name, "auto", "Standard"); err != nil {
			rt.r2Error(w, "api: cloudflare r2: create bucket", err)
			return none, noTest, false
		}
		rt.auditCloud(r, "cloudflare.r2.bucket.create", map[string]any{"bucket": name, "location": "auto", "storage_class": "Standard", "for": "backup_target"})
	}
	mintedID := ""
	if mint {
		creds, err := rc.MintBucketCredentials(r.Context(), name, "levelrail-backup-"+name)
		if err != nil {
			rt.r2Error(w, "api: cloudflare r2: mint bucket token", err)
			return none, noTest, false
		}
		req.AccessKeyID, req.SecretAccessKey, mintedID = creds.AccessKeyID, creds.SecretAccessKey, creds.TokenID
	}
	target, ok := rt.createBackupTarget(w, r, createBackupTargetRequest{Name: req.Name, Provider: store.BackupProviderR2, Endpoint: endpoint, Region: "auto",
		Bucket: name, AccessKeyID: req.AccessKeyID, SecretAccessKey: req.SecretAccessKey, EncryptDumps: req.EncryptDumps})
	if !ok {
		// The key pair never reached a target, so the minted token must not outlive the failure.
		if mintedID != "" {
			rt.revokeR2Token(r.Context(), rc, mintedID)
		}
		return none, noTest, false
	}
	detail := map[string]any{"bucket": name, "target": target.ID, "name": target.Name, "credentials": credentials}
	if mintedID != "" {
		detail["token_id"] = mintedID
		rt.rememberR2Token(r.Context(), target.ID, mintedID)
	}
	rt.auditCloud(r, "cloudflare.r2.bucket.backup_target.create", detail)
	if saved != nil {
		// The target and its key exist now, so a caller that went away must not leave them half described.
		if err := saved(context.WithoutCancel(r.Context()), target); err != nil {
			rt.internalError(w, "api: cloudflare r2: save storage options", err)
			return none, noTest, false
		}
	}
	return target, rt.testNewBackupTarget(r.Context(), target.ID, mint), true
}

// r2MintIDKey remembers which account token a target's keys came from, so deleting it can revoke the token.
const r2MintIDKey = "r2_mint_id"

func (rt *Router) rememberR2Token(ctx context.Context, targetID, tokenID string) {
	if err := rt.backupSecrets.SetValue(context.WithoutCancel(ctx), store.BackupTargetSecretsKey(targetID), r2MintIDKey, tokenID); err != nil {
		rt.logger.Warn("api: cloudflare r2: token id not saved, revoke it by hand when the target is removed", "token_id", tokenID, "error", err.Error())
	}
}

// revokeR2Token outlives the request, so a disconnecting client cannot leave the token alive.
func (rt *Router) revokeR2Token(ctx context.Context, rc *cloudflarehub.R2Client, tokenID string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), backupTargetTestTimeout)
	defer cancel()
	if err := rc.RevokeToken(ctx, tokenID); err != nil {
		rt.logger.Warn("api: cloudflare r2: token not revoked, revoke it in Cloudflare", "token_id", tokenID, "error", err.Error())
	}
}

// mintedR2Token is the account token behind a target's keys, empty when the keys were supplied.
func (rt *Router) mintedR2Token(ctx context.Context, targetID string) string {
	reader, ok := rt.backupSecrets.(backup.SecretsResolver)
	if !ok {
		return ""
	}
	id, err := reader.Resolve(ctx, store.BackupTargetSecretsKey(targetID), r2MintIDKey)
	if err != nil {
		return ""
	}
	return id
}

// revokeRetiredR2Token revokes the token of a removed target, or says which one to remove by hand.
func (rt *Router) revokeRetiredR2Token(r *http.Request, tokenID string) {
	if tokenID == "" {
		return
	}
	rec := &overviewBufferedResponse{header: http.Header{}, status: http.StatusOK}
	rc, ok := rt.r2Client(rec, r.WithContext(context.WithoutCancel(r.Context())))
	if !ok {
		rt.logger.Warn("api: cloudflare r2: token not revoked, cloudflare is not reachable", "token_id", tokenID)
		return
	}
	rt.revokeR2Token(r.Context(), rc, tokenID)
}

// testNewBackupTarget runs the same HeadBucket check as the target test route. A failed check keeps the target.
// A freshly minted token takes a few seconds to work at R2, so it is retried until the timeout.
func (rt *Router) testNewBackupTarget(ctx context.Context, id string, minted bool) cloudflareR2TestResult {
	if rt.backupTargetTester == nil {
		return cloudflareR2TestResult{Message: "connection testing is not configured on this control plane"}
	}
	ctx, cancel := context.WithTimeout(ctx, backupTargetTestTimeout)
	defer cancel()
	for {
		err := rt.backupTargetTester.TestTarget(ctx, id)
		if err == nil {
			return cloudflareR2TestResult{OK: true}
		}
		if !minted {
			return cloudflareR2TestResult{Message: backupTargetTestErrorMessage(err)}
		}
		select {
		case <-ctx.Done():
			return cloudflareR2TestResult{Message: backupTargetTestErrorMessage(err)}
		case <-time.After(r2NewKeyRetry):
		}
	}
}

var r2NewKeyRetry = 2 * time.Second

// r2PublicPlan describes what a public change will do, with the CNAME a custom domain needs.
func r2PublicPlan(bucket string, req cloudflareR2PublicRequest, cur cloudflarehub.R2Public) map[string]any {
	plan := map[string]any{"bucket": bucket, "r2_dev": nil, "domain": nil}
	if req.R2Dev != nil {
		plan["r2_dev"] = map[string]any{"from": cur.R2Dev, "to": *req.R2Dev}
	}
	if d := req.Domain; d != nil {
		action := r2DomainAction(cur, *d)
		plan["domain"] = map[string]any{"domain": d.Domain, "zone_id": d.ZoneID, "action": action,
			"dns_record": map[string]any{"type": "CNAME", "name": d.Domain, "content": "public.r2.dev"}}
	}
	return plan
}

// r2DomainAction is add for a new domain, enable or disable for a state change, and remove when a
// disabled domain is asked to go off again (or was never attached).
func r2DomainAction(cur cloudflarehub.R2Public, d cloudflarehub.R2Domain) string {
	for _, c := range cur.Domains {
		if c.Domain != d.Domain {
			continue
		}
		switch {
		case d.Enabled && !c.Enabled:
			return "enable"
		case !d.Enabled && c.Enabled:
			return "disable"
		case !d.Enabled:
			return "remove"
		}
		return "enable"
	}
	if d.Enabled {
		return "add"
	}
	return "remove"
}
