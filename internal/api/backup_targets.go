package api

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	smithyhttp "github.com/aws/smithy-go/transport/http"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/connhub"
	"github.com/glincker/levelrail/internal/fielddesc"
	"github.com/glincker/levelrail/internal/objectstore"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// backupTargetTestTimeout bounds the synchronous connectivity check
// handleTestBackupTarget runs, the same shape
// registryCredentialTestTimeout bounds its own synchronous test.
const backupTargetTestTimeout = 10 * time.Second

// BackupTargetTester is the surface the test-connection handler needs
// from internal/backup.TargetTester: probe one target's configured
// bucket over its stored credentials, without uploading or deleting
// anything. *backup.TargetTester satisfies this structurally;
// internal/api never resolves a backup target's credentials directly,
// the same boundary BackupSecretsSetter's own doc comment describes.
type BackupTargetTester interface {
	TestTarget(ctx context.Context, targetID string) error
}

// BackupTargetStore is the store surface the backup target handlers
// need.
type BackupTargetStore interface {
	SaveBackupTarget(ctx context.Context, t store.BackupTarget) error
	GetBackupTarget(ctx context.Context, id string) (store.BackupTarget, error)
	ListBackupTargets(ctx context.Context) ([]store.BackupTarget, error)
	UpdateBackupTarget(ctx context.Context, id, name, provider, endpoint, region, bucket string) error
	SwitchBackupTargetToConnection(ctx context.Context, t store.BackupTarget, refKey string, sealedRef []byte) error
	RetireBackupTarget(ctx context.Context, id string) (store.RetireResult, error)
	BackupTargetS3Users(ctx context.Context, id string, toAzure bool) ([]string, error)
}

// backupSecretsSealer lets a sealed value be saved inside a store transaction.
type backupSecretsSealer interface {
	SetValueWith(ctx context.Context, serviceName, envKey, plaintext string, save func(ciphertext []byte) error) error
}

// BackupSecretsSetter is the surface backup target creation needs from
// internal/secrets.Manager: store a credential value, the same "set a
// value, never read one back through this interface" shape SecretSetter
// already establishes for app secrets. A distinct type from SecretSetter
// even though both are structurally satisfied by *secrets.Manager,
// because a backup target's credentials do get resolved back out
// server-side, just not through this interface or this package: that's
// internal/backup.Runner's own, separate, narrower
// internal/backup.SecretsResolver, wired directly in cmd/levelrail, not
// through the Router at all.
type BackupSecretsSetter interface {
	SetValue(ctx context.Context, serviceName, envKey, plaintext string) error
}

// backupTargetResource is the wire shape for a connected backup
// destination. Deliberately no credential fields, request or response:
// AccessKeyID/SecretAccessKey are accepted only through
// createBackupTargetRequest below and never echoed back, the same
// "a secret's value and a resource's other fields have different write
// (and read) paths" reasoning handleSetSecret's own doc comment
// establishes for app secrets.
type backupTargetResource struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Provider  string `json:"provider"`
	Endpoint  string `json:"endpoint,omitempty"`
	Region    string `json:"region,omitempty"`
	Bucket    string `json:"bucket"`
	CreatedAt string `json:"created_at"`
	// EncryptDumps is true when new database dumps to this target are age-sealed.
	EncryptDumps bool `json:"encrypt_dumps"`
	// IncrementalVolumes is true when new volume backups go to an encrypted, deduplicated restic repository.
	IncrementalVolumes bool `json:"incremental_volumes"`
	// LocalRoot is the read-only APP_BACKUP_LOCAL_ROOT a local target lives under; empty for other providers.
	LocalRoot string `json:"local_root,omitempty"`
	// HostKey is the pinned SSH host key ("type SHA256:...") of an sftp target; public, never a secret.
	HostKey string `json:"host_key,omitempty"`
	// ShareID is the registered network share a share target is stored on; bucket is the folder in it.
	ShareID string `json:"share_id,omitempty"`
	// UsesConnection is true when the key comes from a saved connection instead of this target.
	UsesConnection bool `json:"uses_connection"`
	// ConnectionRef names that connection, only for callers who may read it.
	ConnectionRef string `json:"connection_ref,omitempty"`
	// Warnings is set on create, for example full_account_key.
	Warnings []string `json:"warnings,omitempty"`
}

// backupProviderLocal is the API-only provider name for a host directory target.
const backupProviderLocal = "local"

// backupProviderWebDAV is the API-only provider name for a WebDAV share; stored as custom with a dav+ endpoint.
const backupProviderWebDAV = "webdav"

// backupProviderSFTP is the API-only provider name for an SFTP server; stored as custom with an sftp+ endpoint.
const backupProviderSFTP = "sftp"

// backupProviderShare is the API-only provider name for a registered NFS or SMB share.
const backupProviderShare = "share"

// sftpKeyAuthMarker fills the password secret of a key-auth target so the shared resolvers keep working.
const sftpKeyAuthMarker = "private-key"

// validateSFTPTarget checks host, remote path and the pinned host key. Pinning is never implicit:
// host_key must come from the user, typically after reviewing the scan result.
func validateSFTPTarget(ctx context.Context, name, endpoint, dir, hostKey string) error {
	if name == "" {
		return errors.New("name is required")
	}
	if _, _, err := backup.SFTPHostPort(endpoint); err != nil {
		return err
	}
	if err := backup.ValidateSFTPHost(ctx, endpoint); err != nil {
		return err
	}
	if _, err := backup.SFTPBasePath(dir); err != nil {
		return err
	}
	if _, _, err := backup.ParseSFTPHostKey(hostKey); err != nil {
		return errors.New("host_key is required: scan the server, check the fingerprint and pass it as \"ssh-ed25519 SHA256:...\"")
	}
	return nil
}

// validateSFTPAuth needs a username plus exactly one of password or private key.
func validateSFTPAuth(user, password, privateKey, passphrase string) error {
	if user == "" {
		return errors.New("access_key_id (the SSH username) is required")
	}
	if (password == "") == (privateKey == "") {
		return errors.New("set exactly one of secret_access_key (password) or private_key")
	}
	if privateKey != "" {
		return backup.ValidateSFTPPrivateKey(privateKey, passphrase)
	}
	return nil
}

// sftpStored maps an API sftp target onto the stored custom provider shape; the pinned key rides in region.
func sftpStored(t *store.BackupTarget, endpoint, dir, hostKey string) {
	base, _ := backup.SFTPBasePath(dir)
	host, port, _ := backup.SFTPHostPort(endpoint)
	algo, fp, _ := backup.ParseSFTPHostKey(hostKey)
	t.Provider, t.Endpoint, t.Region, t.Bucket = store.BackupProviderCustom, store.SFTPEndpointScheme+net.JoinHostPort(host, port), algo+" "+fp, base
}

// setSFTPSecrets stores the credential set, blanking the half that is not in use.
func (rt *Router) setSFTPSecrets(ctx context.Context, id, user, password, privateKey, passphrase string) error {
	if privateKey != "" {
		password = sftpKeyAuthMarker
	}
	key := store.BackupTargetSecretsKey(id)
	for _, kv := range [][2]string{{"private_key", privateKey}, {"key_passphrase", passphrase}, {"access_key_id", user}, {"secret_access_key", password}} {
		if err := rt.backupSecrets.SetValue(ctx, key, kv[0], kv[1]); err != nil {
			return fmt.Errorf("set %s: %w", kv[0], err)
		}
	}
	return nil
}

// validateWebDAVTarget checks the https endpoint (private hosts only when the WebDAV private network setting is on)
// and the directory path. username and password reuse the access key fields.
func validateWebDAVTarget(ctx context.Context, name, endpoint, dir, caBundle string) error {
	if name == "" {
		return errors.New("name is required")
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" || u.User != nil || (u.Scheme != "https" && (u.Scheme != "http" || !backup.WebDAVAllowPrivate())) {
		return errors.New("endpoint must be an https URL without embedded credentials")
	}
	if err := backup.ValidateWebDAVHost(ctx, endpoint); err != nil {
		return err
	}
	if strings.Contains(dir, "..") {
		return errors.New("bucket (the remote directory) must not contain '..'")
	}
	if caBundle != "" {
		if err := backup.ValidateCABundle(caBundle); err != nil {
			return err
		}
	}
	return nil
}

// webDAVStored maps an API webdav target onto the stored custom provider shape.
func webDAVStored(t *store.BackupTarget, endpoint, dir string) {
	t.Provider, t.Endpoint, t.Region = store.BackupProviderCustom, store.WebDAVEndpointScheme+endpoint, ""
	t.Bucket = strings.Trim(path.Clean("/"+dir), "/")
}

