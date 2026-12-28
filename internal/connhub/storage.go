package connhub

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// NodeProviderReader reads the non-secret node provider connection rows.
type NodeProviderReader interface {
	ListNodeProviderConnections(ctx context.Context) ([]store.NodeProviderConnection, error)
}

// CloudAccountReader reads cloud account rows; credential references are never copied.
type CloudAccountReader interface {
	ListCloudAccounts(ctx context.Context, provider string) ([]store.CloudAccount, error)
}

// BackupTargetReader reads saved backup targets (no credential fields).
type BackupTargetReader interface {
	ListBackupTargets(ctx context.Context) ([]store.BackupTarget, error)
}

// CloudflareHubReader reads the Cloudflare hub metadata.
type CloudflareHubReader interface {
	GetCloudflareHub(ctx context.Context) (*store.CloudflareHub, error)
}

func (s *Service) listNodeProviders(ctx context.Context) ([]Connection, error) {
	// ref: b6efbe435d8e
	if s.src.NodeProviders == nil {
		return nil, nil
	}
	rows, err := s.src.NodeProviders.ListNodeProviderConnections(ctx)
	if err != nil {
		return nil, err
	}
	defaults, err := s.defaultAccounts(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Connection, 0, len(rows))
	for _, r := range rows {
		caps := keyCaps(r.Provider, r.Method)
		if a, ok := defaults[r.Provider]; ok {
			// Both rows hold one secret, so the account's state decides for both.
			caps = accountCaps(a)
		}
		c := Connection{
			Ref: store.ConnectionRefNodeProvider + r.Provider, Kind: KindNodeProvider, Provider: r.Provider, Label: orDefault(r.Label, r.Provider),
			Account: r.ConnectedBy, AuthMethod: AuthToken, Health: HealthUnknown, CheckedAt: ptrTime(derefTime(r.LastTestedAt)),
			Capabilities: append([]string{CapProvisionHost}, caps...), CreatedAt: ptrTime(r.ConnectedAt),
		}
		if r.LastTestedAt != nil {
			c.Health = HealthOK
			if !r.LastTestOK {
				c.Health, c.HealthDetail = HealthNeedsReconnect, clip(r.LastTestDetail)
			}
		}
		out = append(out, c)
	}
	return out, nil
}

// defaultAccounts maps a provider to the cloud account that shares its stored secret.
func (s *Service) defaultAccounts(ctx context.Context) (map[string]store.CloudAccount, error) {
	out := map[string]store.CloudAccount{}
	if s.src.CloudAccounts == nil {
		return out, nil
	}
	rows, err := s.src.CloudAccounts.ListCloudAccounts(ctx, "")
	if err != nil {
		return nil, err
	}
	for _, a := range rows {
		if a.ID == store.DefaultCloudAccountID(a.Provider) {
			out[a.Provider] = a
		}
	}
	return out, nil
}

func (s *Service) listCloudAccounts(ctx context.Context) ([]Connection, error) {
	if s.src.CloudAccounts == nil {
		return nil, nil
	}
	rows, err := s.src.CloudAccounts.ListCloudAccounts(ctx, "")
	if err != nil {
		return nil, err
	}
	out := make([]Connection, 0, len(rows))
	for _, r := range rows {
		c := Connection{
			Ref: store.ConnectionRefCloudAccount + r.ID, Kind: KindCloudAccount, Provider: r.Provider, Label: orDefault(r.DisplayName, r.ID),
			Account: r.CreatedBy, AuthMethod: cloudAuth(r.AuthMethod), Health: HealthUnknown, CheckedAt: ptrTime(derefTime(r.LastVerifiedAt)),
			Capabilities: append([]string{CapProvisionHost}, accountCaps(r)...), CreatedAt: ptrTime(r.CreatedAt),
		}
		if r.TeamID != "" && r.TeamID != store.DefaultTeamID {
			c.ScopeType, c.ScopeID = store.ConnectionScopeOrg, r.TeamID
		}
		if r.LastVerifiedAt != nil && strings.EqualFold(r.Status, "active") {
			c.Health = HealthOK
		}
		out = append(out, c)
	}
	return out, nil
}

