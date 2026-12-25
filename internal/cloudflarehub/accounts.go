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

	errZonesNotListed = errors.New("cloudflarehub: the zones of a connected account were not listed yet")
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
	id, err := s.addAccount(ctx, name, raw)
	if err != nil {
		return Account{}, err
	}
	s.listNewAccounts(ctx)
	rows, err := s.Accounts(ctx)
	if err != nil {
		return Account{}, err
	}
	for _, a := range rows {
		if a.ID == id {
			return a, nil
		}
	}
	return Account{}, store.ErrCloudflareAccountNotFound
}

func (s *Service) addAccount(ctx context.Context, name, raw string) (string, error) {
	if strings.TrimSpace(name) != "" {
		n, err := normalizeAccountName(name)
		if err != nil {
			return "", err
		}
		name = n
	} else {
		name = ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.store.ListCloudflareAccounts(ctx)
	if err != nil {
		return "", err
	}
	id := store.CloudflarePrimaryAccountID
	for _, r := range rows {
		if name != "" && strings.EqualFold(r.Name, name) {
			return "", store.ErrCloudflareAccountExists
		}
	}
	if len(rows) > 0 && rows[0].ID == store.CloudflarePrimaryAccountID {
		var b [8]byte
		if _, err := rand.Read(b[:]); err != nil {
			return "", fmt.Errorf("cloudflarehub: new account id: %w", err)
		}
		id = accountIDPrefix + hex.EncodeToString(b[:])
	}
	_, _, err = s.connectLocked(ctx, id, name, raw, false)
	return id, err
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

// WithZonesRetry sets the shortest time between two full listings for an unknown domain, and before an
// account that failed is asked again. Without it neither waits.
func (s *Service) WithZonesRetry(wait func(context.Context) time.Duration) *Service {
	s.zonesRetry = wait
	return s
}

// ZoneAccount is one account with its token, for callers inside the control plane only.
type ZoneAccount struct {
	ID      string
	Primary bool
	// AccountID is the account's id at Cloudflare, empty when the token does not reveal it.
	AccountID string
	Token     string `json:"-"`
}

// String keeps the token out of logs and error text.
func (a ZoneAccount) String() string { return a.ID }

// GoString keeps the token out of %#v output.
func (a ZoneAccount) GoString() string { return a.ID }

func toZoneAccount(a store.CloudflareAccount, token string) ZoneAccount {
	return ZoneAccount{ID: a.ID, Primary: a.ID == store.CloudflarePrimaryAccountID, AccountID: a.AccountID, Token: token}
}

// AccountsWith returns every account whose token can use the feature, the primary first.
func (s *Service) AccountsWith(ctx context.Context, feature string) ([]ZoneAccount, error) {
	if s == nil {
		return nil, nil
	}
	rows, err := s.store.ListCloudflareAccounts(ctx)
	if err != nil {
		return nil, err
	}
	var out []ZoneAccount
	for _, r := range rows {
		tok, err := s.usableToken(ctx, r.CloudflareHub, accountSecretKey(r.ID), feature)
		if err != nil {
			return nil, err
		}
		if tok != "" {
			out = append(out, toZoneAccount(r, tok))
		}
	}
	return out, nil
}

// TokenForZone returns the token of the account that holds the domain's zone. A lone primary
// serves every domain, as TokenFor does. It answers "" when the matching account lacks the feature.
func (s *Service) TokenForZone(ctx context.Context, feature, domain string) (string, error) {
	a, err := s.AccountForZone(ctx, feature, domain)
	return a.Token, err
}

// AccountForZone is TokenForZone that also names the account. The token is empty when no matching
// account can use the feature, and the account is zero when none is connected.
func (s *Service) AccountForZone(ctx context.Context, feature, domain string) (ZoneAccount, error) {
	if s == nil {
		return ZoneAccount{}, nil
	}
	tried, failed := map[string]bool{}, map[string]error{}
	if err := s.refreshAccounts(ctx, false, tried, failed); err != nil {
		return ZoneAccount{}, err
	}
	a, err := s.pickAccount(ctx, feature, domain, failed)
	// Zones get added at Cloudflare at any time, so a miss reads the lists again, but not on every call.
	if !errors.Is(err, ErrNoAccountForZone) || !s.claimMissRelist(ctx) {
		return a, err
	}
	if err := s.refreshAccounts(ctx, true, tried, failed); err != nil {
		return ZoneAccount{}, err
	}
	return s.pickAccount(ctx, feature, domain, failed)
}

// StoredAccountForZone is AccountForZone over the zones listed before. It never calls Cloudflare, so
// a caller who may not use every account cannot spend its rate limit.
func (s *Service) StoredAccountForZone(ctx context.Context, feature, domain string) (ZoneAccount, error) {
	if s == nil {
		return ZoneAccount{}, nil
	}
	return s.pickAccount(ctx, feature, domain, nil)
}

// AccountByID returns one account, with an empty token when it cannot use the feature.
func (s *Service) AccountByID(ctx context.Context, feature, id string) (ZoneAccount, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, err := s.store.GetCloudflareAccount(ctx, id)
	if err != nil {
		return ZoneAccount{}, err
	}
	tok, err := s.usableToken(ctx, a.CloudflareHub, accountSecretKey(id), feature)
	if err != nil {
		return ZoneAccount{}, err
	}
	return toZoneAccount(*a, tok), nil
}

// pickAccount matches the stored zones and reads the token under one lock, so a replace cannot swap
// the token after its zones matched. failed names accounts whose expired list could not be renewed.
func (s *Service) pickAccount(ctx context.Context, feature, domain string, failed map[string]error) (ZoneAccount, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.store.ListCloudflareAccounts(ctx)
	if err != nil || len(rows) == 0 {
		return ZoneAccount{}, err
	}
	if !lonePrimary(rows) {
		if rows, err = zoneHolders(domain, rows, failed); err != nil {
			return ZoneAccount{}, err
		}
	}
	for _, r := range rows {
		tok, err := s.usableToken(ctx, r.CloudflareHub, accountSecretKey(r.ID), feature)
		if err != nil {
			return ZoneAccount{}, err
		}
		if tok != "" {
			return toZoneAccount(r, tok), nil
		}
	}
	return toZoneAccount(rows[0], ""), nil
}

func lonePrimary(rows []store.CloudflareAccount) bool {
	return len(rows) == 1 && rows[0].ID == store.CloudflarePrimaryAccountID
}

func tokenExpired(a store.CloudflareAccount, now time.Time) bool {
	return !a.ExpiresAt.IsZero() && now.After(a.ExpiresAt)
}

// zoneHolders returns the accounts that see the longest zone containing the domain. It fails when an
// account that could not be read may be the holder: it was never listed, or only its old list matches.
func zoneHolders(domain string, rows []store.CloudflareAccount, failed map[string]error) ([]store.CloudflareAccount, error) {
	now := time.Now()
	for _, r := range rows {
		if !r.ZonesAt.IsZero() || tokenExpired(r, now) {
			continue
		}
		if err := failed[r.ID]; err != nil {
			return nil, err
		}
		return nil, errZonesNotListed
	}
	hits := matchAccounts(strings.TrimPrefix(strings.TrimSpace(domain), "*."), rows)
	if len(hits) == 0 {
		return nil, ErrNoAccountForZone
	}
	var ok []store.CloudflareAccount
	var unread error
	for _, h := range hits {
		if err := failed[h.ID]; err != nil {
			unread = errors.Join(unread, err)
		} else {
			ok = append(ok, h)
		}
	}
	if len(ok) == 0 {
		return nil, unread
	}
	return ok, nil
}

// zoneFailure is a listing that failed, remembered so a broken account is not asked on every lookup.
type zoneFailure struct {
	at  time.Time
	err error
}

type zoneListing struct {
	id, name, token string
	fresh           bool
}

func (s *Service) zonesWait(ctx context.Context) time.Duration {
	if s.zonesRetry == nil {
		return 0
	}
	return s.zonesRetry(ctx)
}

// claimMissRelist allows one full relist per interval, whatever the number of unknown domains.
func (s *Service) claimMissRelist(ctx context.Context) bool {
	wait := s.zonesWait(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if zonesFresh(s.missAt, now, wait) {
		return false
	}
	s.missAt = now
	return true
}

// refreshAccounts lists the zones of every account whose list expired, or of all of them. The calls to
// Cloudflare run outside s.mu, so a slow account never holds up a connect. Failures go to failed.
func (s *Service) refreshAccounts(ctx context.Context, all bool, tried map[string]bool, failed map[string]error) error {
	if due, err := s.dueListings(ctx, all, tried, failed); err != nil || len(due) == 0 {
		return err
	}
	select {
	case s.listing <- struct{}{}:
		defer func() { <-s.listing }()
	case <-ctx.Done():
		return ctx.Err()
	}
	// The second pass is for a token that was replaced while its old one was listing.
	for range 2 {
		due, err := s.dueListings(ctx, all, tried, failed)
		if err != nil || len(due) == 0 {
			return err
		}
		for _, l := range due {
			zones, err := s.listZones(ctx, l.token)
			current, err := s.keepListing(ctx, l, zones, err)
			if !current {
				continue
			}
			tried[l.id] = true
			if err != nil && !l.fresh {
				failed[l.id] = err
			}
		}
	}
	return nil
}

// dueListings returns the accounts to list with the token to use, skipping expired tokens.
func (s *Service) dueListings(ctx context.Context, all bool, tried map[string]bool, failed map[string]error) ([]zoneListing, error) {
	var ttl time.Duration
	if s.zonesTTL != nil {
		ttl = s.zonesTTL(ctx)
	}
	wait := s.zonesWait(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.store.ListCloudflareAccounts(ctx)
	if err != nil || lonePrimary(rows) {
		return nil, err
	}
	now := time.Now()
	var due []zoneListing
	for _, r := range rows {
		fresh := !r.ZonesAt.IsZero() && zonesFresh(r.ZonesAt, now, ttl)
		if tried[r.ID] || (fresh && !all) || tokenExpired(r, now) {
			continue
		}
		if f, ok := s.zoneFails[r.ID]; ok && zonesFresh(f.at, now, wait) {
			if !fresh {
				failed[r.ID] = f.err
			}
			continue
		}
		token, err := s.secrets.Resolve(ctx, SecretService, accountSecretKey(r.ID))
		if err != nil {
			tried[r.ID] = true
			if !fresh {
				failed[r.ID] = listingError(r.Name, err)
			}
			continue
		}
		due = append(due, zoneListing{id: r.ID, name: r.Name, token: token, fresh: fresh})
	}
	return due, nil
}

func listingError(name string, err error) error {
	return fmt.Errorf("cloudflarehub: list zones of account %q: %w", name, err)
}

// keepListing stores the outcome of one listing. It reports false, and stores nothing, when the
// account's token changed while its zones were read.
func (s *Service) keepListing(ctx context.Context, l zoneListing, zones []string, listErr error) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if tok, err := s.secrets.Resolve(ctx, SecretService, accountSecretKey(l.id)); err != nil || tok != l.token {
		return false, err
	}
	now := time.Now()
	if listErr == nil {
		listErr = s.store.SetCloudflareAccountZones(ctx, l.id, zones, now)
	}
	if listErr == nil {
		delete(s.zoneFails, l.id)
		return true, nil
	}
	listErr = listingError(l.name, listErr)
	// A caller that gave up says nothing about the account.
	if ctx.Err() == nil {
		s.zoneFails[l.id] = zoneFailure{at: now, err: listErr}
	}
	return true, listErr
}

// listNewAccounts fills the zone lists a stored token just cleared, since lookups for most callers
// only read stored zones. A failure is left for the next lookup that may list.
func (s *Service) listNewAccounts(ctx context.Context) {
	_ = s.refreshAccounts(ctx, false, map[string]bool{}, map[string]error{})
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

func (s *Service) listZones(ctx context.Context, token string) ([]string, error) {
	c := NewConsole(token).WithBase(s.inspector.BaseURL)
	if s.inspector.HTTP != nil {
		c.http = s.inspector.HTTP
	}
	found, err := ListAll[cfZone](ctx, c, "/zones", nil)
	if err != nil {
		return nil, err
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
	return zones, nil
}
