// Package domainconnect holds the install side of the Domain Connect sync flow
// (ADR 091). It never holds a signing key: the signer service does.
package domainconnect

import (
	"errors"
	"time"
)

// Errors returned by discovery and input validation.
var (
	ErrNotSupported = errors.New("domainconnect: no Domain Connect provider found for this domain")
	ErrNotHosted    = errors.New("domainconnect: the provider does not host this zone")
	ErrBadSettings  = errors.New("domainconnect: provider settings are not usable")
	ErrBadInput     = errors.New("domainconnect: invalid input")
)

// Config carries the values of the domainconnect.* runtime settings.
type Config struct {
	DiscoveryTimeout time.Duration
	CacheTTL         time.Duration
	MaxResponseBytes int64
}

// Discovery is the answer for one domain. Zone is the root the provider hosts,
// Host is the part of the domain below it (empty for the root itself).
type Discovery struct {
	Domain        string `json:"domain"`
	Zone          string `json:"zone"`
	Host          string `json:"host"`
	ProviderID    string `json:"provider_id"`
	ProviderName  string `json:"provider_name"`
	URLSyncUX     string `json:"url_sync_ux"`
	URLAPI        string `json:"url_api"`
	SyncAvailable bool   `json:"sync_available"`
}

// providerSettings is the JSON served at /v2/{domain}/settings.
type providerSettings struct {
	ProviderID   string `json:"providerId"`
	ProviderName string `json:"providerName"`
	URLSyncUX    string `json:"urlSyncUX"`
	URLAPI       string `json:"urlAPI"`
}
