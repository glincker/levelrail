package objectstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
)

// Keys inside a destination's own secrets namespace.
const (
	accessKeyIDKey     = "access_key_id"
	secretAccessKeyKey = "secret_access_key" //nolint:gosec // field name, not a credential

	// ConnectionRefKey holds the saved connection a destination borrows its key from. It is a
	// reference, never a key, and goes away with the destination's namespace.
	ConnectionRefKey = "connection_ref"
)

// Ref prefixes of connections that can hold an S3 key pair, as the connection hub mints them.
const (
	refCloudAccount = "cloudaccount:"
	refNodeProvider = "nodeprovider:"
	refBackup       = "backup:"
)

// ErrConnectionUnusable marks a saved connection that cannot feed a destination. Its text is safe to show.
var ErrConnectionUnusable = errors.New("the saved connection cannot be used")

func unusable(why string) error { return fmt.Errorf("%w: %s", ErrConnectionUnusable, why) }

// isValueNotFound is the one resolver error that means nothing is stored; every other one refuses.
func isValueNotFound(err error) bool {
	var nf interface{ SecretValueNotFound() }
	return errors.As(err, &nf)
}

// ConnectionStore reads the rows behind a saved connection.
type ConnectionStore interface {
	GetBackupTarget(ctx context.Context, id string) (store.BackupTarget, error)
	GetCloudAccount(ctx context.Context, id string) (store.CloudAccount, error)
	GetConnectionMeta(ctx context.Context, ref string) (store.ConnectionMeta, error)
}

// StorageCreds reads a destination's key pair, following its connection reference when it holds no
// key of its own. It is itself a SecretsResolver, so it can stand in wherever one is wired.
type StorageCreds struct {
	Store   ConnectionStore
	Secrets SecretsResolver
}

// Resolve answers like the wrapped resolver, except for the key pair of a destination that borrows one.
func (s *StorageCreds) Resolve(ctx context.Context, serviceName, envKey string) (string, error) {
	// ref: 1bcce623ffba
	id, ok := strings.CutPrefix(serviceName, store.BackupTargetSecretsKey(""))
	if !ok || (envKey != accessKeyIDKey && envKey != secretAccessKeyKey) {
		return s.Secrets.Resolve(ctx, serviceName, envKey) //nolint:wrapcheck // callers match the wrapped resolver's errors
	}
	v, err := s.Secrets.Resolve(ctx, serviceName, envKey)
	if err == nil && v != "" {
		return v, nil
	}
	if err != nil && !isValueNotFound(err) {
		return "", err //nolint:wrapcheck // callers match the wrapped resolver's errors
	}
	ref, rerr := s.ConnectionRef(ctx, id)
	if rerr != nil {
		return "", rerr
	}
	if ref == "" {
		return v, err //nolint:wrapcheck // callers match the wrapped resolver's errors
	}
	if s.Store == nil {
		return "", unusable("saved connections are not available here")
	}
	target, terr := s.Store.GetBackupTarget(ctx, id)
	if terr != nil {
		return "", fmt.Errorf("objectstore: get destination %q: %w", id, terr)
	}
	pair, perr := s.borrow(ctx, target, ref)
	if perr != nil {
		return "", perr
	}
	if envKey == accessKeyIDKey {
		return pair.AccessKeyID, nil
	}
	return pair.SecretAccessKey, nil
}

// ConnectionRef is the connection targetID borrows its key from; "" when it borrows none. An error
// means nobody knows, so callers that guard a key must refuse.
func (s *StorageCreds) ConnectionRef(ctx context.Context, targetID string) (string, error) {
	ns := store.BackupTargetSecretsKey(targetID)
	// A key written later, by any update path, always replaces the reference.
	own, err := s.Secrets.Resolve(ctx, ns, accessKeyIDKey)
	if err != nil && !isValueNotFound(err) {
		return "", fmt.Errorf("objectstore: read key of destination %q: %w", targetID, err)
	}
	if err == nil && own != "" {
		return "", nil
	}
	ref, err := s.Secrets.Resolve(ctx, ns, ConnectionRefKey)
	if isValueNotFound(err) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("objectstore: read connection of destination %q: %w", targetID, err)
	}
	return ref, nil
}

