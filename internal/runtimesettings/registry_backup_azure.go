package runtimesettings

import (
	"strconv"
	"time"
)

// Azure Blob backup target tunables. Env vars only seed the defaults; a saved value applies to the next request.
const (
	KeyBackupAzureAllowPrivate   = "backup.azure_allow_private_networks" //nolint:gosec // setting key, not a credential
	KeyBackupAzureHeaderTimeout  = "backup.azure_header_timeout"         //nolint:gosec // setting key, not a credential
	KeyBackupAzureIdleTimeout    = "backup.azure_idle_timeout"           //nolint:gosec // setting key, not a credential
	KeyBackupAzureRequestTimeout = "backup.azure_request_timeout"        //nolint:gosec // setting key, not a credential
	KeyBackupAzureBlockSize      = "backup.azure_block_size_bytes"       //nolint:gosec // setting key, not a credential
	KeyBackupAzureMaxResponse    = "backup.azure_max_response_bytes"     //nolint:gosec // setting key, not a credential
	KeyBackupAzureMaxEntries     = "backup.azure_max_entries"            //nolint:gosec // setting key, not a credential
)

func init() {
	// ref: f446915b57b4
	Register(Definition{
		Key: KeyBackupAzureAllowPrivate, Category: CategorySecurity, Kind: KindBool, Default: "false",
		Env: "APP_BACKUP_AZURE_ALLOW_PRIVATE_NETWORKS", Apply: ApplyLive, Risk: RiskWeakensSecurity,
		Title:       "Azure Blob backup private networks",
		Description: "Lets Azure Blob backup targets use plain http and private or loopback addresses. Metadata and link-local addresses stay refused. A change applies to the next request.",
	})
	durDef := func(key, env, def, title, desc string, lo, hi time.Duration) {
		Register(Definition{
			Key: key, Category: CategoryDeploys, Kind: KindDuration, Default: def, Env: env, Apply: ApplyLive,
			CheckValue: durationRangeCheck(lo, hi), Title: title, Description: desc,
		})
	}
	durDef(KeyBackupAzureHeaderTimeout, "APP_BACKUP_AZURE_HEADER_TIMEOUT", "30s", "Azure Blob header timeout",
		"How long Azure Blob may take to start answering, from 1s to 10m.", time.Second, 10*time.Minute)
	durDef(KeyBackupAzureIdleTimeout, "APP_BACKUP_AZURE_IDLE_TIMEOUT", "1m", "Azure Blob idle timeout",
		"Longest stall in a transfer before it is cancelled, from 1s to 1h.", time.Second, time.Hour)
	durDef(KeyBackupAzureRequestTimeout, "APP_BACKUP_AZURE_REQUEST_TIMEOUT", "2m", "Azure Blob request timeout",
		"Overall cap for one small Azure Blob call (not bulk transfers), from 1s to 1h.", time.Second, time.Hour)
	registerLimit(Definition{
		Key: KeyBackupAzureBlockSize, Category: CategoryDeploys, Default: strconv.Itoa(8 << 20), Env: "APP_BACKUP_AZURE_BLOCK_SIZE_BYTES", Apply: ApplyLive,
		Title:       "Azure Blob upload block size",
		Description: "Bytes sent per upload block and held in memory per running upload. Between 64 KiB and 256 MiB.",
	}, 64<<10, 256<<20)
	registerLimit(Definition{
		Key: KeyBackupAzureMaxResponse, Category: CategoryDeploys, Default: strconv.Itoa(8 << 20), Env: "APP_BACKUP_AZURE_MAX_RESPONSE_BYTES", Apply: ApplyLive,
		Title:       "Azure Blob listing response cap",
		Description: "Largest listing page read from Azure Blob, in bytes. Between 1 MiB and 256 MiB.",
	}, 1<<20, 256<<20)
	registerLimit(Definition{
		Key: KeyBackupAzureMaxEntries, Category: CategoryDeploys, Default: "100000", Env: "APP_BACKUP_AZURE_MAX_ENTRIES", Apply: ApplyLive,
		Title:       "Azure Blob listing entry budget",
		Description: "Most blobs one Azure Blob listing may return. Between 100 and 1000000.",
	}, 100, 1000000)
}
