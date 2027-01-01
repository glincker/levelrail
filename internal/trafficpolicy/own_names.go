package trafficpolicy

import (
	"context"
	"net"
	"net/netip"
	"sync"
	"time"
)

const (
	ownNameTTL = time.Minute
	// ownNameRetry applies while a name has never resolved: until it does, its
	// address cannot be recognised as this server's own.
	ownNameRetry       = 2 * time.Second
	ownNameLookupLimit = 2 * time.Second
)

// ownNames is shared by every guard, so callers do not each query DNS.
var ownNames = &nameCache{resolver: net.DefaultResolver}

// nameCache resolves this server's configured names. A failed lookup keeps the
// last good answer: an outage must not make the server's own address allowed.
type nameCache struct {
	resolver Resolver
	mu       sync.Mutex
	entries  map[string]nameEntry
}

type nameEntry struct {
	addrs   []netip.Addr
	expires time.Time
}

// addrs returns every address of names. Lookups run side by side, so the whole
// call is bounded by one lookup limit.
func (c *nameCache) addrs(names []string, now time.Time) []netip.Addr {
	// ref: 74fa3876db02
	fresh := make([][]netip.Addr, len(names))
	stale := make([]bool, len(names))
	c.mu.Lock()
	for i, name := range names {
		stale[i] = !now.Before(c.entries[name].expires)
	}
	c.mu.Unlock()

	// Looked up without the lock, so a slow resolver holds up only its own caller.
	var wg sync.WaitGroup
	ctx, cancel := context.WithTimeout(context.Background(), ownNameLookupLimit)
	defer cancel()
	for i, name := range names {
		if !stale[i] {
			continue
		}
		wg.Go(func() {
			fresh[i], _ = c.resolver.LookupNetIP(ctx, "ip", name)
		})
	}
	wg.Wait()

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = map[string]nameEntry{}
	}
	var out []netip.Addr
	for i, name := range names {
		e := c.entries[name]
		if stale[i] {
			if len(fresh[i]) > 0 {
				e.addrs = nil
				for _, a := range fresh[i] {
					e.addrs = append(e.addrs, a.Unmap())
				}
			}
			e.expires = now.Add(ownNameTTL)
			if len(e.addrs) == 0 {
				e.expires = now.Add(ownNameRetry)
			}
			c.entries[name] = e
		}
		out = append(out, e.addrs...)
	}
	return out
}