func toBackupTargetResource(t store.BackupTarget) backupTargetResource {
	provider, endpoint, localRoot, region, hostKey := t.Provider, t.Endpoint, "", t.Region, ""
	if strings.HasPrefix(t.Endpoint, store.SFTPEndpointScheme) {
		provider, endpoint, region, hostKey = backupProviderSFTP, strings.TrimPrefix(t.Endpoint, store.SFTPEndpointScheme), "", t.Region
	}
	if strings.HasPrefix(t.Endpoint, store.WebDAVEndpointScheme) {
		provider, endpoint = backupProviderWebDAV, strings.TrimPrefix(t.Endpoint, store.WebDAVEndpointScheme)
	}
	if strings.HasPrefix(t.Endpoint, store.LocalEndpointScheme) {
		provider, endpoint = backupProviderLocal, ""
		localRoot = backup.ResolvedLocalRoot()
	}
	if strings.HasPrefix(t.Endpoint, store.AzureEndpointScheme) {
		provider, endpoint, region = backupProviderAzure, strings.TrimPrefix(t.Endpoint, store.AzureEndpointScheme), ""
	}
	if p := backup.CloudProvider(t.Endpoint); p != "" {
		provider, endpoint, region = p, "", ""
	}
	shareID := ""
	if strings.HasPrefix(t.Endpoint, store.ShareEndpointScheme) {
		provider, endpoint, region = backupProviderShare, "", ""
		shareID = strings.TrimPrefix(t.Endpoint, store.ShareEndpointScheme)
	}
	return backupTargetResource{
		ShareID:      shareID,
		ID:           t.ID,
		Name:         t.Name,
		Provider:     provider,
		Endpoint:     endpoint,
		Region:       region,
		Bucket:       t.Bucket,
		CreatedAt:    t.CreatedAt,
		EncryptDumps: t.EncryptDumps,
		LocalRoot:    localRoot,
		HostKey:      hostKey,

		IncrementalVolumes: t.IncrementalVolumes,
	}
}

// createBackupTargetRequest is createBackupTargetResource's request
// body: backupTargetResource's fields plus the two write-only credential
// fields no response type ever carries.
type createBackupTargetRequest struct {
	Name            string `json:"name"`
	Provider        string `json:"provider"`
	Endpoint        string `json:"endpoint,omitempty"`
	Region          string `json:"region,omitempty"`
	Bucket          string `json:"bucket"`
	AccessKeyID     string `json:"access_key_id"`
	SecretAccessKey string `json:"secret_access_key"`
	// EncryptDumps defaults to on when this control plane has a backup key.
	EncryptDumps *bool `json:"encrypt_dumps,omitempty"`
	// IncrementalVolumes turns on restic volume backups (S3, SFTP key auth or local).
	IncrementalVolumes bool `json:"incremental_volumes,omitempty"`
	// CABundle is an optional write-only PEM bundle for webdav targets, stored as a secret.
	CABundle string `json:"ca_bundle,omitempty"`
	// PrivateKey and PrivateKeyPassphrase are write-only sftp key credentials; HostKey is the pinned server key.
	PrivateKey           string `json:"private_key,omitempty"`
	PrivateKeyPassphrase string `json:"private_key_passphrase,omitempty"`
	HostKey              string `json:"host_key,omitempty"`
	// ShareID is the id or name of a registered network share (provider share).
	ShareID string `json:"share_id,omitempty"`
	// UseConnection is the ref of a saved connection to take the key from, instead of sending one.
	UseConnection string `json:"use_connection,omitempty"`
}

// validateCreateBackupTargetRequest checks everything except whether the
// credentials actually work: this endpoint saves what it's given, the
// same "always succeeds at the store layer, the reconciler is what
// actually proves it works" boundary handleCreateDatabase's own doc
// comment describes for a database engine with no secrets wired up yet.
// Proving a bucket and its credentials are real is exactly what the
// first real backup attempt does; duplicating that check here (a live
// S3 round trip on every create call) would make this endpoint's latency
// and failure modes depend on network access to a third-party service
// it has no other reason to need.
// validateBackupTargetFields checks name/provider/endpoint/bucket, the
// fields createBackupTargetRequest and updateBackupTargetRequest validate
// identically; each then layers its own credential-field rules on top.
func validateBackupTargetFields(name, provider, endpoint, region, bucket string) error {
	if name == "" {
		return errors.New("name is required")
	}
	switch provider {
	case store.BackupProviderAWS, store.BackupProviderR2, store.BackupProviderCustom:
	default:
		return fmt.Errorf("provider must be one of %q, %q, %q", store.BackupProviderAWS, store.BackupProviderR2, store.BackupProviderCustom)
	}
	if bucket == "" {
		return errors.New("bucket is required")
	}
	// Internal forms are only produced server side by the matching provider paths.
	low := strings.ToLower(strings.TrimSpace(endpoint))
	for _, internal := range []string{store.WebDAVEndpointScheme, store.LocalEndpointScheme, store.AgentEndpointScheme, store.SFTPEndpointScheme, store.ShareEndpointScheme, store.AzureEndpointScheme} {
		if strings.HasPrefix(low, internal) {
			return errors.New("endpoint must be an http or https URL")
		}
	}
	if endpoint == "" && provider != store.BackupProviderAWS {
		return errors.New("endpoint is required for r2 and custom providers")
	}
	if endpoint != "" {
		if u, err := url.Parse(endpoint); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return errors.New("endpoint must be an http or https URL such as https://s3.example.com: add the https:// prefix")
		}
	}
	if strings.ContainsAny(bucket, "/: \t\r\n") {
		return errors.New("bucket must be the bucket name only: remove s3://, slashes and spaces")
	}
	if region == "" && provider == store.BackupProviderCustom {
		return fmt.Errorf("region is required for the %s provider", provider)
	}
	return nil
}

// backupTargetDestination reduces a stored target to the parts that decide where its
// credentials are sent: provider kind, scheme, host and effective port.
func backupTargetDestination(provider, endpoint, region string) string {
	kind, raw := provider, endpoint
	switch {
	case strings.HasPrefix(endpoint, store.SFTPEndpointScheme):
		host, port, _ := backup.SFTPHostPort(endpoint)
		return backupProviderSFTP + "|" + strings.ToLower(host) + "|" + port + "|" + region
	case strings.HasPrefix(endpoint, store.WebDAVEndpointScheme):
		kind, raw = backupProviderWebDAV, strings.TrimPrefix(endpoint, store.WebDAVEndpointScheme)
	case strings.HasPrefix(endpoint, store.AzureEndpointScheme):
		kind, raw = backupProviderAzure, strings.TrimPrefix(endpoint, store.AzureEndpointScheme)
	case strings.HasPrefix(endpoint, store.LocalEndpointScheme):
		return backupProviderLocal
	case backup.CloudProvider(endpoint) != "":
		return backup.CloudProvider(endpoint)
	case strings.HasPrefix(endpoint, store.AgentEndpointScheme), strings.HasPrefix(endpoint, store.ShareEndpointScheme):
		return endpoint
	}
	u, err := url.Parse(raw)
	if err != nil || raw == "" {
		return kind + "|" + raw
	}
	port := u.Port()
	if port == "" {
		port = map[string]string{"https": "443", "http": "80"}[strings.ToLower(u.Scheme)]
	}
	return kind + "|" + strings.ToLower(u.Scheme) + "|" + strings.ToLower(u.Hostname()) + "|" + port
}

// descriptorProblem runs the shared field registry over the request values so required
// and select errors read the same on every surface. Skipped keys are optional credentials.
func descriptorProblem(values map[string]string, skip ...string) error {
	res, ok := fielddesc.Get(fielddesc.BackupTarget)
	if !ok {
		return nil
	}
	if values["private_key"] != "" {
		values["auth"] = "key"
	} else {
		values["auth"] = "password"
	}
	if msg := fielddesc.FirstProblem(res.ValidateExcept(values, skip...)); msg != "" {
		return errors.New(msg)
	}
	return nil
}

