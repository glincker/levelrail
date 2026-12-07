package secrets

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/glincker/levelrail/internal/store"
)

// DrillNamespace counts one namespace's stored values in a drill.
type DrillNamespace struct {
	Namespace string `json:"namespace"`
	Total     int    `json:"total"`
	OK        int    `json:"ok"`
	Failed    int    `json:"failed"`
}

// DrillCandidate reports how a rotation target key fares against the stored data keys.
type DrillCandidate struct {
	Fingerprint  string `json:"fingerprint"`
	SameAsActive bool   `json:"same_as_active"`
	Namespaces   int    `json:"namespaces"`
	// Unwrapped counts data keys the candidate reads as they are stored now.
	Unwrapped int `json:"unwrapped"`
	// RewrapOK counts data keys that survive unwrap under the active key, wrap under the candidate and unwrap again.
	RewrapOK int `json:"rewrap_ok"`
}

// DrillReport is the outcome of a read-only unwrap drill. It holds names and counts, never values.
type DrillReport struct {
	ActiveFingerprint string           `json:"active_fingerprint"`
	Total             int              `json:"total"`
	OK                int              `json:"ok"`
	Failed            int              `json:"failed"`
	Namespaces        []DrillNamespace `json:"namespaces"`
	FailedNames       []string         `json:"failed_names"`
	// FailedNamesTruncated is true when more values failed than FailedNames lists.
	FailedNamesTruncated bool            `json:"failed_names_truncated,omitempty"`
	Candidate            *DrillCandidate `json:"candidate,omitempty"`
}

// drillReader is the read-only slice of Store a drill may touch, so no write method is reachable.
type drillReader interface {
	GetServiceDEK(ctx context.Context, serviceName string) ([]byte, error)
	ListSecretCiphertexts(ctx context.Context, afterService, afterKey string, limit int) ([]store.SecretCiphertext, error)
}

var drillNamesMaxSource = func() int { return defaultDrillFailedNamesMax }

const defaultDrillFailedNamesMax = 100

// SetDrillFailedNamesMaxSource points the failed-name cap at a live setting.
func SetDrillFailedNamesMaxSource(fn func() int) {
	// ref: 5f3ac6ab676d
	if fn != nil {
		drillNamesMaxSource = fn
	}
}

func drillNamesMax() int {
	if n := drillNamesMaxSource(); n > 0 {
		return n
	}
	return defaultDrillFailedNamesMax
}

// Drill decrypts every stored value with the active key, and checks a candidate
// rotation target (when given) against each data key, writing nothing.
func (m *Manager) Drill(ctx context.Context, candidate *MasterKey) (DrillReport, error) {
	return runDrill(ctx, m.store, m.masterKey(), candidate)
}

func runDrill(ctx context.Context, rd drillReader, active, candidate *MasterKey) (DrillReport, error) {
	rep := DrillReport{ActiveFingerprint: active.Fingerprint(), Namespaces: []DrillNamespace{}, FailedNames: []string{}}
	if candidate != nil {
		rep.Candidate = &DrillCandidate{Fingerprint: candidate.Fingerprint()}
		rep.Candidate.SameAsActive = rep.Candidate.Fingerprint == rep.ActiveFingerprint
	}
	deks := map[string][]byte{}
	defer func() {
		for _, d := range deks {
			clear(d)
		}
	}()
	namesMax := drillNamesMax()
	byNS := map[string]*DrillNamespace{}
	var afterSvc, afterKey string
	for {
		if err := ctx.Err(); err != nil {
			return DrillReport{}, fmt.Errorf("secrets: drill: %w", err)
		}
		rows, err := rd.ListSecretCiphertexts(ctx, afterSvc, afterKey, preloadPageSize)
		if err != nil {
			return DrillReport{}, fmt.Errorf("secrets: drill: list values: %w", err)
		}
		for _, row := range rows {
			afterSvc, afterKey = row.ServiceName, row.EnvKey
			ns := byNS[row.ServiceName]
			if ns == nil {
				ns = &DrillNamespace{Namespace: row.ServiceName}
				byNS[row.ServiceName] = ns
				if err := drillLoadDEK(ctx, rd, active, candidate, row.ServiceName, deks, rep.Candidate); err != nil {
					return DrillReport{}, err
				}
			}
			ns.Total++
			rep.Total++
			if dek, ok := deks[row.ServiceName]; ok {
				if _, _, err := DecryptValue(dek, slotBinding(row.ServiceName, row.EnvKey), row.Ciphertext); err == nil {
					ns.OK++
					rep.OK++
					continue
				}
			}
			ns.Failed++
			rep.Failed++
			if len(rep.FailedNames) < namesMax {
				rep.FailedNames = append(rep.FailedNames, row.ServiceName+"/"+row.EnvKey)
			} else {
				rep.FailedNamesTruncated = true
			}
		}
		if len(rows) < preloadPageSize {
			break
		}
	}
	for _, ns := range byNS {
		rep.Namespaces = append(rep.Namespaces, *ns)
	}
	sort.Slice(rep.Namespaces, func(i, j int) bool { return rep.Namespaces[i].Namespace < rep.Namespaces[j].Namespace })
	return rep, nil
}

// drillLoadDEK unwraps one namespace's data key under the active key and scores the candidate against it.
func drillLoadDEK(ctx context.Context, rd drillReader, active, candidate *MasterKey, svc string, deks map[string][]byte, cand *DrillCandidate) error {
	if cand != nil {
		cand.Namespaces++
	}
	wrapped, err := rd.GetServiceDEK(ctx, svc)
	if err != nil {
		if errors.Is(err, store.ErrServiceDEKNotFound) {
			return nil
		}
		return fmt.Errorf("secrets: drill: read data key: %w", err)
	}
	if candidate != nil {
		if raw, err := candidate.UnwrapDEK(WrappedDEK(wrapped)); err == nil {
			cand.Unwrapped++
			clear(raw)
		}
	}
	raw, err := active.UnwrapDEK(WrappedDEK(wrapped))
	if err != nil {
		return nil
	}
	deks[svc] = raw
	if candidate != nil && drillRewrapRoundTrips(raw, candidate) {
		cand.RewrapOK++
	}
	return nil
}

func drillRewrapRoundTrips(raw []byte, candidate *MasterKey) bool {
	rewrapped, err := candidate.wrap(raw)
	if err != nil {
		return false
	}
	back, err := candidate.UnwrapDEK(WrappedDEK(rewrapped))
	if err != nil {
		return false
	}
	defer clear(back)
	return bytes.Equal(back, raw)
}
