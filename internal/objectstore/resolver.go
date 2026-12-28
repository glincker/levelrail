package objectstore

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

// ErrNodeDestination is returned when an S3 client is requested for a node directory destination.
var ErrNodeDestination = errors.New("objectstore: this destination is a node directory, which backups can use but S3 features (archives, buckets, cache) cannot")

// ErrBlobDestination is returned when an S3 client is requested for an Azure Blob destination.
var ErrBlobDestination = errors.New("objectstore: this destination is Azure Blob, which backups can use but S3 features (archives, buckets, cache) cannot")

// TargetStore is the storage-destination lookup surface the resolver needs.
type TargetStore interface {
	GetBackupTarget(ctx context.Context, id string) (store.BackupTarget, error)
	GetStorageOptions(ctx context.Context, targetID string) (store.StorageOptions, bool, error)
}

// SecretsResolver reads a stored credential.
type SecretsResolver interface {
	Resolve(ctx context.Context, serviceName, envKey string) (string, error)
}

// Resolver builds a Client for a stored storage destination.
type Resolver struct {
	Store   TargetStore
	Secrets SecretsResolver
	// HTTPClient overrides the SSRF-guarded default, for tests.
	HTTPClient *http.Client
	// MaxAttempts bounds SDK retries per request; zero means the default.
	MaxAttempts int
}

// Client resolves targetID's settings and credentials into a Client.
func (r *Resolver) Client(ctx context.Context, targetID string) (*Client, store.BackupTarget, error) {
	cfg, target, err := r.Config(ctx, targetID)
	if err != nil {
		return nil, store.BackupTarget{}, err
	}
	c, err := New(cfg)
	if err != nil {
		return nil, store.BackupTarget{}, err
	}
	return c, target, nil
}

// Config resolves targetID's settings and decrypted credentials. The result
// carries secrets: hand it to a client, never to a log or an API response.
func (r *Resolver) Config(ctx context.Context, targetID string) (Config, store.BackupTarget, error) {
	target, err := r.Store.GetBackupTarget(ctx, targetID)
	if err != nil {
		return Config{}, store.BackupTarget{}, fmt.Errorf("objectstore: get destination %q: %w", targetID, err)
	}
	if strings.HasPrefix(target.Endpoint, store.AgentEndpointScheme) {
		return Config{}, store.BackupTarget{}, ErrNodeDestination
	}
	if strings.HasPrefix(target.Endpoint, store.AzureEndpointScheme) || isCloudDrive(target.Endpoint) {
		return Config{}, store.BackupTarget{}, ErrBlobDestination
	}
	opts, ok, err := r.Store.GetStorageOptions(ctx, targetID)
	if err != nil {
		return Config{}, store.BackupTarget{}, fmt.Errorf("objectstore: %w", err)
	}
	pathStyle := target.Endpoint != ""
	if ok {
		pathStyle = opts.PathStyle
	}

	key := store.BackupTargetSecretsKey(targetID)
	creds := r.creds()
	accessKeyID, err := creds.Resolve(ctx, key, accessKeyIDKey)
	if err != nil {
		return Config{}, store.BackupTarget{}, fmt.Errorf("objectstore: resolve access key id for %q: %w", targetID, err)
	}
	secret, err := creds.Resolve(ctx, key, secretAccessKeyKey)
	if err != nil {
		return Config{}, store.BackupTarget{}, fmt.Errorf("objectstore: resolve secret access key for %q: %w", targetID, err)
	}

	cfg := Config{
		Endpoint: target.Endpoint, Region: target.Region, Bucket: target.Bucket,
		AccessKeyID: accessKeyID, SecretAccessKey: secret, PathStyle: pathStyle, HTTPClient: r.HTTPClient, MaxAttempts: r.MaxAttempts,
	}
	if target.Provider == store.ProviderBuiltin {
		if err := r.builtinConfig(ctx, &cfg); err != nil {
			return Config{}, store.BackupTarget{}, err
		}
	}
	return cfg, target, nil
}

// creds follows saved connections when the store can read them.
func (r *Resolver) creds() *StorageCreds {
	conns, _ := r.Store.(ConnectionStore)
	return &StorageCreds{Store: conns, Secrets: r.Secrets}
}

// builtinConfig is the one path allowed to reach a loopback endpoint, and only for rows the server wrote.
func (r *Resolver) builtinConfig(ctx context.Context, cfg *Config) error {
	if !strings.HasPrefix(cfg.Endpoint, "http://127.0.0.1:") {
		return fmt.Errorf("objectstore: built-in storage is not ready yet")
	}
	cfg.PathStyle, cfg.Region, cfg.NoPresign = true, BuiltinRegion, true
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = NewLoopbackClient()
	}
	settings, ok := r.Store.(BuiltinSettingsReader)
	if !ok {
		return nil
	}
	host, err := settings.PublicObjectHost(ctx)
	if err != nil {
		return fmt.Errorf("objectstore: %w", err)
	}
	if host != "" {
		cfg.PresignEndpoint, cfg.NoPresign = "https://"+host, false
	}
	return nil
}

// isCloudDrive reports consumer drive targets, which do not speak S3.
func isCloudDrive(endpoint string) bool {
	return strings.HasPrefix(endpoint, store.GDriveEndpointScheme) || strings.HasPrefix(endpoint, store.DropboxEndpointScheme) ||
		strings.HasPrefix(endpoint, store.OneDriveEndpointScheme)
}