func validateCreateBackupTargetRequest(ctx context.Context, req createBackupTargetRequest) error {
	var skip []string
	if req.UseConnection != "" {
		if req.AccessKeyID != "" || req.SecretAccessKey != "" || req.PrivateKey != "" || req.PrivateKeyPassphrase != "" || req.CABundle != "" {
			return errors.New("use_connection cannot be combined with keys in the same request")
		}
		skip = []string{"access_key_id", "secret_access_key", "private_key"}
	}
	if err := descriptorProblem(map[string]string{
		"name": req.Name, "provider": req.Provider, "endpoint": req.Endpoint, "region": req.Region, "bucket": req.Bucket,
		"access_key_id": req.AccessKeyID, "secret_access_key": req.SecretAccessKey, "private_key": req.PrivateKey, "host_key": req.HostKey, "share_id": req.ShareID,
	}, skip...); err != nil {
		return err
	}
	if req.UseConnection != "" {
		// The shared field check refuses every provider that is not plain S3.
		return validateBackupTargetFields(req.Name, req.Provider, req.Endpoint, req.Region, req.Bucket)
	}
	if req.Provider == backupProviderShare {
		return validateShareTarget(req.Name, req.ShareID, req.Bucket)
	}
	if req.Provider == backupProviderSFTP {
		if err := validateSFTPTarget(ctx, req.Name, req.Endpoint, req.Bucket, req.HostKey); err != nil {
			return err
		}
		return validateSFTPAuth(req.AccessKeyID, req.SecretAccessKey, req.PrivateKey, req.PrivateKeyPassphrase)
	}
	if req.Provider == backupProviderWebDAV {
		if err := validateWebDAVTarget(ctx, req.Name, req.Endpoint, req.Bucket, req.CABundle); err != nil {
			return err
		}
		if req.AccessKeyID == "" || req.SecretAccessKey == "" {
			return errors.New("access_key_id (username) and secret_access_key (password) are required")
		}
		return nil
	}
	if req.Provider == backupProviderAzure {
		if req.AccessKeyID == "" || req.SecretAccessKey == "" {
			return errors.New("access_key_id (the storage account) and secret_access_key (the account key) are required")
		}
		return validateAzureTarget(ctx, req.Name, req.Endpoint, req.Bucket, req.AccessKeyID, req.SecretAccessKey)
	}
	if req.Provider == backupProviderLocal {
		if req.Name == "" {
			return errors.New("name is required")
		}
		if backup.ResolvedLocalRoot() == "" {
			return errors.New("local targets need " + backup.EnvLocalRoot + " (or APP_DATA_DIR) set to an absolute directory on the control plane")
		}
		_, err := backup.CleanLocalPath(req.Bucket)
		return err
	}
	if err := validateBackupTargetFields(req.Name, req.Provider, req.Endpoint, req.Region, req.Bucket); err != nil {
		return err
	}
	if req.AccessKeyID == "" {
		return errors.New("access_key_id is required")
	}
	if req.SecretAccessKey == "" {
		return errors.New("secret_access_key is required")
	}
	return nil
}

func validateShareTarget(name, shareID, folder string) error {
	if name == "" {
		return errors.New("name is required")
	}
	if shareID == "" {
		return errors.New("share_id (a registered network share) is required")
	}
	_, err := backup.CleanShareFolder(folder)
	return err
}

// resolveBackupShare accepts a share id or name and answers 400 itself when there is none.
func (rt *Router) resolveBackupShare(w http.ResponseWriter, r *http.Request, ref string) (string, bool) {
	share, err := rt.networkShares.GetNetworkShare(r.Context(), ref)
	if errors.Is(err, store.ErrNetworkShareNotFound) {
		share, err = rt.networkShares.GetNetworkShareByName(r.Context(), ref)
	}
	if errors.Is(err, store.ErrNetworkShareNotFound) {
		writeError(w, http.StatusBadRequest, "no network share named "+strconv.Quote(ref)+": add it under network shares first")
		return "", false
	}
	if err != nil {
		rt.internalError(w, "api: backup target: load network share failed", err)
		return "", false
	}
	return share.ID, true
}

// shareStored maps an API share target onto the stored custom provider shape.
func shareStored(t *store.BackupTarget, shareID, folder string) {
	clean, _ := backup.CleanShareFolder(folder)
	t.Provider, t.Endpoint, t.Region, t.Bucket = store.BackupProviderCustom, store.ShareEndpointScheme+shareID, "", clean
}

// updateBackupTargetRequest is handleUpdateBackupTarget's request body:
// the same shape createBackupTargetRequest uses, except AccessKeyID and
// SecretAccessKey are optional. Left blank, the target's stored
// credentials are kept unchanged; set together, they rotate the stored
// credentials in place, so a leaked key doesn't require a delete and
// recreate to fix.
type updateBackupTargetRequest struct {
	Name            string `json:"name"`
	Provider        string `json:"provider"`
	Endpoint        string `json:"endpoint,omitempty"`
	Region          string `json:"region,omitempty"`
	Bucket          string `json:"bucket"`
	AccessKeyID     string `json:"access_key_id,omitempty"`
	SecretAccessKey string `json:"secret_access_key,omitempty"`
	CABundle        string `json:"ca_bundle,omitempty"`
	// ClearCABundle drops the stored bundle; ca_bundle is write-only so it cannot be sent empty.
	ClearCABundle bool `json:"clear_ca_bundle,omitempty"`
	// Write-only sftp credentials and the pinned host key, see createBackupTargetRequest.
	PrivateKey           string `json:"private_key,omitempty"`
	PrivateKeyPassphrase string `json:"private_key_passphrase,omitempty"`
	HostKey              string `json:"host_key,omitempty"`
	// ShareID is the id or name of a registered network share (provider share).
	ShareID string `json:"share_id,omitempty"`
	// UseConnection switches the target to a saved connection's key and drops its own.
	UseConnection string `json:"use_connection,omitempty"`
}

func validateUpdateBackupTargetRequest(ctx context.Context, req updateBackupTargetRequest) error {
	if req.UseConnection != "" && (req.AccessKeyID != "" || req.SecretAccessKey != "" || req.PrivateKey != "" ||
		req.PrivateKeyPassphrase != "" || req.CABundle != "" || req.ClearCABundle) {
		return errors.New("use_connection cannot be combined with keys in the same request")
	}
	if err := descriptorProblem(map[string]string{
		"name": req.Name, "provider": req.Provider, "endpoint": req.Endpoint, "region": req.Region, "bucket": req.Bucket,
		"private_key": req.PrivateKey, "host_key": req.HostKey, "share_id": req.ShareID,
	}, "access_key_id", "secret_access_key", "private_key"); err != nil {
		return err
	}
	if req.UseConnection != "" {
		// The shared field check refuses every provider that is not plain S3.
		return validateBackupTargetFields(req.Name, req.Provider, req.Endpoint, req.Region, req.Bucket)
	}
	if req.Provider == backupProviderShare {
		return validateShareTarget(req.Name, req.ShareID, req.Bucket)
	}
	if req.Provider == backupProviderSFTP {
		if err := validateSFTPTarget(ctx, req.Name, req.Endpoint, req.Bucket, req.HostKey); err != nil {
			return err
		}
		if req.AccessKeyID == "" && (req.SecretAccessKey != "" || req.PrivateKey != "") {
			return errors.New("access_key_id (the SSH username) must be sent with new credentials")
		}
		if req.AccessKeyID != "" {
			return validateSFTPAuth(req.AccessKeyID, req.SecretAccessKey, req.PrivateKey, req.PrivateKeyPassphrase)
		}
		return nil
	}
	if req.Provider == backupProviderWebDAV {
		if err := validateWebDAVTarget(ctx, req.Name, req.Endpoint, req.Bucket, req.CABundle); err != nil {
			return err
		}
		if (req.AccessKeyID == "") != (req.SecretAccessKey == "") {
			return errors.New("access_key_id and secret_access_key must be set together to rotate credentials")
		}
		return nil
	}
	if req.Provider == backupProviderAzure {
		if (req.AccessKeyID == "") != (req.SecretAccessKey == "") {
			return errors.New("access_key_id and secret_access_key must be set together to rotate credentials")
		}
		return validateAzureTarget(ctx, req.Name, req.Endpoint, req.Bucket, req.AccessKeyID, req.SecretAccessKey)
	}
	if err := validateBackupTargetFields(req.Name, req.Provider, req.Endpoint, req.Region, req.Bucket); err != nil {
		return err
	}
	if (req.AccessKeyID == "") != (req.SecretAccessKey == "") {
		return errors.New("access_key_id and secret_access_key must be set together to rotate credentials")
	}
	return nil
}

// backupTargetsHidden is true when strict isolation hides the ownerless backup
// targets from the caller; only instance wide callers (root) see them.
func (rt *Router) backupTargetsHidden(r *http.Request) (bool, error) {
	v, err := rt.strictViewFor(r)
	if err != nil {
		return false, err
	}
	return v != nil && !v.instanceWide, nil
}

