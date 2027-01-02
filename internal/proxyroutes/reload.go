package proxyroutes

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// envRejectRetry is how long a rejected change waits before it is tried again.
const envRejectRetry = "APP_PROXY_REJECT_RETRY"

const defaultRejectRetry = 2 * time.Minute

type heldChange struct {
	hash  [sha256.Size]byte
	until time.Time
	err   *RejectedError
}

// changeHash identifies what a pass wants the directory to hold.
func changeHash(container string, want []File, keep map[string]bool) [sha256.Size]byte {
	// ref: 2cf622e5ccbc
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%q", container)
	for _, f := range want {
		_, _ = fmt.Fprintf(h, "%q%q", f.Name, f.Content)
	}
	kept := make([]string, 0, len(keep))
	for name := range keep {
		kept = append(kept, name)
	}
	slices.Sort(kept)
	_, _ = fmt.Fprintf(h, "%q", kept)
	var out [sha256.Size]byte
	h.Sum(out[:0])
	return out
}

func (s *Syncer) heldRejection(hash [sha256.Size]byte) *RejectedError {
	if s.held == nil || s.held.hash != hash || !time.Now().Before(s.held.until) {
		return nil
	}
	return s.held.err
}

func (s *Syncer) hold(hash [sha256.Size]byte, err *RejectedError) {
	s.held = &heldChange{hash: hash, until: time.Now().Add(durationEnv(envRejectRetry, defaultRejectRetry)), err: err}
}

// changes lists the managed files that applying want would write or remove.
// Names taken by a file that is not ours are never written.
func changes(have map[string][]byte, foreign []string, want []File, keep map[string]bool) []string {
	wanted := map[string]bool{}
	var names []string
	for _, f := range want {
		wanted[f.Name] = true
		if differs(have, f) && !slices.Contains(foreign, f.Name) {
			names = append(names, f.Name)
		}
	}
	return append(names, unwanted(have, wanted, keep)...)
}

// owedReloads splits the stored value: the containers that still have to
// load a change. A container name cannot hold a comma.
func owedReloads(stored string) []string {
	return strings.FieldsFunc(stored, func(r rune) bool { return r == ',' })
}

// setOwed records which containers are owed a reload, if that changed.
func (s *Syncer) setOwed(ctx context.Context, containers []string) error {
	stored, err := s.Store.ProxyReloadPending(ctx)
	if err != nil {
		return err
	}
	next := strings.Join(containers, ",")
	if next == stored {
		return nil
	}
	return s.Store.SetProxyReloadPending(ctx, next)
}

// settleReloads reloads each container and returns the ones still owed. A
// container that no longer exists serves nothing, so it owes nothing.
func (s *Syncer) settleReloads(ctx context.Context, containers []string) ([]string, error) {
	prov, ok := ProviderFor(KindNginx)
	if !ok || s.Exec == nil {
		return containers, nil
	}
	var left []string
	var errs []error
	for _, c := range containers {
		err := prov.Validate(ctx, s.Exec, c)
		if err == nil {
			err = prov.Reload(ctx, s.Exec, c)
		}
		if err != nil && !errors.Is(err, ErrContainerNotFound) {
			left = append(left, c)
			errs = append(errs, fmt.Errorf("%s: %w", c, err))
		}
	}
	return left, errors.Join(errs...)
}

// recoverInterrupted handles a change that was written but never confirmed:
// when the proxy refuses the files, the last confirmed ones come back.
func (s *Syncer) recoverInterrupted(ctx context.Context, p Plan) (bool, error) {
	prev, err := p.Dir.previous()
	if err != nil || len(prev) == 0 {
		return false, err
	}
	if err := p.Provider.Validate(ctx, s.Exec, p.Settings.Container); err != nil {
		s.warn(ctx, "proxy rejected an interrupted change", "", err)
		if err := p.Dir.restorePrevious(prev); err != nil {
			return false, fmt.Errorf("restore the previous route files: %w", err)
		}
	}
	return true, p.Dir.dropPrevious()
}
