package proxyroutes

import (
	"context"
	"errors"
	"fmt"
	"time"
)

const defaultRetryGap = 2 * time.Second

// ErrRetryUnsupported is returned for providers where a file change does not
// make the proxy re-attempt a certificate request.
var ErrRetryUnsupported = errors.New("retrying a certificate request is only supported for Traefik file routes")

// restoreAttempts bounds the tries to put the normal file back after a nudge.
const restoreAttempts = 3

// RetryCooldownError refuses a retry that comes too soon after the last one.
type RetryCooldownError struct {
	Domain string
	Wait   time.Duration
}

func (e *RetryCooldownError) Error() string {
	return fmt.Sprintf("the certificate for %s was just retried, try again in %s", e.Domain, e.Wait.Round(time.Second))
}

// Retry makes Traefik re-attempt a failed certificate request for domain. It
// rewrites the route file with a router priority one higher, waits RetryGap,
// then restores the normal file. Traefik ignores a reload whose parsed
// configuration is unchanged, so a comment would not work; a priority change
// does, and the restore leaves the stored route state untouched. A domain is nudged at most
// once per cooldown.
func (s *Syncer) Retry(ctx context.Context, domain string, cooldown time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.Plan(ctx)
	if err != nil {
		return err
	}
	if p.Provider.Kind() != KindTraefik || !p.Settings.Enabled() {
		return ErrRetryUnsupported
	}
	if p.Dir == nil {
		return p.DirErr
	}
	path := PathFromSettings(p.Settings.UpstreamHost, s.Unit)
	for _, it := range p.Items {
		if it.Domain != domain {
			continue
		}
		if it.Err != nil {
			return it.Err
		}
		if last := RetriedAt(domain); !last.IsZero() {
			if wait := cooldown - time.Since(last); wait > 0 {
				return &RetryCooldownError{Domain: domain, Wait: wait}
			}
		}
		prio := s.RouterPriority
		if prio == 0 {
			prio = DefaultRouterPriority
		}
		if prio < MaxRouterPriority {
			prio++
		} else {
			prio--
		}
		nudge := s.renderPrio(p.Provider, p.Settings, path, it.Target, prio)
		if nudge.Err != nil {
			return nudge.Err
		}
		// Saved first: putting it back is then a rename, which needs no free space.
		if err := p.Dir.keepPrevious([]string{it.File}, map[string][]byte{it.File: it.Content}); err != nil {
			return fmt.Errorf("proxyroutes: retry %s: %w", domain, err)
		}
		if err := p.Dir.Write(it.File, nudge.Content); err != nil {
			err = errors.Join(err, p.Dir.dropPrevious())
			return fmt.Errorf("proxyroutes: retry %s: %w", domain, err)
		}
		gap := s.RetryGap
		if gap <= 0 {
			gap = defaultRetryGap
		}
		RecordRetry(domain, time.Now())
		select {
		case <-ctx.Done():
		case <-time.After(gap):
		}
		// Restore even when the caller gave up, or the odd priority would stay.
		for try := 1; ; try++ {
			err := p.Dir.swapBackPrevious(it.File)
			if err == nil {
				return nil
			}
			if try == restoreAttempts {
				return fmt.Errorf("proxyroutes: restore %s: %w", domain, err)
			}
			time.Sleep(gap)
		}
	}
	return fmt.Errorf("proxyroutes: %s is not a routed domain", domain)
}