// refuseHiddenTargetWrite stops a caller who cannot see the ownerless targets from creating or pointing data at one.
func (rt *Router) refuseHiddenTargetWrite(w http.ResponseWriter, r *http.Request) bool {
	hidden, err := rt.backupTargetsHidden(r)
	if err != nil {
		rt.internalError(w, "api: backup target write: resolve caller", err)
		return true
	}
	if hidden {
		writeError(w, http.StatusNotFound, "storage destinations are not available under strict isolation")
	}
	return hidden
}

// handleListBackupTargets handles GET /api/v1/backup-targets.
func (rt *Router) handleListBackupTargets(w http.ResponseWriter, r *http.Request) {
	hidden, err := rt.backupTargetsHidden(r)
	if err != nil {
		rt.internalError(w, "api: list backup targets: resolve caller", err)
		return
	}
	if hidden {
		writeJSON(w, http.StatusOK, []backupTargetResource{})
		return
	}
	targets, err := rt.backupTargets.ListBackupTargets(r.Context())
	if err != nil {
		rt.internalError(w, "api: list backup targets failed", err)
		return
	}
	out := make([]backupTargetResource, 0, len(targets))
	for _, t := range targets {
		view, err := rt.backupTargetView(r, t)
		if err != nil {
			rt.internalError(w, "api: list backup targets: connection access", err, slog.String("id", t.ID))
			return
		}
		out = append(out, view)
	}
	writeJSON(w, http.StatusOK, out)
}

// handleGetBackupTarget handles GET /api/v1/backup-targets/{id}.
func (rt *Router) handleGetBackupTarget(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if hidden, err := rt.backupTargetsHidden(r); err != nil {
		rt.internalError(w, "api: get backup target: resolve caller", err)
		return
	} else if hidden {
		writeError(w, http.StatusNotFound, "backup target not found")
		return
	}

	t, err := rt.userBackupTarget(r.Context(), id)
	if errors.Is(err, store.ErrBackupTargetNotFound) {
		writeError(w, http.StatusNotFound, "backup target not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: get backup target failed", err, slog.String("id", id))
		return
	}
	rt.writeBackupTarget(w, r, t)
}

// handleCreateBackupTarget handles POST /api/v1/backup-targets.
// AbilityWriteSensitive (router.go), the same ability
// PUT /apps/{name}/secrets/{key} requires: this endpoint accepts live
// bucket credentials in its request body, not just ordinary resource
// fields.
//
// Credentials are written to internal/secrets before the store row, not
// after: if the store write then fails, the result is an orphaned,
// unreferenced secret (harmless, nothing ever looks it up without a
// matching backup_targets row) rather than a backup target that exists
// and looks connected but has no working credentials behind it, which
// is the failure this ordering is chosen specifically to avoid.
func (rt *Router) handleCreateBackupTarget(w http.ResponseWriter, r *http.Request) {
	if rt.backupSecrets == nil {
		writeError(w, http.StatusNotImplemented, "backup targets are not configured on this control plane (no master key set)")
		return
	}

	var req createBackupTargetRequest
	if !decodeReq(w, r, &req) {
		return
	}
	// A borrowed key is judged first by the connection rules, then refused in createBackupTarget.
	if req.UseConnection == "" && rt.refuseHiddenTargetWrite(w, r) {
		return
	}
	target, ok := rt.createBackupTarget(w, r, req)
	if !ok {
		return
	}
	out := toBackupTargetResource(target)
	if req.UseConnection != "" {
		out.UsesConnection, out.ConnectionRef, out.Warnings = true, req.UseConnection, connectionWarnings(target, req.UseConnection)
	}
	writeJSON(w, http.StatusCreated, out)
}

// createBackupTarget validates and stores one target with its secrets. It writes the error
// answer itself, so callers such as the Cloudflare R2 route share the same storage path.
func (rt *Router) createBackupTarget(w http.ResponseWriter, r *http.Request, req createBackupTargetRequest) (store.BackupTarget, bool) {
	if err := validateCreateBackupTargetRequest(r.Context(), req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return store.BackupTarget{}, false
	}

	encryptDumps, ok := rt.resolveCreateEncryption(w, req.EncryptDumps)
	if !ok {
		return store.BackupTarget{}, false
	}

	if p := incrementalProblem(req.Provider, req.PrivateKey, req.PrivateKeyPassphrase); req.IncrementalVolumes && p != "" {
		writeError(w, http.StatusBadRequest, p)
		return store.BackupTarget{}, false
	}

	id, err := randomBackupTargetID()
	if err != nil {
		rt.internalError(w, "api: create backup target: generate id failed", err)
		return store.BackupTarget{}, false
	}

	target := store.BackupTarget{
		ID:           id,
		Name:         req.Name,
		Provider:     req.Provider,
		Endpoint:     req.Endpoint,
		Region:       req.Region,
		Bucket:       req.Bucket,
		CreatedAt:    time.Now().UTC().Format(time.RFC3339),
		EncryptDumps: encryptDumps,

		IncrementalVolumes: req.IncrementalVolumes,
	}
	if req.UseConnection != "" {
		// Held until the row is saved, so the lender cannot switch or retire in between.
		rt.backupTargetKeyMu.Lock()
		defer rt.backupTargetKeyMu.Unlock()
		if !rt.authorizeTargetConnection(w, r, target, req.UseConnection) || rt.refuseHiddenTargetWrite(w, r) {
			return store.BackupTarget{}, false
		}
	}
	if req.IncrementalVolumes {
		if err := rt.ensureResticPassword(r.Context(), id); err != nil {
			rt.internalError(w, "api: create backup target: set repository password failed", err, slog.String("id", id))
			return store.BackupTarget{}, false
		}
	}
	switch req.Provider {
	case backupProviderShare:
		shareID, ok := rt.resolveBackupShare(w, r, req.ShareID)
		if !ok {
			return store.BackupTarget{}, false
		}
		shareStored(&target, shareID, req.Bucket)
	case backupProviderLocal:
		clean, _ := backup.CleanLocalPath(req.Bucket)
		target.Provider, target.Endpoint, target.Region, target.Bucket = store.BackupProviderCustom, store.LocalEndpointScheme, "", clean
	case backupProviderSFTP:
		sftpStored(&target, req.Endpoint, req.Bucket, req.HostKey)
		if err := rt.setSFTPSecrets(r.Context(), id, req.AccessKeyID, req.SecretAccessKey, req.PrivateKey, req.PrivateKeyPassphrase); err != nil {
			rt.internalError(w, "api: create backup target: set sftp credentials failed", err, slog.String("id", id))
			return store.BackupTarget{}, false
		}
	default:
		secretsKey := store.BackupTargetSecretsKey(id)
		if req.UseConnection != "" {
			if err := rt.backupSecrets.SetValue(r.Context(), secretsKey, objectstore.ConnectionRefKey, req.UseConnection); err != nil {
				rt.internalError(w, "api: create backup target: set connection failed", err, slog.String("id", id))
				return store.BackupTarget{}, false
			}
			break
		}
		if req.Provider == backupProviderWebDAV {
			webDAVStored(&target, req.Endpoint, req.Bucket)
		}
		if req.Provider == backupProviderAzure {
			azureStored(&target, req.Endpoint, req.Bucket, req.AccessKeyID)
		}
		if req.CABundle != "" {
			if err := rt.backupSecrets.SetValue(r.Context(), secretsKey, "ca_bundle", req.CABundle); err != nil {
				rt.internalError(w, "api: create backup target: set ca_bundle failed", err, slog.String("id", id))
				return store.BackupTarget{}, false
			}
		}
		if err := rt.backupSecrets.SetValue(r.Context(), secretsKey, "access_key_id", req.AccessKeyID); err != nil {
			rt.internalError(w, "api: create backup target: set access_key_id failed", err, slog.String("id", id))
			return store.BackupTarget{}, false
		}
		if err := rt.backupSecrets.SetValue(r.Context(), secretsKey, "secret_access_key", req.SecretAccessKey); err != nil {
			rt.internalError(w, "api: create backup target: set secret_access_key failed", err, slog.String("id", id))
			return store.BackupTarget{}, false
		}
	}
	if err := rt.backupTargets.SaveBackupTarget(r.Context(), target); err != nil {
		rt.internalError(w, "api: create backup target: save failed", err, slog.String("id", id))
		return store.BackupTarget{}, false
	}

	return target, true
}

