package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

// secretLeakRuleKind marks the inbox entries written for secrets seen in app logs.
const secretLeakRuleKind = "secret_leak"

const secretLeakRuleName = "Secret in logs"

// secretLeakDeps is what the recorder reads to name a secret as one app sees it, and where it keeps records.
type secretLeakDeps interface {
	GetDesiredService(ctx context.Context, name string) (*store.DesiredService, error)
	ListSecretKeys(ctx context.Context, serviceName string) ([]store.SecretKeyInfo, error)
	ListAppIntegrationsForService(ctx context.Context, serviceName string) ([]store.AppIntegration, error)
	ListProjectSecretEnvKeys(ctx context.Context, projectID string) ([]string, error)
	GetProjectOrganizationID(ctx context.Context, projectID string) (string, error)
	ListOrganizationSecretEnvKeys(ctx context.Context, orgID string) ([]string, error)
	ListEnvironmentSecretEnvKeys(ctx context.Context, environmentID string) ([]string, error)
	RecordSecretLeak(ctx context.Context, seen store.SecretLeak, window time.Duration, now time.Time) (store.SecretLeak, bool, error)
}

// secretLeakHistory writes an entry that only the inbox shows: no channel is notified.
type secretLeakHistory interface {
	RecordHistory(ctx context.Context, e alerting.HistoryEntry) error
}

// SecretLeakRecorder is the telemetry.LeakSink of the control plane.
type SecretLeakRecorder struct {
	store   secretLeakDeps
	history secretLeakHistory
	window  func(context.Context) time.Duration
	logger  *slog.Logger
	now     func() time.Time
}

// NewSecretLeakRecorder builds a SecretLeakRecorder; history may be nil, which records without alerting.
func NewSecretLeakRecorder(s secretLeakDeps, h secretLeakHistory, window func(context.Context) time.Duration, logger *slog.Logger) *SecretLeakRecorder {
	// ref: 42519981eda2
	return &SecretLeakRecorder{store: s, history: h, window: window, logger: logger, now: time.Now}
}

type secretLeakRecordKey struct{ app, kind, name string }

// RecordLeaks stores each observation under a name the app can see; a value the app has no name for is dropped.
func (r *SecretLeakRecorder) RecordLeaks(ctx context.Context, seen []telemetry.LeakObservation) error {
	namers := map[string]secretLeakNamer{}
	merged := map[secretLeakRecordKey]store.SecretLeak{}
	var errs []error
	for _, o := range seen {
		if o.Shape != "" {
			mergeSecretLeak(merged, secretLeakRecordKey{o.App, store.SecretLeakKindShape, o.Shape}, o)
			continue
		}
		name, ok := namers[o.App]
		if !ok {
			var err error
			if name, err = r.namerFor(ctx, o.App); err != nil {
				errs = append(errs, err)
				name = func(secretmask.Origin) string { return "" }
			}
			namers[o.App] = name
		}
		var names []string
		for _, origin := range o.Origins {
			if n := name(origin); n != "" && !slices.Contains(names, n) {
				names = append(names, n)
			}
		}
		for _, n := range names {
			mergeSecretLeak(merged, secretLeakRecordKey{o.App, store.SecretLeakKindSecret, n}, o)
		}
	}
	window, now := r.window(ctx), r.now()
	for _, l := range merged {
		saved, due, err := r.store.RecordSecretLeak(ctx, l, window, now)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if due && r.history != nil {
			if err := r.history.RecordHistory(ctx, secretLeakInboxEntry(saved, now)); err != nil {
				errs = append(errs, fmt.Errorf("secretleak: alert for %q: %w", saved.App, err))
			}
		}
	}
	return errors.Join(errs...)
}

func mergeSecretLeak(into map[secretLeakRecordKey]store.SecretLeak, k secretLeakRecordKey, o telemetry.LeakObservation) {
	l, ok := into[k]
	if !ok {
		l = store.SecretLeak{App: k.app, Kind: k.kind, Name: k.name, FirstSeen: o.FirstSeen, LastSeen: o.LastSeen}
	}
	if o.FirstSeen.Before(l.FirstSeen) {
		l.FirstSeen = o.FirstSeen
	}
	if o.LastSeen.After(l.LastSeen) {
		l.LastSeen = o.LastSeen
	}
	l.Count += int64(o.Count)
	into[k] = l
}