// Check reports whether ref can feed target right now, without handing out the key.
func (s *StorageCreds) Check(ctx context.Context, target store.BackupTarget, ref string) error {
	if s.Store == nil {
		return unusable("saved connections are not available here")
	}
	_, err := s.borrow(ctx, target, ref)
	return err
}

// Borrow returns ref's key pair for a probe of target. The keys must not leave the server.
func (s *StorageCreds) Borrow(ctx context.Context, target store.BackupTarget, ref string) (accessKeyID, secretAccessKey string, err error) {
	if s.Store == nil {
		return "", "", unusable("saved connections are not available here")
	}
	pair, err := s.borrow(ctx, target, ref)
	return pair.AccessKeyID, pair.SecretAccessKey, err
}

type keyPair struct {
	AccessKeyID     string `json:"access_key_id"`
	SecretAccessKey string `json:"secret_access_key"`
	SessionToken    string `json:"session_token"`
	RoleARN         string `json:"role_arn"`
}

// borrow re-checks scope and destination on every read, so a connection that was narrowed, or a
// destination that was pointed elsewhere, stops working instead of leaking the key.
func (s *StorageCreds) borrow(ctx context.Context, target store.BackupTarget, ref string) (keyPair, error) {
	meta, err := s.Store.GetConnectionMeta(ctx, ref)
	if err != nil && !errors.Is(err, store.ErrConnectionMetaNotFound) {
		return keyPair{}, fmt.Errorf("objectstore: %w", err)
	}
	if meta.ScopeType != "" && meta.ScopeType != store.ConnectionScopeInstance {
		return keyPair{}, unusable("it is limited to one app or organization, and backup targets are shared by the whole instance")
	}

	var pair keyPair
	switch {
	case strings.HasPrefix(ref, refCloudAccount):
		pair, err = s.fromAccount(ctx, target, strings.TrimPrefix(ref, refCloudAccount))
	case strings.HasPrefix(ref, refNodeProvider):
		provider := strings.TrimPrefix(ref, refNodeProvider)
		// The default account shares this secret, so its owner and status rule here too.
		id := store.DefaultCloudAccountID(provider)
		if _, aerr := s.Store.GetCloudAccount(ctx, id); aerr == nil {
			return s.borrow(ctx, target, refCloudAccount+id)
		} else if !errors.Is(aerr, store.ErrCloudAccountNotFound) {
			return keyPair{}, fmt.Errorf("objectstore: %w", aerr)
		}
		pair, err = s.fromBundle(ctx, target, provider, store.NodeProviderSecretsKey(provider))
	case strings.HasPrefix(ref, refBackup):
		pair, err = s.fromTarget(ctx, target, strings.TrimPrefix(ref, refBackup))
	default:
		return keyPair{}, unusable("this kind of connection holds no storage key")
	}
	if err != nil {
		return keyPair{}, err
	}
	secretmask.AddNamed(store.BackupTargetSecretsKey(target.ID), secretAccessKeyKey, pair.SecretAccessKey)
	return pair, nil
}

func (s *StorageCreds) fromAccount(ctx context.Context, target store.BackupTarget, id string) (keyPair, error) {
	a, err := s.Store.GetCloudAccount(ctx, id)
	if errors.Is(err, store.ErrCloudAccountNotFound) {
		return keyPair{}, unusable("it no longer exists")
	}
	if err != nil {
		return keyPair{}, fmt.Errorf("objectstore: %w", err)
	}
	// The owning team decides, not the sidecar: its scope defaults to instance when a health row is written.
	if a.TeamID != "" && a.TeamID != store.DefaultTeamID {
		return keyPair{}, unusable("it belongs to one organization, and backup targets are shared by the whole instance")
	}
	if a.Status == store.CloudAccountStatusDisabled {
		return keyPair{}, unusable("the account is disabled")
	}
	credentialRef := a.CredentialRef
	if credentialRef == "" {
		credentialRef = store.NodeProviderSecretsKey(a.Provider)
	}
	return s.fromBundle(ctx, target, a.Provider, credentialRef)
}