// handleUpdateBackupTarget handles PUT /api/v1/backup-targets/{id}:
// AbilityWriteSensitive, the same tier as create and delete. A full
// replace of name/provider/endpoint/region/bucket; credentials rotate only
// when both access_key_id and secret_access_key are present in the
// request (ordering: see writeBackupTargetUpdate).
func (rt *Router) handleUpdateBackupTarget(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if hidden, err := rt.backupTargetsHidden(r); err != nil {
		rt.internalError(w, "api: update backup target: resolve caller", err)
		return
	} else if hidden {
		writeError(w, http.StatusNotFound, "backup target not found")
		return
	}

	current, err := rt.userBackupTarget(r.Context(), id)
	if errors.Is(err, store.ErrBackupTargetNotFound) {
		writeError(w, http.StatusNotFound, "backup target not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: update backup target: load failed", err, slog.String("id", id))
		return
	}
	if rt.refuseStandbyTargetChange(w, r, id) {
		return
	}
	var req updateBackupTargetRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if backup.CloudProvider(current.Endpoint) != "" {
		rt.renameCloudTarget(w, r, current, req)
		return
	}
	if err := validateUpdateBackupTargetRequest(r.Context(), req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	provider, endpoint, region, bucket := req.Provider, req.Endpoint, req.Region, req.Bucket
	if req.Provider == backupProviderWebDAV {
		var t store.BackupTarget
		webDAVStored(&t, req.Endpoint, req.Bucket)
		provider, endpoint, region, bucket = t.Provider, t.Endpoint, t.Region, t.Bucket
	}
	if req.Provider == backupProviderSFTP {
		var t store.BackupTarget
		sftpStored(&t, req.Endpoint, req.Bucket, req.HostKey)
		provider, endpoint, region, bucket = t.Provider, t.Endpoint, t.Region, t.Bucket
	}
	if req.Provider == backupProviderAzure {
		var t store.BackupTarget
		azureStored(&t, req.Endpoint, req.Bucket, req.AccessKeyID)
		provider, endpoint, region, bucket = t.Provider, t.Endpoint, t.Region, t.Bucket
	}
	if req.Provider == backupProviderShare {
		shareID, ok := rt.resolveBackupShare(w, r, req.ShareID)
		if !ok {
			return
		}
		var t store.BackupTarget
		shareStored(&t, shareID, req.Bucket)
		provider, endpoint, region, bucket = t.Provider, t.Endpoint, t.Region, t.Bucket
	}
	moved := current
	moved.Provider, moved.Endpoint, moved.Region, moved.Bucket = provider, endpoint, region, bucket
	if req.UseConnection != "" {
		moved.Name = req.Name
		if rt.switchToConnection(w, r, moved, req.UseConnection) {
			rt.writeUpdatedBackupTarget(w, r, id, req.UseConnection)
		}
		return
	}
	// Held through the row update, so a new own key cannot interleave with a switch.
	rt.backupTargetKeyMu.Lock()
	defer rt.backupTargetKeyMu.Unlock()
	// Reloaded under the lock: another update may have changed what this target is since the first read.
	current, err = rt.userBackupTarget(r.Context(), id)
	if errors.Is(err, store.ErrBackupTargetNotFound) {
		writeError(w, http.StatusNotFound, "backup target not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: update backup target: reload failed", err, slog.String("id", id))
		return
	}
	moved = current
	moved.Provider, moved.Endpoint, moved.Region, moved.Bucket = provider, endpoint, region, bucket
	if req.Provider == backupProviderAzure && current.IncrementalVolumes {
		writeError(w, http.StatusBadRequest, "turn off incremental volume backups before moving this target to Azure Blob")
		return
	}
	if rt.refuseMoveOffS3(w, r, current, moved) {
		return
	}
	// A share target holds no key: the password stays with the registered share.
	if req.Provider != backupProviderShare && req.AccessKeyID == "" {
		if !rt.authorizeKeptKey(w, r, current, moved) {
			return
		}
	}
	if req.Provider == backupProviderWebDAV {
		if (req.CABundle != "" || req.ClearCABundle) && req.AccessKeyID == "" {
			writeError(w, http.StatusBadRequest, "changing the CA bundle requires access_key_id and secret_access_key in the same request")
			return
		}
		if (req.CABundle != "" || req.ClearCABundle) && rt.backupSecrets != nil {
			bundle := req.CABundle
			if req.ClearCABundle {
				bundle = ""
			}
			if err := rt.backupSecrets.SetValue(r.Context(), store.BackupTargetSecretsKey(id), "ca_bundle", bundle); err != nil {
				rt.internalError(w, "api: update backup target: set ca_bundle failed", err, slog.String("id", id))
				return
			}
		}
	}
	rotate := req.AccessKeyID != "" && req.Provider != backupProviderShare
	if rotate && rt.backupSecrets == nil {
		writeError(w, http.StatusNotImplemented, "backup targets are not configured on this control plane (no master key set)")
		return
	}
	moved.Name = req.Name
	if err := rt.writeBackupTargetUpdate(r.Context(), current, moved, req, rotate); err != nil {
		if errors.Is(err, store.ErrBackupTargetNotFound) {
			writeError(w, http.StatusNotFound, "backup target not found")
			return
		}
		rt.internalError(w, "api: update backup target failed", err, slog.String("id", id))
		return
	}
	rt.writeUpdatedBackupTarget(w, r, id, "")
}

// writeBackupTargetUpdate stores the row and any new key; the caller holds backupTargetKeyMu.
// On a move the stored key is blank while the address changes, so no key meets the other address.
func (rt *Router) writeBackupTargetUpdate(ctx context.Context, current, moved store.BackupTarget, req updateBackupTargetRequest, rotate bool) error {
	saveRow := func(ctx context.Context) error {
		return rt.backupTargets.UpdateBackupTarget(ctx, moved.ID, moved.Name, moved.Provider, moved.Endpoint, moved.Region, moved.Bucket)
	}
	if !rotate {
		return saveRow(ctx)
	}
	if backupTargetDestination(current.Provider, current.Endpoint, current.Region) == backupTargetDestination(moved.Provider, moved.Endpoint, moved.Region) {
		if err := rt.writeBackupTargetKeys(ctx, moved.ID, req); err != nil {
			return err
		}
		return saveRow(ctx)
	}
	// Finish every write even if the caller disconnects.
	ctx = context.WithoutCancel(ctx)
	restore, err := rt.blankBackupTargetKeys(ctx, moved.ID)
	if err != nil {
		return errors.Join(err, restore(ctx))
	}
	if err := saveRow(ctx); err != nil {
		return errors.Join(err, restore(ctx))
	}
	return rt.writeBackupTargetKeys(ctx, moved.ID, req)
}

// blankBackupTargetKeys empties the stored key and any borrowed reference; restore puts back what was readable.
func (rt *Router) blankBackupTargetKeys(ctx context.Context, id string) (restore func(context.Context) error, err error) {
	ns := store.BackupTargetSecretsKey(id)
	previous := map[string]string{}
	restore = func(ctx context.Context) error {
		var errs []error
		for k, v := range previous {
			if serr := rt.backupSecrets.SetValue(ctx, ns, k, v); serr != nil {
				errs = append(errs, fmt.Errorf("restore %s: %w", k, serr))
			}
		}
		return errors.Join(errs...)
	}
	reader, readable := rt.backupSecrets.(backup.SecretsResolver)
	for _, k := range []string{"private_key", "key_passphrase", "access_key_id", "secret_access_key", objectstore.ConnectionRefKey} {
		if !readable {
			break
		}
		if v, rerr := reader.Resolve(ctx, ns, k); rerr == nil && v != "" {
			previous[k] = v
		}
	}
	for _, k := range []string{"private_key", "key_passphrase", "access_key_id", "secret_access_key"} {
		if err := rt.backupSecrets.SetValue(ctx, ns, k, ""); err != nil {
			return restore, fmt.Errorf("blank %s: %w", k, err)
		}
	}
	if err := rt.dropConnectionRef(ctx, id); err != nil {
		return restore, fmt.Errorf("drop saved connection: %w", err)
	}
	return restore, nil
}

// writeBackupTargetKeys stores the typed key pair and drops any borrowed reference.
func (rt *Router) writeBackupTargetKeys(ctx context.Context, id string, req updateBackupTargetRequest) error {
	if req.Provider == backupProviderSFTP {
		if err := rt.setSFTPSecrets(ctx, id, req.AccessKeyID, req.SecretAccessKey, req.PrivateKey, req.PrivateKeyPassphrase); err != nil {
			return fmt.Errorf("set sftp credentials: %w", err)
		}
		return nil
	}
	ns := store.BackupTargetSecretsKey(id)
	if err := rt.backupSecrets.SetValue(ctx, ns, "access_key_id", req.AccessKeyID); err != nil {
		return fmt.Errorf("set access_key_id: %w", err)
	}
	if err := rt.backupSecrets.SetValue(ctx, ns, "secret_access_key", req.SecretAccessKey); err != nil {
		return fmt.Errorf("set secret_access_key: %w", err)
	}
	if err := rt.dropConnectionRef(ctx, id); err != nil {
		return fmt.Errorf("drop saved connection: %w", err)
	}
	return nil
}

// renameCloudTarget is the only update of a cloud drive target: its destination and key change by reconnecting.
func (rt *Router) renameCloudTarget(w http.ResponseWriter, r *http.Request, current store.BackupTarget, req updateBackupTargetRequest) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	if err := descriptorProblem(map[string]string{"name": name}); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	changed := func(got, have string) bool { return got != "" && got != have }
	if changed(req.Endpoint, current.Endpoint) || changed(req.Bucket, current.Bucket) || changed(req.Region, current.Region) ||
		req.AccessKeyID != "" || req.SecretAccessKey != "" || req.UseConnection != "" {
		writeError(w, http.StatusBadRequest, "only the name of a cloud drive target can change, reconnect it to sign in again")
		return
	}
	if err := rt.backupTargets.UpdateBackupTarget(r.Context(), current.ID, name, current.Provider, current.Endpoint, current.Region, current.Bucket); err != nil {
		rt.internalError(w, "api: rename cloud backup target failed", err, slog.String("id", current.ID))
		return
	}
	rt.writeUpdatedBackupTarget(w, r, current.ID, "")
}

