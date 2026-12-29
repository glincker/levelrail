package ingress

import (
	"context"
	"time"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/store"
)

// DomainLimitsStore is optional on ServiceStore: a store without it (most test
// fakes) leaves every route on the app and instance limits.
type DomainLimitsStore interface {
	ListDomainLimits(ctx context.Context) ([]store.DomainLimits, error)
}

// applyDomainLimits copies each domain's own body cap and upstream timeouts
// onto its route. A domain cap beats the app cap; zero fields change nothing.
// besideOf maps an automatic host to the domains whose limits it takes over.
func (c *Controller) applyDomainLimits(ctx context.Context, routes []ingress.ProxyRoute, besideOf map[string][]string) ([]ingress.ProxyRoute, error) {
	ls, ok := c.store.(DomainLimitsStore)
	if !ok {
		return routes, nil
	}
	rows, err := ls.ListDomainLimits(ctx)
	if err != nil {
		return routes, err
	}
	if len(rows) == 0 {
		return routes, nil
	}
	var bodyCeil int64
	var timeoutCeil int
	if c.domainLimitCeilings != nil {
		bodyCeil, timeoutCeil = c.domainLimitCeilings(ctx)
	}
	return attachDomainLimits(routes, withBesideLimits(clampDomainLimits(rows, bodyCeil, timeoutCeil), besideOf)), nil
}

// withBesideLimits gives each automatic host the strictest limits of the domains it stays beside.
func withBesideLimits(rows []store.DomainLimits, besideOf map[string][]string) []store.DomainLimits {
	byDomain := make(map[string]store.DomainLimits, len(rows))
	for _, l := range rows {
		byDomain[l.Domain] = l
	}
	for host, domains := range besideOf {
		own := store.DomainLimits{Domain: host}
		for _, d := range domains {
			l := byDomain[d]
			own.MaxBodyBytes = strictest(own.MaxBodyBytes, l.MaxBodyBytes)
			own.ReadTimeoutSeconds = strictest(own.ReadTimeoutSeconds, l.ReadTimeoutSeconds)
			own.WriteTimeoutSeconds = strictest(own.WriteTimeoutSeconds, l.WriteTimeoutSeconds)
		}
		if own.MaxBodyBytes > 0 || own.ReadTimeoutSeconds > 0 || own.WriteTimeoutSeconds > 0 {
			rows = append(rows, own)
		}
	}
	return rows
}

// strictest is the smaller limit, where 0 means none.
func strictest[T int | int64](a, b T) T {
	if a == 0 || (b > 0 && b < a) {
		return b
	}
	return a
}

// WithDomainLimitCeilings makes a lowered ceiling tighten limits already stored.
func WithDomainLimitCeilings(f func(ctx context.Context) (bodyBytes int64, timeoutSeconds int)) Option {
	return func(c *Controller) { c.domainLimitCeilings = f }
}

// clampDomainLimits applies min(stored, ceiling) to each field; 0 stays 0 and a 0 ceiling means unknown.
func clampDomainLimits(rows []store.DomainLimits, bodyCeil int64, timeoutCeil int) []store.DomainLimits {
	out := make([]store.DomainLimits, len(rows))
	for i, l := range rows {
		if bodyCeil > 0 && l.MaxBodyBytes > bodyCeil {
			l.MaxBodyBytes = bodyCeil
		}
		if timeoutCeil > 0 {
			l.ReadTimeoutSeconds = min(l.ReadTimeoutSeconds, timeoutCeil)
			l.WriteTimeoutSeconds = min(l.WriteTimeoutSeconds, timeoutCeil)
		}
		out[i] = l
	}
	return out
}

func attachDomainLimits(routes []ingress.ProxyRoute, rows []store.DomainLimits) []ingress.ProxyRoute {
	byDomain := make(map[string]store.DomainLimits, len(rows))
	for _, l := range rows {
		byDomain[l.Domain] = l
	}
	out := make([]ingress.ProxyRoute, 0, len(routes))
	for _, r := range routes {
		var rest []string
		for _, h := range r.Hosts {
			l, ok := byDomain[h]
			if !ok {
				rest = append(rest, h)
				continue
			}
			own := r
			own.Hosts = []string{h}
			if l.MaxBodyBytes > 0 {
				own.MaxBodyBytes = l.MaxBodyBytes
			}
			own.ReadTimeout = time.Duration(l.ReadTimeoutSeconds) * time.Second
			own.WriteTimeout = time.Duration(l.WriteTimeoutSeconds) * time.Second
			out = append(out, own)
		}
		if len(rest) > 0 {
			r.Hosts = rest
			out = append(out, r)
		}
	}
	return out
}
