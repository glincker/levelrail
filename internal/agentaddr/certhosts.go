package agentaddr

import (
	"context"
	"slices"
	"sync"
	"time"
)

const readTimeout = 2 * time.Second

// CertHosts lists the names of the agent server certificate: the address in use and every
// remembered one. List runs in each handshake.
type CertHosts struct {
	store Reader
	def   string
	// boot is only set when this start could not be recorded, so it is covered by hand.
	boot string

	mu      sync.Mutex
	last    []string
	started uint64 // reads begun
	newest  uint64 // the read that produced last
}

// NewCertHosts records the address of this start. A non-nil error means it could not, and the
// returned list still works.
func NewCertHosts(ctx context.Context, s Store, def, boot string, now time.Time) (*CertHosts, error) {
	// ref: 233af3fa8744
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	c := &CertHosts{store: s, def: def, last: []string{boot}}
	cur, err := Current(ctx, s, def)
	if err == nil {
		err = rememberStart(ctx, s, def, cur, now)
	}
	if err != nil {
		c.boot = boot
	}
	return c, err
}

// List returns the same order for the same settings, since a different list reissues the
// certificate. A failed read returns the last good list, never a shorter one.
func (c *CertHosts) List() []string {
	ctx, cancel := context.WithTimeout(context.Background(), readTimeout)
	defer cancel()
	c.mu.Lock()
	c.started++
	read := c.started
	c.mu.Unlock()
	// Known reads the address before the history, and Change writes them the other way
	// round, so a change in between cannot hide the replaced address.
	hosts, err := Known(ctx, c.store, c.def)
	c.mu.Lock()
	defer c.mu.Unlock()
	// A handshake that read earlier but finished later must not bring an older list back.
	if err != nil || len(hosts) == 0 || read < c.newest {
		return slices.Clone(c.last)
	}
	if c.boot != "" && !slices.ContainsFunc(hosts, func(h string) bool { return Same(h, c.boot) }) {
		hosts = append(hosts, c.boot)
	}
	c.last, c.newest = hosts, read
	return slices.Clone(hosts)
}