// writeUpdatedBackupTarget answers an update; ref is the connection it just switched to, if any.
func (rt *Router) writeUpdatedBackupTarget(w http.ResponseWriter, r *http.Request, id, ref string) {
	updated, err := rt.backupTargets.GetBackupTarget(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: update backup target: reload after update failed", err, slog.String("id", id))
		return
	}
	out, err := rt.backupTargetView(r, updated)
	if err != nil {
		rt.internalError(w, "api: backup target: connection access", err, slog.String("id", id))
		return
	}
	if ref != "" {
		out.Warnings = connectionWarnings(updated, ref)
	}
	writeJSON(w, http.StatusOK, out)
}

// switchToConnection saves moved with a saved connection's reference and drops its own key, which
// would otherwise win over the reference. It writes the error answer itself.
func (rt *Router) switchToConnection(w http.ResponseWriter, r *http.Request, moved store.BackupTarget, ref string) bool {
	rt.backupTargetKeyMu.Lock()
	defer rt.backupTargetKeyMu.Unlock()
	if !rt.authorizeTargetConnection(w, r, moved, ref) {
		return false
	}
	borrowers, err := rt.targetsBorrowingFrom(r.Context(), store.ConnectionRefBackupTarget+moved.ID)
	if err != nil {
		rt.internalError(w, "api: update backup target: list borrowers failed", err, slog.String("id", moved.ID))
		return false
	}
	if len(borrowers) > 0 {
		writeError(w, http.StatusConflict, "this target lends its key to: "+strings.Join(borrowers, ", "))
		return false
	}
	sealer, ok := rt.backupSecrets.(backupSecretsSealer)
	if !ok {
		writeError(w, http.StatusNotImplemented, "saved connections cannot be used for backup targets on this control plane")
		return false
	}
	err = sealer.SetValueWith(r.Context(), store.BackupTargetSecretsKey(moved.ID), objectstore.ConnectionRefKey, ref, func(sealed []byte) error {
		return rt.backupTargets.SwitchBackupTargetToConnection(r.Context(), moved, objectstore.ConnectionRefKey, sealed)
	})
	var inUse *store.BackupTargetInUseError
	switch {
	case errors.Is(err, store.ErrBackupTargetNotFound):
		writeError(w, http.StatusNotFound, "backup target not found")
	case errors.As(err, &inUse):
		writeError(w, http.StatusConflict, "this target must keep its own key while it is used by "+strings.Join(inUse.Blockers, "; ")+"; detach the apps and remove the buckets first")
	case err != nil:
		rt.internalError(w, "api: update backup target: switch to connection failed", err, slog.String("id", moved.ID))
	}
	return err == nil
}

// dropConnectionRef removes a borrowed reference once the target holds its own key pair.
func (rt *Router) dropConnectionRef(ctx context.Context, targetID string) error {
	ns := store.BackupTargetSecretsKey(targetID)
	if d, ok := rt.backupSecrets.(interface {
		DeleteValue(ctx context.Context, serviceName, envKey string) error
	}); ok {
		return d.DeleteValue(ctx, ns, objectstore.ConnectionRefKey) //nolint:wrapcheck // callers log with context
	}
	return rt.backupSecrets.SetValue(ctx, ns, objectstore.ConnectionRefKey, "") //nolint:wrapcheck // callers log with context
}

// storageCreds is nil when this control plane cannot read stored credentials back.
func (rt *Router) storageCreds() *objectstore.StorageCreds {
	reader, ok := rt.backupSecrets.(backup.SecretsResolver)
	if !ok {
		return nil
	}
	conns, _ := any(rt.apps).(objectstore.ConnectionStore)
	return &objectstore.StorageCreds{Store: conns, Secrets: reader}
}

