package api

import (
	"fmt"
	"sync"
	"time"
)

const (
	mfaPendingTTL = 5 * time.Minute
)

// mfaPending identifies who is mid-login after a correct password but
// before a correct second factor: a session cookie is not issued until
// handleVerifyTwoFactor consumes one of these successfully.
type mfaPending struct {
	userID    string
	linkID    string
	noTrust   bool
	expiresAt time.Time
}

// mfaPendingStore is a short-TTL, in-memory sibling of sessionStore,
// same shape, much narrower purpose: it identifies a mid-login user,
// nothing else, and expires in minutes rather than hours.
type mfaPendingStore struct {
	mu      sync.Mutex
	pending map[string]mfaPending
}

func newMFAPendingStore() *mfaPendingStore {
	return &mfaPendingStore{pending: make(map[string]mfaPending)}
}

func (s *mfaPendingStore) create(userID string) (string, error) {
	token, err := randomToken()
	if err != nil {
		return "", fmt.Errorf("api: generate mfa pending token: %w", err)
	}
	s.mu.Lock()
	s.pending[token] = mfaPending{userID: userID, expiresAt: time.Now().Add(mfaPendingTTL)}
	s.mu.Unlock()
	return token, nil
}

// createForLink is create for a sign-in that started from a login link.
func (s *mfaPendingStore) createForLink(userID, linkID string) (string, error) {
	token, err := s.create(userID)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.pending[token]
	p.linkID = linkID
	s.pending[token] = p
	return token, nil
}

// createForCode is create for a sign-in that must never remember the browser.
func (s *mfaPendingStore) createForCode(userID string) (string, error) {
	token, err := s.create(userID)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p := s.pending[token]
	p.noTrust = true
	s.pending[token] = p
	return token, nil
}

func (s *mfaPendingStore) noTrust(token string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pending[token].noTrust
}

func (s *mfaPendingStore) linkID(token string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pending[token].linkID
}

// lookup does not delete on read: a mistyped code must not burn the
// pending token, the caller gets to keep retrying (subject to
// rt.mfaVerify's rate limit) until it expires or a correct one lands.
func (s *mfaPendingStore) lookup(token string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.pending[token]
	if !ok {
		return "", false
	}
	if time.Now().After(p.expiresAt) {
		delete(s.pending, token)
		return "", false
	}
	return p.userID, true
}

func (s *mfaPendingStore) revoke(token string) {
	s.mu.Lock()
	delete(s.pending, token)
	s.mu.Unlock()
}

// revokeUser drops userID's pending tokens, or all of them when userID is empty.
func (s *mfaPendingStore) revokeUser(userID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for token, p := range s.pending {
		if userID == "" || p.userID == userID {
			delete(s.pending, token)
		}
	}
}

type twoFactorStatusResponse struct {
	Enabled                bool `json:"enabled"`
	RecoveryCodesRemaining int  `json:"recovery_codes_remaining"`
	// Available tells the dashboard whether this instance can enroll an
	// authenticator app at all, so it never nudges toward a dead setup.
	Available bool `json:"available"`
}

type twoFactorSetupResponse struct {
	Secret          string `json:"secret"`
	ProvisioningURI string `json:"provisioning_uri"`
}

type twoFactorCodeRequest struct {
	Code string `json:"code"`
}

type twoFactorRecoveryCodesResponse struct {
	RecoveryCodes []string `json:"recovery_codes"`
}

type twoFactorDisableRequest struct {
	Code         string `json:"code"`
	RecoveryCode string `json:"recovery_code"`
}

type twoFactorVerifyRequest struct {
	MFAToken     string `json:"mfa_token"`
	Code         string `json:"code"`
	RecoveryCode string `json:"recovery_code"`
	// RememberDevice is the opt-in "remember this browser" box; unchecked,
	// a two-factor sign-in never marks the browser as trusted.
	RememberDevice bool `json:"remember_device,omitempty"`
}