func secretLeakInboxEntry(l store.SecretLeak, now time.Time) alerting.HistoryEntry {
	what := "Secret " + l.Name
	if l.Kind == store.SecretLeakKindShape {
		what = "A value shaped like a key (" + l.Name + ")"
	}
	return alerting.HistoryEntry{
		At: now, RuleID: secretLeakRuleKind, RuleName: secretLeakRuleName, RuleKind: secretLeakRuleKind,
		ResourceID: fmt.Sprintf("secret-leak:%s@%d", l.ID, now.Unix()),
		App:        l.App, Severity: alerting.SeverityWarning, Event: alerting.EventFired, Outcome: alerting.OutcomeSent,
		Detail: fmt.Sprintf("%s appeared in the logs of %s, %d time(s) so far. Rotate it and stop the app from printing it.", what, l.App, l.Count),
	}
}

// secretLeakNamer maps a stored slot to the name one app knows it by, empty when the app has no claim on it.
type secretLeakNamer func(secretmask.Origin) string

func (r *SecretLeakRecorder) namerFor(ctx context.Context, app string) (secretLeakNamer, error) {
	svc, err := r.store.GetDesiredService(ctx, app)
	if err != nil {
		return nil, fmt.Errorf("secretleak: load app %q: %w", app, err)
	}
	names := map[secretmask.Origin]string{}
	add := func(namespace string, keys []string) {
		for _, k := range keys {
			names[secretmask.Origin{Namespace: namespace, Key: k}] = k
		}
	}
	own, err := r.store.ListSecretKeys(ctx, app)
	if err != nil {
		return nil, fmt.Errorf("secretleak: list secrets of %q: %w", app, err)
	}
	for _, k := range own {
		add(app, []string{k.Key})
	}
	for k := range svc.VaultEnv {
		add(secretmask.RefNamespace(app), []string{k})
	}
	if err := r.addSharedLeakNames(ctx, svc, add); err != nil {
		return nil, fmt.Errorf("secretleak: shared secrets of %q: %w", app, err)
	}
	attached, err := r.store.ListAppIntegrationsForService(ctx, app)
	if err != nil {
		return nil, fmt.Errorf("secretleak: integrations of %q: %w", app, err)
	}
	integrationPrefixes := make([]string, 0, len(attached))
	for _, a := range attached {
		integrationPrefixes = append(integrationPrefixes, store.AppIntegrationSecretsKey(app, a.IntegrationKey))
	}
	databases := secretLeakDatabaseRefNames(svc)
	return func(o secretmask.Origin) string {
		if n, ok := names[o]; ok {
			return n
		}
		if slices.Contains(integrationPrefixes, o.Namespace) {
			return o.Key
		}
		// The CA certificate is public; every other slot of a referenced database is its credential.
		if o.Key == database.TLSCertEnvKey || strings.Contains(o.Namespace, "/") {
			return ""
		}
		return databases[o.Namespace]
	}, nil
}

func (r *SecretLeakRecorder) addSharedLeakNames(ctx context.Context, svc *store.DesiredService, add func(string, []string)) error {
	if svc.EnvironmentID != "" {
		keys, err := r.store.ListEnvironmentSecretEnvKeys(ctx, svc.EnvironmentID)
		if err != nil {
			return err
		}
		add(store.EnvironmentEnvSecretsKey(svc.EnvironmentID), keys)
	}
	if svc.ProjectID == "" {
		return nil
	}
	keys, err := r.store.ListProjectSecretEnvKeys(ctx, svc.ProjectID)
	if err != nil {
		return err
	}
	add(store.ProjectEnvSecretsKey(svc.ProjectID), keys)
	org, err := r.store.GetProjectOrganizationID(ctx, svc.ProjectID)
	if err != nil || org == "" {
		return err
	}
	if keys, err = r.store.ListOrganizationSecretEnvKeys(ctx, org); err != nil {
		return err
	}
	add(store.OrganizationEnvSecretsKey(org), keys)
	return nil
}

// secretLeakDatabaseRefNames maps a referenced database to the first env var that carries its credential into the app.
func secretLeakDatabaseRefNames(svc *store.DesiredService) map[string]string {
	out := map[string]string{}
	add := func(db, field, envVar string) {
		if field != "password" && field != "url" && field != "direct_url" && field != "read_url" {
			return
		}
		if have, ok := out[db]; !ok || envVar < have {
			out[db] = envVar
		}
	}
	for envVar, ref := range svc.DatabaseEnv {
		add(ref.Database, ref.Field, envVar)
	}
	if a := svc.DatabaseAttachment; a != nil {
		add(a.DatabaseName, a.Field, a.EnvVar)
	}
	return out
}