// connectionStorage names the compatibility rule for a target: its provider, or the one its endpoint belongs to.
func connectionStorage(t store.BackupTarget) string {
	if t.Provider != store.BackupProviderCustom {
		return t.Provider
	}
	u, err := url.Parse(t.Endpoint)
	if err != nil {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	for _, rule := range connhub.StorageRules() {
		for _, hint := range rule.HostHints {
			if strings.Contains(host, hint) {
				return rule.Storage
			}
		}
	}
	return ""
}

// connectionWarnings repeats what the compatible connections list said about ref.
func connectionWarnings(t store.BackupTarget, ref string) []string {
	if strings.HasPrefix(ref, connhub.KindBackup+":") {
		return nil
	}
	storage := connectionStorage(t)
	for _, rule := range connhub.StorageRules() {
		if rule.Storage == storage && rule.FullAccountKey {
			return []string{connhub.WarnFullAccountKey}
		}
	}
	return nil
}

// connectionSourceVisible applies the source's own access rule on top of the hub's: cloud accounts
// have grants and an owning team, and strict isolation hides backup targets.
func (rt *Router) connectionSourceVisible(r *http.Request, ref string) (bool, error) {
	kind, id, _ := strings.Cut(ref, ":")
	switch kind {
	case connhub.KindBackup:
		hidden, err := rt.backupTargetsHidden(r)
		return err == nil && !hidden, err
	case connhub.KindCloudAccount, connhub.KindNodeProvider:
	default:
		return true, nil
	}
	st, ok := rt.cloudAcctStore()
	if !ok {
		return false, nil
	}
	if kind == connhub.KindNodeProvider {
		// The default account holds the same secret as the provider connection.
		id = store.DefaultCloudAccountID(id)
	}
	a, err := st.GetCloudAccount(r.Context(), id)
	if errors.Is(err, store.ErrCloudAccountNotFound) {
		return kind == connhub.KindNodeProvider, nil
	}
	if err != nil {
		return false, fmt.Errorf("load cloud account: %w", err)
	}
	seen, err := rt.cloudAccountVisible(r, st, []store.CloudAccount{a})
	return len(seen) == 1, err
}

// authorizeTargetConnection lets a target borrow a key only when the compatible connections list
// would offer that connection to this caller, and the key can really be used. It writes the answer itself.
func (rt *Router) authorizeTargetConnection(w http.ResponseWriter, r *http.Request, t store.BackupTarget, ref string) bool {
	creds := rt.storageCreds()
	if creds == nil {
		writeError(w, http.StatusNotImplemented, "saved connections cannot be used for backup targets on this control plane")
		return false
	}
	c, ok := rt.loadBindableConnection(w, r, ref)
	if !ok {
		return false
	}
	if visible, err := rt.connectionSourceVisible(r, ref); err != nil {
		rt.internalError(w, "api: backup target: connection source access", err)
		return false
	} else if !visible {
		writeError(w, http.StatusNotFound, msgConnectionNotFound)
		return false
	}
	// The checks above already proved access to this one connection.
	list := connhub.ReusableFor(connhub.Consumer{Storage: connectionStorage(t)}, []connhub.Connection{c},
		connhub.Target{Type: consumerBackupTarget}, func(connhub.Connection) bool { return true })
	if len(list.Candidates) == 0 {
		writeError(w, http.StatusBadRequest, "this connection cannot be used for this backup target")
		return false
	}
	if err := creds.Check(r.Context(), t, ref); errors.Is(err, objectstore.ErrConnectionUnusable) {
		writeError(w, http.StatusBadRequest, err.Error())
		return false
	} else if err != nil {
		rt.internalError(w, "api: backup target: check connection failed", err)
		return false
	}
	return true
}

// authorizeKeptKey guards an update that sends no new key: the stored one only follows an unchanged
// provider and endpoint, and a borrowed one needs access to its connection for any new use. It writes the answer itself.
func (rt *Router) authorizeKeptKey(w http.ResponseWriter, r *http.Request, current, moved store.BackupTarget) bool {
	if backupTargetDestination(current.Provider, current.Endpoint, current.Region) != backupTargetDestination(moved.Provider, moved.Endpoint, moved.Region) {
		writeError(w, http.StatusBadRequest, "changing the provider or endpoint requires access_key_id and secret_access_key in the same request")
		return false
	}
	creds := rt.storageCreds()
	if creds == nil || moved == current {
		return true
	}
	ref, err := creds.ConnectionRef(r.Context(), current.ID)
	if err != nil {
		rt.internalError(w, "api: update backup target: read connection failed", err, slog.String("id", current.ID))
		return false
	}
	return ref == "" || rt.authorizeTargetConnection(w, r, moved, ref)
}

// backupTargetView adds where the key comes from; the ref is left out for callers who may not read that connection.
func (rt *Router) backupTargetView(r *http.Request, t store.BackupTarget) (backupTargetResource, error) {
	out := toBackupTargetResource(t)
	creds := rt.storageCreds()
	if creds == nil {
		return out, nil
	}
	ref, err := creds.ConnectionRef(r.Context(), t.ID)
	if err != nil {
		// The view grants nothing, and one unreadable key must not hide every target.
		rt.logger.Warn("api: backup target: read connection failed", slog.String("id", t.ID), slog.String("error", err.Error()))
		return out, nil
	}
	if ref == "" {
		return out, nil
	}
	out.UsesConnection = true
	c, err := rt.connectionHub().Get(r.Context(), ref)
	if errors.Is(err, connhub.ErrNotFound) {
		return out, nil
	}
	if err != nil {
		return out, fmt.Errorf("load connection: %w", err)
	}
	ok, err := rt.connectionReadable(r, c)
	if err == nil && ok {
		ok, err = rt.connectionSourceVisible(r, ref)
	}
	if err != nil {
		return out, err
	}
	if ok {
		out.ConnectionRef = ref
	}
	return out, nil
}

func (rt *Router) writeBackupTarget(w http.ResponseWriter, r *http.Request, t store.BackupTarget) {
	out, err := rt.backupTargetView(r, t)
	if err != nil {
		rt.internalError(w, "api: backup target: connection access", err, slog.String("id", t.ID))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// targetsBorrowingFrom names the targets that take their key from any of refs.
func (rt *Router) targetsBorrowingFrom(ctx context.Context, refs ...string) ([]string, error) {
	creds := rt.storageCreds()
	if creds == nil {
		return nil, nil
	}
	targets, err := rt.backupTargets.ListBackupTargets(ctx)
	if err != nil {
		return nil, fmt.Errorf("list backup targets: %w", err)
	}
	var names []string
	for _, t := range targets {
		// A target cannot borrow from itself, and its own unreadable key must not block its removal.
		if slices.Contains(refs, store.ConnectionRefBackupTarget+t.ID) {
			continue
		}
		ref, err := creds.ConnectionRef(ctx, t.ID)
		if err != nil {
			return nil, fmt.Errorf("read connection: %w", err)
		}
		if ref != "" && slices.Contains(refs, ref) {
			names = append(names, t.Name)
		}
	}
	return names, nil
}

// handleDeleteBackupTarget handles DELETE /api/v1/backup-targets/{id}.
// AbilityWriteSensitive, same as create: deleting the row that gates
// access to a set of live bucket credentials is a sensitive operation
// even though this handler itself never reads the credential values.
// The retire wipes the stored credentials in the same transaction.
func (rt *Router) handleDeleteBackupTarget(w http.ResponseWriter, r *http.Request) {
	if hidden, err := rt.backupTargetsHidden(r); err != nil {
		rt.internalError(w, "api: delete backup target: resolve caller", err)
		return
	} else if hidden {
		writeError(w, http.StatusNotFound, "backup target not found")
		return
	}
	rt.retireBackupTarget(w, r, r.PathValue("id"), "backup target")
}

// retireBackupTarget answers 409 with the live references, or detaches the
// history of deleted resources and records how many rows were detached.
func (rt *Router) retireBackupTarget(w http.ResponseWriter, r *http.Request, id, noun string) {
	// A built-in bucket's hidden row goes only with its bucket.
	target, err := rt.backupTargets.GetBackupTarget(r.Context(), id)
	if err != nil && !errors.Is(err, store.ErrBackupTargetNotFound) {
		rt.internalError(w, "api: delete "+noun+": load failed", err, slog.String("id", id))
		return
	}
	if err == nil && target.Provider == store.ProviderBuiltin {
		writeError(w, http.StatusNotFound, noun+" not found")
		return
	}
	if rt.refuseStandbyTargetChange(w, r, id) {
		return
	}
	rt.backupTargetKeyMu.Lock()
	defer rt.backupTargetKeyMu.Unlock()
	if borrowers, err := rt.targetsBorrowingFrom(r.Context(), store.ConnectionRefBackupTarget+id); err != nil {
		rt.internalError(w, "api: delete "+noun+": check borrowed keys failed", err, slog.String("id", id))
		return
	} else if len(borrowers) > 0 {
		writeError(w, http.StatusConflict, noun+" is still in use: its key is used by backup targets "+strings.Join(borrowers, ", ")+"; give those their own keys or remove them first")
		return
	}
	r2Token := rt.mintedR2Token(r.Context(), id)
	res, err := rt.backupTargets.RetireBackupTarget(r.Context(), id)
	var inUse *store.BackupTargetInUseError
	switch {
	case errors.Is(err, store.ErrBackupTargetNotFound):
		writeError(w, http.StatusNotFound, noun+" not found")
		return
	case errors.As(err, &inUse):
		writeError(w, http.StatusConflict, noun+" is still in use by "+strings.Join(inUse.Blockers, "; ")+"; "+inUse.Remedy())
		return
	case err != nil && strings.Contains(err.Error(), "FOREIGN KEY"):
		writeError(w, http.StatusConflict, noun+" is still referenced by other records; remove those first")
		return
	case err != nil:
		rt.internalError(w, "api: delete "+noun+": retire failed", err, slog.String("id", id))
		return
	}
	rt.auditBackupTargetDeleted(r, id, res)
	rt.revokeRetiredR2Token(r, r2Token)
	w.WriteHeader(http.StatusNoContent)
}

func (rt *Router) auditBackupTargetDeleted(r *http.Request, id string, res store.RetireResult) {
	if rt.auditLog == nil {
		return
	}
	entryID, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: backup target delete audit id failed", slog.String("error", err.Error()))
		return
	}
	a := rt.accessActor(r)
	detail, _ := json.Marshal(map[string]any{"target_id": id, "detached_history_rows": res.Detached, "pruned_failed_attempts": res.Pruned})
	entry := store.AuditEntry{
		ID: entryID, ActorType: a.kind, ActorID: a.id, ActorName: a.name,
		Ability: AbilityWriteSensitive, Method: r.Method, Path: r.URL.Path, StatusCode: http.StatusNoContent,
		RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		ClientKind: clientKindFromUserAgent(r.Header.Get("User-Agent")),
		Action:     "backup_target.deleted", Detail: string(detail),
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), entry); err != nil {
		rt.logger.Warn("api: backup target delete audit save failed", slog.String("error", err.Error()))
	}
}

type sftpHostKeyRequest struct {
	Endpoint string `json:"endpoint"`
}

type sftpHostKeyResponse struct {
	HostKey     string `json:"host_key"`
	KeyType     string `json:"key_type"`
	Fingerprint string `json:"fingerprint"`
}

// handleScanSFTPHostKey handles POST /api/v1/backup-targets/sftp-host-key: it reads the key a server
// offers so the user can verify it out of band and pin it. It sends no credentials and stores nothing.
func (rt *Router) handleScanSFTPHostKey(w http.ResponseWriter, r *http.Request) {
	if hidden, err := rt.backupTargetsHidden(r); err != nil {
		rt.internalError(w, "api: scan sftp host key: resolve caller", err)
		return
	} else if hidden {
		writeError(w, http.StatusNotFound, "backup target not found")
		return
	}
	var req sftpHostKeyRequest
	if !decodeReq(w, r, &req) {
		return
	}
	if _, _, err := backup.SFTPHostPort(req.Endpoint); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !rt.allowSFTPScan(r) {
		writeError(w, http.StatusTooManyRequests, "too many host key scans, try again in a minute")
		return
	}
	// One answer for every failure, so the endpoint cannot be used to map internal networks.
	fail := func(err error) {
		rt.logger.Debug("api: sftp host key scan failed", slog.String("error", err.Error()))
		writeError(w, http.StatusBadGateway, sftpScanFailed)
	}
	if err := backup.ValidateSFTPHost(r.Context(), req.Endpoint); err != nil {
		fail(err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), backupTargetTestTimeout)
	defer cancel()
	key, err := backup.ScanSFTPHostKey(ctx, req.Endpoint)
	if err != nil {
		fail(err)
		return
	}
	algo, fp, _ := backup.ParseSFTPHostKey(key)
	writeJSON(w, http.StatusOK, sftpHostKeyResponse{HostKey: key, KeyType: algo, Fingerprint: fp})
}

// handleTestBackupTarget handles POST /api/v1/backup-targets/{id}/test:
// probes the stored credentials against the target's configured bucket
// with a HeadBucket call (internal/backup.S3Tester), no upload or delete
// involved. Catches a bad or stale credential, or a renamed/deleted
// bucket, before the next scheduled backup fails against it silently,
// the same "verify a stored credential by actually using it, once, on
// demand" shape handleTestRegistryCredential already establishes for
// registry credentials.
func (rt *Router) handleTestBackupTarget(w http.ResponseWriter, r *http.Request) {
	if hidden, err := rt.backupTargetsHidden(r); err != nil {
		rt.internalError(w, "api: test backup target: resolve caller", err)
		return
	} else if hidden {
		writeError(w, http.StatusNotFound, "backup target not found")
		return
	}
	if rt.backupTargetTester == nil {
		writeError(w, http.StatusNotImplemented, "backup target testing is not configured on this control plane (no master key set)")
		return
	}

	id := r.PathValue("id")
	if _, err := rt.userBackupTarget(r.Context(), id); errors.Is(err, store.ErrBackupTargetNotFound) {
		writeError(w, http.StatusNotFound, "backup target not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: test backup target: load failed", err, slog.String("id", id))
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), backupTargetTestTimeout)
	defer cancel()
	err := rt.backupTargetTester.TestTarget(ctx, id)
	rt.recordBackupTargetTest(r.Context(), id, err)
	if err != nil {
		writeBackupTargetTestError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// BackupTargetProber is the optional richer test: latency and free space.
type BackupTargetProber interface {
	ProbeTarget(ctx context.Context, targetID string) (backup.TestReport, error)
}

// handleProbeBackupTarget handles POST /api/v1/backup-targets/{id}/probe: the test-connection
// check, answering 200 with {ok, latency_ms, free_bytes?} instead of an empty 204.
func (rt *Router) handleProbeBackupTarget(w http.ResponseWriter, r *http.Request) {
	if hidden, err := rt.backupTargetsHidden(r); err != nil {
		rt.internalError(w, "api: probe backup target: resolve caller", err)
		return
	} else if hidden {
		writeError(w, http.StatusNotFound, "backup target not found")
		return
	}
	prober, ok := rt.backupTargetTester.(BackupTargetProber)
	if !ok || rt.backupTargetTester == nil {
		writeError(w, http.StatusNotImplemented, "backup target testing is not configured on this control plane (no master key set)")
		return
	}
	id := r.PathValue("id")
	if _, err := rt.userBackupTarget(r.Context(), id); errors.Is(err, store.ErrBackupTargetNotFound) {
		writeError(w, http.StatusNotFound, "backup target not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: probe backup target: load failed", err, slog.String("id", id))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), backupTargetTestTimeout)
	defer cancel()
	rep, err := prober.ProbeTarget(ctx, id)
	rt.recordBackupTargetTest(r.Context(), id, err)
	if err != nil {
		writeBackupTargetTestError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

// writeBackupTargetTestError answers 422 for a local folder fault, which the
// caller fixes on the server, and 502 for a storage endpoint fault.
func writeBackupTargetTestError(w http.ResponseWriter, err error) {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		writeJSON(w, http.StatusUnprocessableEntity, apiError{Error: backupTargetTestErrorMessage(err), Code: errCodeBackupFolderUnusable, RequestID: w.Header().Get(requestIDHeader)})
		return
	}
	writeError(w, http.StatusBadGateway, backupTargetTestErrorMessage(err))
}

// backupTargetTestErrorMessage classifies a failed TestTarget error into
// the two specific reasons HeadBucket's own contract can actually
// distinguish (see api_op_HeadBucket.go's doc comment: a generic 403 for
// a rejected credential, a generic 404 for a missing bucket, no body
// either way) versus everything else (endpoint unreachable, TLS
// failure, timeout). Never includes the access key or secret: the
// wrapped error carries only the endpoint's own HTTP response, which
// never echoes back what it was given, the same guarantee
// registryAuthTestErrorMessage's own doc comment relies on.
func backupTargetTestErrorMessage(err error) string {
	var respErr *smithyhttp.ResponseError
	if errors.As(err, &respErr) {
		switch respErr.HTTPStatusCode() {
		case http.StatusUnauthorized, http.StatusForbidden:
			return "authentication rejected by the storage endpoint: check the access key id and secret access key; the key needs s3:ListBucket on the bucket and s3:PutObject, s3:GetObject and s3:DeleteObject on its objects"
		case http.StatusMovedPermanently, http.StatusBadRequest:
			return "the storage endpoint refused the request, usually because the bucket is in another region: check the region"
		case http.StatusNotFound:
			return "bucket not found at the configured endpoint: check the bucket name, region, and endpoint"
		}
	}
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		return "could not use the local backup folder: check it exists, is a directory and the server can write to it (" + pathErr.Err.Error() + ")"
	}
	if errors.Is(err, backup.ErrNotS3Endpoint) {
		return "the endpoint did not answer like an S3 API: check that it is the S3 API address and port, not a web console"
	}
	var opErr *net.OpError
	var dnsErr *net.DNSError
	if errors.As(err, &opErr) || errors.As(err, &dnsErr) || errors.Is(err, context.DeadlineExceeded) {
		return "could not reach backup target: no answer from the endpoint, check its host and port"
	}
	return fmt.Sprintf("could not reach backup target: %s", err.Error())
}

// randomBackupTargetID mirrors randomNodeJoinTokenID's exact shape
// (internal/api/nodes.go): 9 random bytes, URL-safe base64, a short
// type prefix. Duplicated rather than shared, the same "different
// resource, different ID space, nothing depends on them being
// interchangeable" reasoning randomNodeJoinTokenID's own doc comment
// gives for not sharing with randomTokenID either.
func randomBackupTargetID() (string, error) {
	buf := make([]byte, 9)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("api: generate backup target id: %w", err)
	}
	return "bkt_" + base64.RawURLEncoding.EncodeToString(buf), nil
}

