package ingress

import (
	"context"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/domainreach"
	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/tailnet"
)

const (
	tailnetLookupTTLEnv    = "APP_TAILNET_LOOKUP_TTL"
	tailnetLookupRetryEnv  = "APP_TAILNET_LOOKUP_RETRY"
	tailnetLookupBudgetEnv = "APP_TAILNET_LOOKUP_BUDGET"

	defaultTailnetLookupTTL    = 10 * time.Minute
	defaultTailnetLookupRetry  = time.Minute
	defaultTailnetLookupBudget = 2 * time.Second
)

type tailnetLookup struct {
	known, tailnet bool
	at             time.Time
}

// tailnetLookups outlives the controller, which is rebuilt every pass.
var tailnetLookups sync.Map

func tailnetEnvDuration(name string, fallback time.Duration) time.Duration {
	// ref: 392b2709da52
	if d, err := time.ParseDuration(strings.TrimSpace(os.Getenv(name))); err == nil && d > 0 {
		return d
	}
	return fallback
}

// tailnetHosts returns the hosts whose DNS only leads to a tailnet address, where
// a public CA cannot check them. Hosts using DNS-01 are left alone: that works there.
func (c *Controller) tailnetHosts(ctx context.Context, claimed map[string]string, rows map[string]store.DomainReach) map[string]bool {
	if c.dns01AllHostsOn(ctx) {
		return nil
	}
	dns01 := c.perHostDNS01(ctx, claimed)
	ctx, cancel := context.WithTimeout(ctx, tailnetEnvDuration(tailnetLookupBudgetEnv, defaultTailnetLookupBudget))
	defer cancel()
	out := map[string]bool{}
	for host := range claimed {
		key := strings.ToLower(host)
		if ingress.IsWildcardDomain(key) || tailnet.IsName(key) || rows[key].Override != "" || slices.Contains(dns01, host) {
			continue
		}
		v := lookupTailnet(ctx, key)
		// Without an answer the last verdict stands, so a DNS outage starts no order.
		if v.tailnet || (!v.known && domainreach.Mode(rows[key].Detected) == domainreach.Tailnet) {
			out[key] = true
		}
	}
	return out
}

func lookupTailnet(ctx context.Context, host string) tailnetLookup {
	if v, ok := tailnetLookups.Load(host); ok {
		cached, _ := v.(tailnetLookup)
		wait := tailnetEnvDuration(tailnetLookupTTLEnv, defaultTailnetLookupTTL)
		if !cached.known {
			wait = tailnetEnvDuration(tailnetLookupRetryEnv, defaultTailnetLookupRetry)
		}
		if time.Since(cached.at) < wait {
			return cached
		}
	}
	if ctx.Err() != nil {
		// The pass ran out of time; the next one looks this host up.
		return tailnetLookup{}
	}
	addrs, err := lookupHost(ctx, host)
	v := tailnetLookup{known: err == nil, tailnet: err == nil && tailnet.OnlyTailnetAddrs(addrs), at: time.Now()}
	tailnetLookups.Store(host, v)
	return v
}
