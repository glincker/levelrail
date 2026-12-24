package cloudflarehub

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/glincker/levelrail/internal/dnsrecords"
	"github.com/glincker/levelrail/internal/store"
)

const (
	accountIDPrefix = "cfa_"
	accountNameMax  = 64
)

var (
	// ErrInvalidAccountName means the name is too long or holds control characters.
	ErrInvalidAccountName = fmt.Errorf("account name must be 1 to %d printable characters", accountNameMax)
	// ErrNoAccountForZone means no connected account sees a zone for the domain.
	ErrNoAccountForZone = errors.New("no connected cloudflare account has a zone for this domain")
)

// Account is the token-free view of one named account.
type Account struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Primary   bool      `json:"primary"`
	Check     *Check    `json:"check,omitempty"`
	CheckedAt time.Time `json:"checked_at,omitzero"`
	Zones     []string  `json:"zones"`
}

func toAccount(a store.CloudflareAccount) Account {
	// ref: e7ed20db17d3
	var chk Check
	if json.Unmarshal([]byte(a.LastCheck), &chk) != nil {
		chk = Check{}
	}
	return Account{ID: a.ID, Name: a.Name, Primary: a.ID == store.CloudflarePrimaryAccountID, Check: &chk, CheckedAt: a.CheckedAt,
		Zones: append([]string{}, a.Zones...)}
}

// accountSecretKey keeps every token under the one reserved namespace, the primary at its old key.
func accountSecretKey(id string) string {
	if id == store.CloudflarePrimaryAccountID {
		return SecretKey
	}
	return SecretKey + "_" + id
}

// accountSlot narrows DeleteAll to one key, so a failed connect never drops another account's token.
type accountSlot struct {
	Secrets
	key string
}

// DeleteAll removes only this account's token.
func (a accountSlot) DeleteAll(ctx context.Context, _ string) error {
	return a.DeleteValue(ctx, SecretService, a.key)
}

func normalizeAccountName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" || utf8.RuneCountInString(name) > accountNameMax || strings.ContainsFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return "", ErrInvalidAccountName
	}
	return name, nil
}

// Accounts lists every connected account, the primary first.
func (s *Service) Accounts(ctx context.Context) ([]Account, error) {
	rows, err := s.store.ListCloudflareAccounts(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Account, 0, len(rows))
	for _, r := range rows {
		out = append(out, toAccount(r))
	}
	return out, nil
}