// handleGetBackupTargetFields handles GET /api/v1/backup-targets/field-descriptors: the one field
// registry the CLI, the dashboard form and the docs are built from.
func (rt *Router) handleGetBackupTargetFields(w http.ResponseWriter, _ *http.Request) {
	res, ok := fielddesc.Get(fielddesc.BackupTarget)
	if !ok {
		rt.internalError(w, "field descriptors", errors.New("field descriptors unavailable"))
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// localBackupStatusResource is the local disk backup outcome of this process
// plus the live retention settings; absent times mean it has not happened yet.
type localBackupStatusResource struct {
	LastOKAt   *time.Time `json:"last_ok_at,omitempty"`
	LastSkipAt *time.Time `json:"last_skip_at,omitempty"`
	LastSkip   string     `json:"last_skip,omitempty"`
	Keep       int        `json:"keep"`
	MinFreeMB  int        `json:"min_free_mb"`
}

// handleLocalBackupStatus handles GET /api/v1/backup-targets/local-status.
// It carries no target data, so it is instance-level like the field descriptors.
func (rt *Router) handleLocalBackupStatus(w http.ResponseWriter, _ *http.Request) {
	st := backup.LastLocalStatus()
	out := localBackupStatusResource{
		LastOKAt: optTime(st.LastOKAt), LastSkipAt: optTime(st.LastSkipAt), LastSkip: st.LastSkip,
	}
	if rs := rt.RuntimeSettings(); rs != nil {
		ctx := context.Background()
		out.Keep = rs.Int(ctx, runtimesettings.KeyBackupLocalKeep)
		out.MinFreeMB = rs.Int(ctx, runtimesettings.KeyBackupLocalMinFreeMB)
	}
	writeJSON(w, http.StatusOK, out)
}
