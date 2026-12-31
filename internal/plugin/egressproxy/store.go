package egressproxy

import (
	"sync/atomic"

	"github.com/glincker/levelrail/internal/plugin/egress"
)

type compiledPolicy struct {
	version int64
	creds   *HashedCredentials
	allow   StaticAllowlist
}

// PolicyStore holds the active policy and swaps it atomically. With no policy
// it denies everything. It implements CredentialStore and Allowlist.
type PolicyStore struct {
	cur atomic.Pointer[compiledPolicy]
}

// NewPolicyStore returns a store with no policy (deny all).
func NewPolicyStore() *PolicyStore { return &PolicyStore{} }

// Set validates and installs a policy in one atomic swap.
func (s *PolicyStore) Set(p egress.Policy) error {
	if err := p.Validate(); err != nil {
		return err
	}
	hashes := make(map[string]egress.SecretHash, len(p.Plugins))
	allow := make(StaticAllowlist, len(p.Plugins))
	for _, pl := range p.Plugins {
		h, err := egress.ParseSecretHash(pl.SecretHash)
		if err != nil {
			return err
		}
		hashes[pl.Name] = h
		allow[pl.Name] = append([]string(nil), pl.Hosts...)
	}
	s.cur.Store(&compiledPolicy{version: p.Version, creds: NewHashedCredentials(hashes), allow: allow})
	return nil
}

// Ready reports whether a policy has been installed.
func (s *PolicyStore) Ready() bool { return s.cur.Load() != nil }

// Version returns the installed policy version, or -1 with none.
func (s *PolicyStore) Version() int64 {
	if c := s.cur.Load(); c != nil {
		return c.version
	}
	return -1
}

// Verify implements CredentialStore.
func (s *PolicyStore) Verify(plugin, secret string) bool {
	c := s.cur.Load()
	if c == nil {
		return false
	}
	return c.creds.Verify(plugin, secret)
}

// Allowed implements Allowlist.
func (s *PolicyStore) Allowed(plugin, host string, port int) bool {
	c := s.cur.Load()
	if c == nil {
		return false
	}
	return c.allow.Allowed(plugin, host, port)
}