// AddAccount connects one more account and never replaces one. The first becomes the primary; an
// empty name gets a free default.
func (s *Service) AddAccount(ctx context.Context, name, raw string) (Account, error) {
	if strings.TrimSpace(name) != "" {
		n, err := normalizeAccountName(name)
		if err != nil {
			return Account{}, err
		}
		name = n
	} else {
		name = ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.store.ListCloudflareAccounts(ctx)
	if err != nil {
		return Account{}, err
	}
	id := store.CloudflarePrimaryAccountID
	for _, r := range rows {
		if name != "" && strings.EqualFold(r.Name, name) {
			return Account{}, store.ErrCloudflareAccountExists
		}
	}
	if len(rows) > 0 && rows[0].ID == store.CloudflarePrimaryAccountID {
		var b [8]byte
		if _, err := rand.Read(b[:]); err != nil {
			return Account{}, fmt.Errorf("cloudflarehub: new account id: %w", err)
		}
		id = accountIDPrefix + hex.EncodeToString(b[:])
	}
	if _, _, err := s.connectLocked(ctx, id, name, raw, false); err != nil {
		return Account{}, err
	}
	a, err := s.store.GetCloudflareAccount(ctx, id)
	if err != nil {
		return Account{}, err
	}
	return toAccount(*a), nil
}

// RenameAccount changes an account's name.
func (s *Service) RenameAccount(ctx context.Context, id, name string) error {
	name, err := normalizeAccountName(name)
	if err != nil {
		return err
	}
	return s.store.RenameCloudflareAccount(ctx, id, name)
}

// RemoveAccount deletes one account and its token. Another account never takes over the primary
// slot, so nothing scoped to the primary silently reaches a different Cloudflare account.
func (s *Service) RemoveAccount(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.store.GetCloudflareAccount(ctx, id); err != nil {
		return err
	}
	return s.removeLocked(ctx, id)
}

func (s *Service) removeLocked(ctx context.Context, id string) error {
	rows, err := s.store.ListCloudflareAccounts(ctx)
	if err != nil {
		return err
	}
	others := false
	for _, r := range rows {
		others = others || r.ID != id
	}
	if others {
		err = s.secrets.DeleteValue(ctx, SecretService, accountSecretKey(id))
	} else {
		err = s.secrets.DeleteAll(ctx, SecretService)
	}
	if err != nil {
		return fmt.Errorf("cloudflarehub: delete token: %w", err)
	}
	return s.store.DeleteCloudflareAccount(ctx, id)
}

// WithZonesTTL sets how long listed zones are trusted, read on each use. Without it every lookup lists again.
func (s *Service) WithZonesTTL(ttl func(context.Context) time.Duration) *Service {
	s.zonesTTL = ttl
	return s
}

// TokenForZone returns the token of the account that holds the domain's zone. A lone primary
// serves every domain, as TokenFor does. It answers "" when the matching account lacks the feature.
func (s *Service) TokenForZone(ctx context.Context, feature, domain string) (string, error) {
	if s == nil {
		return "", nil
	}
	// Held until the token is read, so a replace cannot swap it after its zones matched.
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.accountsForZoneLocked(ctx, domain)
	if err != nil {
		return "", err
	}
	for _, r := range rows {
		tok, err := s.usableToken(ctx, r.CloudflareHub, accountSecretKey(r.ID), feature)
		if err != nil || tok != "" {
			return tok, err
		}
	}
	return "", nil
}

// accountsForZoneLocked returns the accounts that see the longest active zone containing the domain.
// Expired listings are read first, and a miss reads the rest again since zones get added at Cloudflare.
func (s *Service) accountsForZoneLocked(ctx context.Context, domain string) ([]store.CloudflareAccount, error) {
	rows, err := s.store.ListCloudflareAccounts(ctx)
	if err != nil || len(rows) == 0 || (len(rows) == 1 && rows[0].ID == store.CloudflarePrimaryAccountID) {
		return rows, err
	}
	var ttl time.Duration
	if s.zonesTTL != nil {
		ttl = s.zonesTTL(ctx)
	}
	now := time.Now()
	tried := make([]bool, len(rows))
	// Any failure ends the lookup: the unread account may hold a longer match.
	list := func(all bool) error {
		var failed error
		for i := range rows {
			if tried[i] || (!all && zonesFresh(rows[i].ZonesAt, now, ttl)) {
				continue
			}
			tried[i] = true
			if err := s.refreshZones(ctx, &rows[i]); err != nil {
				failed = errors.Join(failed, fmt.Errorf("cloudflarehub: list zones of account %q: %w", rows[i].Name, err))
			}
		}
		return failed
	}
	domain = strings.TrimPrefix(strings.TrimSpace(domain), "*.")
	for _, all := range []bool{false, true} {
		if err := list(all); err != nil {
			return nil, err
		}
		if hits := matchAccounts(domain, rows); len(hits) > 0 {
			return hits, nil
		}
	}
	return nil, ErrNoAccountForZone
}

// zonesFresh treats a listing from the future as expired, so a clock step back cannot pin it.
func zonesFresh(at, now time.Time, ttl time.Duration) bool {
	return !at.IsZero() && !at.After(now) && now.Sub(at) < ttl
}

func matchAccounts(domain string, rows []store.CloudflareAccount) []store.CloudflareAccount {
	best := ""
	var hits []store.CloudflareAccount
	for _, r := range rows {
		zone, ok := dnsrecords.MatchZone(domain, r.Zones)
		if !ok || len(zone) < len(best) {
			continue
		}
		if len(zone) > len(best) {
			best, hits = zone, nil
		}
		hits = append(hits, r)
	}
	return hits
}

func (s *Service) refreshZones(ctx context.Context, a *store.CloudflareAccount) error {
	token, err := s.secrets.Resolve(ctx, SecretService, accountSecretKey(a.ID))
	if err != nil {
		return err
	}
	c := NewConsole(token).WithBase(s.inspector.BaseURL)
	if s.inspector.HTTP != nil {
		c.http = s.inspector.HTTP
	}
	found, err := ListAll[cfZone](ctx, c, "/zones", nil)
	if err != nil {
		return err
	}
	zones := make([]string, 0, len(found))
	for _, z := range found {
		// A pending or moved zone does not answer for the domain yet, or any more.
		if z.Status != "active" {
			continue
		}
		if n := dnsrecords.NormalizeName(z.Name); n != "" {
			zones = append(zones, n)
		}
	}
	at := time.Now()
	if err := s.store.SetCloudflareAccountZones(ctx, a.ID, zones, at); err != nil {
		return err
	}
	a.Zones, a.ZonesAt = zones, at
	return nil
}