// accountHosts pins an account key to its provider's S3 hosts. Broader suffixes would admit
// customer machines, which cloud providers also name under their own domain.
var accountHosts = map[string]*regexp.Regexp{
	"aws":      regexp.MustCompile(`^s3(-fips|-accelerate)?(\.dualstack)?(\.[a-z]{2}(-[a-z]+)+-[0-9]+)?\.amazonaws\.com$`),
	"scaleway": regexp.MustCompile(`^s3\.[a-z]{2}-[a-z]{3}\.scw\.cloud$`),
}

func (s *StorageCreds) fromBundle(ctx context.Context, target store.BackupTarget, provider, credentialRef string) (keyPair, error) {
	// App names cannot hold a slash, so this never reads an app's secrets.
	if !strings.Contains(credentialRef, "/") {
		return keyPair{}, unusable("its key could not be read, reconnect it")
	}
	hosts, ok := accountHosts[provider]
	if !ok {
		return keyPair{}, unusable(provider + " account keys do not work for object storage")
	}
	scheme, host := destinationHost(target)
	if scheme != "https" || !hosts.MatchString(host) {
		return keyPair{}, unusable("its key may only be sent to the provider's own storage endpoint over https")
	}
	raw, err := s.Secrets.Resolve(ctx, credentialRef, store.NodeProviderTokenEnvKey)
	if err != nil || raw == "" {
		return keyPair{}, unusable("its key could not be read, reconnect it")
	}
	var p keyPair
	if json.Unmarshal([]byte(raw), &p) != nil || p.AccessKeyID == "" || p.SecretAccessKey == "" || p.SessionToken != "" || p.RoleARN != "" {
		return keyPair{}, unusable("it signs in with a role or a short lived session, and backups need a long lived access key")
	}
	return p, nil
}

func (s *StorageCreds) fromTarget(ctx context.Context, target store.BackupTarget, id string) (keyPair, error) {
	src, err := s.Store.GetBackupTarget(ctx, id)
	if errors.Is(err, store.ErrBackupTargetNotFound) {
		return keyPair{}, unusable("the backup target it came from no longer exists")
	}
	if err != nil {
		return keyPair{}, fmt.Errorf("objectstore: %w", err)
	}
	if src.Peer || src.Provider == store.ProviderBuiltin || src.ID == target.ID {
		return keyPair{}, unusable("that backup target does not share its key")
	}
	srcScheme, srcHost := destinationHost(src)
	scheme, host := destinationHost(target)
	if srcHost == "" || srcScheme != scheme || srcHost != host {
		return keyPair{}, unusable("its key may only be sent to the endpoint it was saved for")
	}
	// Read the raw namespace: a target that borrows its own key has none here, so chains end.
	ns := store.BackupTargetSecretsKey(id)
	access, aerr := s.Secrets.Resolve(ctx, ns, accessKeyIDKey)
	secret, serr := s.Secrets.Resolve(ctx, ns, secretAccessKeyKey)
	if aerr != nil || serr != nil || access == "" || secret == "" {
		return keyPair{}, unusable("that backup target holds no key of its own, pick the connection it uses instead")
	}
	return keyPair{AccessKeyID: access, SecretAccessKey: secret}, nil
}

// destinationHost is where a target's requests go. The host is empty for anything but a plain S3
// endpoint; a non-default port stays in it.
func destinationHost(t store.BackupTarget) (scheme, host string) {
	if t.Endpoint == "" {
		if t.Provider != store.BackupProviderAWS {
			return "", ""
		}
		return "https", "s3.amazonaws.com"
	}
	u, err := url.Parse(t.Endpoint)
	if err != nil || u.User != nil {
		return "", ""
	}
	scheme, host = strings.ToLower(u.Scheme), strings.ToLower(u.Hostname())
	def := map[string]string{"https": "443", "http": "80"}[scheme]
	if def == "" {
		return "", ""
	}
	if p := u.Port(); p != "" && p != def {
		host += ":" + p
	}
	return scheme, host
}