func (s *Service) listBackupTargets(ctx context.Context) ([]Connection, error) {
	if s.src.BackupTargets == nil {
		return nil, nil
	}
	rows, err := s.src.BackupTargets.ListBackupTargets(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Connection, 0, len(rows))
	for _, r := range rows {
		// An Azure account key is not an S3 key, so it cannot be lent.
		if strings.HasPrefix(r.Endpoint, store.AzureEndpointScheme) || strings.HasPrefix(r.Endpoint, store.GDriveEndpointScheme) ||
			strings.HasPrefix(r.Endpoint, store.DropboxEndpointScheme) || strings.HasPrefix(r.Endpoint, store.OneDriveEndpointScheme) {
			continue
		}
		out = append(out, Connection{
			Ref: store.ConnectionRefBackupTarget + r.ID, Kind: KindBackup, Provider: r.Provider, Label: orDefault(r.Name, r.ID), Host: r.Endpoint,
			AuthMethod: AuthToken, Health: HealthUnknown, Capabilities: []string{CapObjectStorage}, CreatedAt: parseTime(r.CreatedAt),
		})
	}
	return out, nil
}

func (s *Service) listCloudflareHub(ctx context.Context) ([]Connection, error) {
	if s.src.CloudflareHub == nil {
		return nil, nil
	}
	h, err := s.src.CloudflareHub.GetCloudflareHub(ctx)
	if errors.Is(err, store.ErrCloudflareHubNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	c := Connection{
		Ref: store.ConnectionRefCloudflareHub, Kind: KindCloudflareHub, Provider: "cloudflare", Label: "Cloudflare", AuthMethod: AuthToken,
		Health: HealthUnknown, CheckedAt: ptrTime(h.CheckedAt), ExpiresAt: ptrTime(h.ExpiresAt),
		Capabilities: append([]string{CapDNS}, sourceCaps("cloudflare")...), CreatedAt: ptrTime(h.CreatedAt),
	}
	return []Connection{c}, nil
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// Consumer is what wants storage: the provider of the backup target being set up.
type Consumer struct {
	Storage string
}

// Candidate is one saved connection a consumer could reuse. It carries labels
// and flags only, never a credential.
type Candidate struct {
	Ref            string     `json:"ref"`
	Kind           string     `json:"kind"`
	Provider       string     `json:"provider"`
	Scope          string     `json:"scope"`
	ScopeID        string     `json:"scope_id,omitempty"`
	OwnerLabel     string     `json:"owner_label"`
	LastVerified   *time.Time `json:"last_verified,omitempty"`
	Capabilities   []string   `json:"capabilities"`
	FullAccountKey bool       `json:"full_account_key"`
	NeedsDerive    bool       `json:"needs_derive"`
}

// Matches is the outcome for one consumer: candidates plus, when nothing can be
// reused, a link to where the user creates a key.
type Matches struct {
	Mode       string      `json:"mode"`
	Candidates []Candidate `json:"candidates"`
	DeepLink   string      `json:"deep_link,omitempty"`
}

// Compatible picks the connections that can supply storage for consumer.
// Connections outside target's reach or the caller's grants never appear, so a
// pick list cannot name another team's or user's connection.
func Compatible(consumer Consumer, conns []Connection, target Target, granted func(Connection) bool) Matches {
	out := Matches{Candidates: []Candidate{}}
	rule, ok := ruleFor(consumer.Storage)
	if !ok {
		out.Mode = ReuseNone
		return out
	}
	out.Mode, out.DeepLink = rule.Mode, rule.DeepLink
	for _, c := range conns {
		if !Covers(c, target) || granted == nil || !granted(c) {
			continue
		}
		cand, ok := candidateFor(rule, c)
		if ok {
			out.Candidates = append(out.Candidates, cand)
		}
	}
	return out
}

func candidateFor(rule StorageRule, c Connection) (Candidate, bool) {
	cand := Candidate{
		Ref: c.Ref, Kind: c.Kind, Provider: c.Provider, Scope: c.ScopeType, ScopeID: c.ScopeID,
		OwnerLabel: orDefault(c.Account, c.Label), LastVerified: c.CheckedAt, Capabilities: append([]string{}, c.Capabilities...),
	}
	if cand.Scope == "" {
		cand.Scope = "instance"
	}
	if c.Kind == KindBackup {
		return cand, backupMatches(rule, c)
	}
	if !slices.Contains(rule.Sources, c.Provider) {
		return cand, false
	}
	switch rule.Mode {
	case ReuseAsIs:
		cand.FullAccountKey = rule.FullAccountKey
		return cand, slices.Contains(c.Capabilities, CapObjectStorage)
	case ReuseDerive:
		cand.NeedsDerive = true
		return cand, slices.Contains(c.Capabilities, CapObjectStorageDerive)
	}
	return cand, false
}

// backupMatches reuses a saved target of the same provider or on a known host.
func backupMatches(rule StorageRule, c Connection) bool {
	if !slices.Contains(c.Capabilities, CapObjectStorage) {
		return false
	}
	if c.Provider == rule.Storage {
		return true
	}
	host := strings.ToLower(c.Host)
	for _, h := range rule.HostHints {
		if strings.Contains(host, h) {
			return true
		}
	}
	return false
}
