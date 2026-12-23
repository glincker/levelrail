package connhub

import (
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

// Reuse modes for a storage consumer.
const (
	ReuseAsIs       = "reuse"
	ReuseDerive     = "derive"
	ReuseNone       = "none"
	ReuseBackupOnly = "backup_only"
)

// Capabilities of connections that can supply object storage.
const (
	CapObjectStorage       = "object_storage"
	CapObjectStorageDerive = "object_storage_derive"
)

// Kinds added for storage reuse. They are metadata projections only.
const (
	KindNodeProvider  = "nodeprovider"
	KindBackup        = "backup"
	KindCloudAccount  = "cloudaccount"
	KindCloudflareHub = "cfhub"
)

// StorageRule says how a backup target of one storage provider can be fed.
// Sources are the connection providers whose key can be reused or derived
// from; HostHints match saved backup targets by endpoint host. Verified marks
// rows checked against the provider's own key model; the rest follow its docs
// only and have not been exercised with a live account.
type StorageRule struct {
	Storage        string
	Mode           string
	Sources        []string
	FullAccountKey bool
	HostHints      []string
	DeepLink       string
	Verified       bool
}

// storageRules is plain data so each row is testable and easy to amend.
var storageRules = []StorageRule{
	// Docs only: the account key reaches every bucket, hence the warning flag.
	{Storage: "aws", Mode: ReuseAsIs, Sources: []string{"aws"}, FullAccountKey: true, HostHints: []string{"amazonaws.com"}},
	{Storage: "scaleway", Mode: ReuseAsIs, Sources: []string{"scaleway"}, FullAccountKey: true, HostHints: []string{"scw.cloud"}},
	// Docs only: a scoped storage key is minted from the account credential.
	{Storage: "r2", Mode: ReuseDerive, Sources: []string{"cloudflare"}, HostHints: []string{"r2.cloudflarestorage.com"}},
	{Storage: "spaces", Mode: ReuseDerive, Sources: []string{"digitalocean"}, HostHints: []string{"digitaloceanspaces.com"}},
	{Storage: "gcs", Mode: ReuseDerive, Sources: []string{"gcp", "google"}, HostHints: []string{"storage.googleapis.com"}},
	{Storage: "vultr", Mode: ReuseDerive, Sources: []string{"vultr"}, HostHints: []string{"vultrobjects.com"}},
	// Docs only: the provider API token cannot create object storage keys.
	{Storage: "hetzner", Mode: ReuseNone, HostHints: []string{"your-objectstorage.com"}, DeepLink: "https://console.hetzner.cloud/"},
	// Docs only: storage keys are separate from the account login, so only an
	// already saved backup target can be reused.
	{Storage: "ovh", Mode: ReuseBackupOnly, HostHints: []string{"io.cloud.ovh.net"}},
	{Storage: "backblaze", Mode: ReuseBackupOnly, HostHints: []string{"backblazeb2.com"}},
	{Storage: "wasabi", Mode: ReuseBackupOnly, HostHints: []string{"wasabisys.com"}},
	{Storage: "minio", Mode: ReuseBackupOnly, HostHints: []string{"minio"}},
}

// StorageRules returns a copy of the compatibility table.
func StorageRules() []StorageRule {
	// ref: 5fc9c4e199f5
	out := make([]StorageRule, len(storageRules))
	copy(out, storageRules)
	return out
}

func ruleFor(storage string) (StorageRule, bool) {
	for _, r := range storageRules {
		if r.Storage == storage {
			return r, true
		}
	}
	return StorageRule{}, false
}

// sourceCaps is the storage capability a connection of this provider offers.
func sourceCaps(provider string) []string {
	var caps []string
	for _, r := range storageRules {
		for _, s := range r.Sources {
			if s != provider {
				continue
			}
			switch r.Mode {
			case ReuseAsIs:
				caps = appendOnce(caps, CapObjectStorage)
			case ReuseDerive:
				caps = appendOnce(caps, CapObjectStorageDerive)
			}
		}
	}
	return caps
}

// staticKeyMethods are the ways to connect that leave a long lived key behind.
// Anything else (roles, ambient identity, leased or browser sessions) has no
// key a backup target could borrow. Empty is a row older than the method column.
var staticKeyMethods = []string{"", "access_key", "api_key", "api_token", "plugin", "static"}

// keyCaps is sourceCaps without object storage when method leaves no static key.
func keyCaps(provider, method string) []string {
	caps := sourceCaps(provider)
	if slices.Contains(staticKeyMethods, method) {
		return caps
	}
	return slices.DeleteFunc(caps, func(c string) bool { return c == CapObjectStorage })
}

// accountCaps offers no storage at all for a disabled account.
func accountCaps(a store.CloudAccount) []string {
	if strings.EqualFold(a.Status, store.CloudAccountStatusDisabled) {
		return nil
	}
	return keyCaps(a.Provider, a.AuthMethod)
}

func appendOnce(list []string, v string) []string {
	for _, s := range list {
		if s == v {
			return list
		}
	}
	return append(list, v)
}
