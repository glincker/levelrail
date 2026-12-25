package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// releasedCopyMove repeats a move in the settings an app was last released with: the key goes from the
// app's own secrets to the shared tier with the same value.
type releasedCopyMove struct {
	tier, key, value string
	// seen means the app has a copy, stands that the copy gives the app this value through the tier.
	seen, stands bool
}

// apply may run again on a newer copy, so it starts over each time.
func (m *releasedCopyMove) apply(s *store.ReleasedSettings) bool {
	// ref: 7e760de9d9b8
	*m = releasedCopyMove{tier: m.tier, key: m.key, value: m.value, seen: true}
	if releasedKeyCloser(s, m.tier, m.key) || releasedTierFiltered(s, m.tier, m.key, m.value) {
		return false
	}
	shared, hasShared := s.Tiers[m.tier][m.key]
	own, hasOwn := s.Secrets[m.key]
	if !hasOwn {
		m.stands = hasShared && shared == m.value
		return false
	}
	if own != m.value {
		// The live app runs another value, so the saved one still waits for a release.
		return false
	}
	s.SecretEnv = dropSecretEnvRef(s.SecretEnv, m.key)
	delete(s.Secrets, m.key)
	setReleasedTierSecret(s, m.tier, m.key, m.value)
	m.stands = true
	return true
}

func setReleasedTierSecret(s *store.ReleasedSettings, tier, key, value string) {
	if s.Tiers == nil {
		s.Tiers = map[string]map[string]string{}
	}
	if s.Tiers[tier] == nil {
		s.Tiers[tier] = map[string]string{}
	}
	s.Tiers[tier][key] = value
	if !slices.Contains(s.TierSecrets, key) {
		s.TierSecrets = append(s.TierSecrets, key)
	}
}

// releasedKeyCloser reports whether the copy sets key closer than tier, other than as an own secret.
func releasedKeyCloser(s *store.ReleasedSettings, tier, key string) bool {
	_, plain := s.Env[key]
	_, vault := s.VaultEnv[key]
	_, database := s.DatabaseEnv[key]
	_, integration := s.Tiers[store.ReleasedTierIntegrations][key]
	_, environment := s.Tiers[store.ReleasedTierEnvironment][key]
	return plain || vault || database || integration || (environment && tier == store.ReleasedTierProject) ||
		(s.DatabaseAttachment != nil && s.DatabaseAttachment.EnvVar == key) || slices.Contains(s.Platform, key)
}

// releasedTierFiltered reports whether the labels in the copy hold the project's key back from the app.
func releasedTierFiltered(s *store.ReleasedSettings, tier, key, value string) bool {
	return tier == store.ReleasedTierProject && optedOutOfProjectEnv(store.DesiredService{Labels: s.Labels}, key, value)
}

// releasedMoveStore writes an edited copy through the move, so both change in one transaction.
type releasedMoveStore struct {
	releasedRecordStore
	move func(from, to []byte) error
}

func (s releasedMoveStore) ReplaceReleasedSealed(_ context.Context, _ string, from, to []byte) error {
	return s.move(from, to)
}

// moveWithReleased runs move with the edited settings of app's last release, or without any when the
// copy needs no edit. A container still starting has a copy too, and the store refuses the move then.
func (rt *Router) moveWithReleased(ctx context.Context, app string, m *releasedCopyMove, protected bool, move func(from, to []byte) error) error {
	moved := false
	st, ok := rt.apps.(releasedRecordStore)
	sealer, sealOK := rt.secrets.(releasedSealer)
	if ok && sealOK {
		w := releasedMoveStore{releasedRecordStore: st, move: func(from, to []byte) error {
			err := move(from, to)
			moved = err == nil
			return err
		}}
		if err := rt.editReleasedCopy(ctx, app, w, sealer, st.GetReleasedRecord, m.apply); err != nil || moved {
			return err
		}
	}
	if protected && m.seen && !m.stands {
		return &store.SecretShareBlockedError{Reason: store.SecretSharePendingOpen}
	}
	return move(nil, nil)
}

// noteSharedInCopies adds a finished shared secret to the released settings of apps that keep a closer
// value. It changes nothing they start with, and without it the key would read as waiting there.
func (rt *Router) noteSharedInCopies(r *http.Request, p *reuseProject, plan *reuseSharePlan) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), secretReuseUndoTimeout)
	defer cancel()
	place := plan.place
	for _, svc := range slices.Concat(p.apps, p.previews) {
		if slices.Contains(place.NewApps, svc.Name) || !tierListedFor(svc, apiclient.SecretReuseTarget{Kind: place.Kind, ID: place.ID}) {
			continue
		}
		err := rt.editReleased(ctx, svc.Name, func(s *store.ReleasedSettings) bool {
			_, own := s.Secrets[place.Key]
			_, listed := s.Tiers[place.Kind][place.Key]
			// Without a closer value the app would start to receive the secret, which nobody released.
			if listed || (!own && !releasedKeyCloser(s, place.Kind, place.Key) && !releasedTierFiltered(s, place.Kind, place.Key, plan.value)) {
				return false
			}
			setReleasedTierSecret(s, place.Kind, place.Key, plan.value)
			return true
		})
		if err != nil && !errors.Is(err, store.ErrServiceNotFound) {
			rt.logger.Error("api: secret reuse: shared secret not noted in released settings", slog.String("name", svc.Name), slog.String("key", place.Key), slog.String("error", err.Error()))
		}
	}
}

// tierListedFor reports whether t is one of the shared tiers read for svc, before any key is held back.
func tierListedFor(svc store.DesiredService, t apiclient.SecretReuseTarget) bool {
	if t.Kind == sharedKindEnvironment {
		return svc.EnvironmentID == t.ID
	}
	return svc.ProjectID == t.ID && svc.Labels[spec.NoSharedEnvLabel] == ""
}
