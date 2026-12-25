package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/secretrotation"
	"github.com/glincker/levelrail/internal/store"
)

// released keeps the settings app runs with now, as its live release or as a container that is not ready yet.
func (f *reuseFixture) released(t *testing.T, app string, live bool) {
	t.Helper()
	ctx := context.Background()
	svc, err := f.db.GetDesiredService(ctx, app)
	if err != nil {
		t.Fatal(err)
	}
	s := store.ReleasedSettingsOf(*svc)
	if err := f.rt.readSharedTiers(ctx, *svc, s.Tiers); err != nil {
		t.Fatal(err)
	}
	for _, key := range store.SecretEnvNames(svc.SecretEnv) {
		if s.Secrets[key], err = f.mgr.Resolve(ctx, app, key); err != nil {
			t.Fatal(err)
		}
	}
	hashes, _ := f.rt.desiredEnvHashes(ctx, *svc)
	applied := store.AppliedConfig{ServiceName: app, Release: desiredRelease(*svc), EnvHashes: hashes, Fields: store.AppliedFields(*svc)}
	rec := store.ReleasedRecord{ServiceName: app, Release: applied.Release, ReleaseKey: svc.ReleaseKey(), RestartNonce: svc.RestartNonce,
		Image: svc.Image, Port: svc.Port, SettingsHash: store.ReleasedSettingsHash(applied)}
	if err := f.mgr.SealReleased(ctx, app, s, func(sealed []byte) error {
		rec.Sealed = sealed
		return f.db.SaveReleasedCandidate(ctx, applied, rec)
	}); err != nil {
		t.Fatal(err)
	}
	if !live {
		return
	}
	if ok, err := f.db.PromoteReleased(ctx, app, applied.Release, time.Now()); err != nil || !ok {
		t.Fatalf("promote = %v, %v", ok, err)
	}
}

// copyOf returns app's released settings after checking that no saved change waits.
func (f *reuseFixture) copyOf(t *testing.T, app string) store.ReleasedSettings {
	t.Helper()
	ctx := context.Background()
	svc, err := f.db.GetDesiredService(ctx, app)
	if err != nil {
		t.Fatal(err)
	}
	rec, err := f.rt.matchingCopy(ctx, *svc)
	if err != nil || rec == nil {
		t.Fatalf("no copy of %s: %v", app, err)
	}
	s, err := f.rt.openReleased(ctx, rec)
	if err != nil {
		t.Fatal(err)
	}
	in, err := f.rt.inheritedInputs(ctx, *svc)
	if err != nil {
		t.Fatal(err)
	}
	shared, config := in.changedSince(*svc, s, rec.ReleasedAt)
	pending, err := f.rt.computePendingChanges(ctx, *svc)
	if err != nil || pending.Pending || len(shared)+len(config) > 0 {
		t.Errorf("%s waits: %+v, shared %v, config %v, %v", app, pending.Changes, shared, config, err)
	}
	applied, err := f.db.GetAppliedConfig(ctx, app)
	if err != nil || applied == nil || rec.SettingsHash != store.ReleasedSettingsHash(*applied) {
		t.Errorf("%s: the copy's hash is not the one of the live settings: %v", app, err)
	}
	return s
}

func TestSecretReuseShare_ProtectedCopyFollowsRotation(t *testing.T) {
	ctx := context.Background()
	f := newReuseFixture(t)
	f.protect(t, "web")
	f.released(t, "web", true)
	if got := reuseStatus(f.share(t, false).Place.Rows, "web"); got != secretReuseMoved {
		t.Fatalf("web = %q", got)
	}
	s := f.copyOf(t, "web")
	if _, own := s.Secrets["STRIPE_KEY"]; own || len(s.SecretEnv) != 0 || s.Tiers[store.ReleasedTierProject]["STRIPE_KEY"] != reusedValue {
		t.Fatal("the released settings still hold the own copy")
	}
	if err := f.mgr.SetValueGuarded(ctx, store.ProjectEnvSecretsKey("proj_1"), "STRIPE_KEY", reuseNewValue, true); err != nil {
		t.Fatal(err)
	}
	if err := (rotationBackend{rt: f.rt}).ApplyRotated(ctx, "web", secretrotation.SharedPrefix+"project:proj_1", "STRIPE_KEY", reuseNewValue, false); err != nil {
		t.Fatal(err)
	}
	if err := f.rt.restartKeepingPending(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	// The restarted app starts on this copy.
	if s := f.copyOf(t, "web"); s.Tiers[store.ReleasedTierProject]["STRIPE_KEY"] != reuseNewValue || len(s.Secrets) != 0 {
		t.Error("a restart after the rotation brings the old value back")
	}
}

func TestSecretReuseShare_CandidateRefusesTheMove(t *testing.T) {
	f := newReuseFixture(t)
	f.app(t, "third", map[string]string{"STRIPE_KEY": reusedValue})
	f.released(t, "web", false)
	if got := reuseStatus(f.share(t, false).Place.Rows, "web"); got != secretReuseBlocked+":"+store.SecretSharePendingOpen {
		t.Errorf("web = %q", got)
	}
}

func TestSecretReuseShare_NothingWaitsInOtherCopies(t *testing.T) {
	ctx := context.Background()
	f := newReuseFixture(t)
	f.app(t, "builder", map[string]string{"STRIPE_KEY": reusedValue})
	if err := f.mgr.SetBuildEnabled(ctx, "builder", "STRIPE_KEY", true); err != nil {
		t.Fatal(err)
	}
	f.released(t, "web", true)
	f.released(t, "builder", true)
	f.share(t, false)
	if s := f.copyOf(t, "web"); len(s.Secrets) != 0 {
		t.Error("web keeps an own copy in its released settings")
	}
	if s := f.copyOf(t, "builder"); s.Secrets["STRIPE_KEY"] != reusedValue || s.Tiers[store.ReleasedTierProject]["STRIPE_KEY"] != reusedValue {
		t.Error("builder must keep its own value and know the shared one")
	}
}

func TestSecretReuseShare_FailedMoveRestoresTheCopy(t *testing.T) {
	f := newReuseFixture(t)
	f.protect(t, "web")
	f.released(t, "web", true)
	f.rt.apps = &failingMoveStore{DB: f.db, app: "web"}
	if got := reuseStatus(f.share(t, false).Place.Rows, "web"); got != secretReuseFailed+":"+reuseReasonError {
		t.Fatalf("web = %q", got)
	}
	if s := f.copyOf(t, "web"); s.Secrets["STRIPE_KEY"] != reusedValue || len(s.SecretEnv) != 1 {
		t.Error("the released settings lost the own copy the app still has")
	}
}

func TestReleasedCopyMove_KeepsAWaitingValue(t *testing.T) {
	s := store.ReleasedSettings{Secrets: map[string]string{"STRIPE_KEY": "live-value"}, SecretEnv: []store.SecretEnvRef{{Name: "STRIPE_KEY"}}}
	m := &releasedCopyMove{tier: store.ReleasedTierProject, key: "STRIPE_KEY", value: reusedValue}
	if m.apply(&s) || !m.seen || m.stands || s.Secrets["STRIPE_KEY"] != "live-value" || len(s.Tiers) != 0 {
		t.Errorf("a value that waits for its release was put into the copy: %+v", m.stands)
	}
}

func TestPendingChanges_NamesTheInheritedSecret(t *testing.T) {
	ctx := context.Background()
	f := newReuseFixture(t)
	f.app(t, "worker", nil)
	// builder has its own value under this name, so the shared one never reaches it.
	f.app(t, "builder", map[string]string{"STRIPE_KEY": reusedValue})
	if err := f.mgr.SetBuildEnabled(ctx, "builder", "STRIPE_KEY", true); err != nil {
		t.Fatal(err)
	}
	for _, app := range []string{"worker", "builder"} {
		f.released(t, app, true)
	}
	f.share(t, true)
	if err := f.db.MarkServicesEnvDirty(ctx, []string{"builder"}); err != nil {
		t.Fatal(err)
	}
	waiting := func(app string) map[string][]string {
		t.Helper()
		rec := httptest.NewRecorder()
		f.rt.Handler().ServeHTTP(rec, authedRequest(t, f.cookie, http.MethodGet, "/api/v1/apps/"+app+"/pending-changes", ""))
		var res pendingChangesResource
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || rec.Code != http.StatusOK || !res.Pending {
			t.Fatalf("pending = %d %s", rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), reusedValue) {
			t.Error("a value is in the response")
		}
		out := map[string][]string{}
		for _, c := range res.Changes {
			out[c.Kind] = c.Keys
		}
		return out
	}
	want := map[string][]string{pendingKindShared: {"STRIPE_KEY"}}
	if got := waiting("worker"); !reflect.DeepEqual(got, want) {
		t.Errorf("after the share = %v, want %v", got, want)
	}
	svc, err := f.db.GetDesiredService(ctx, "worker")
	if err != nil {
		t.Fatal(err)
	}
	svc.Env = map[string]string{"LOG_LEVEL": "debug"}
	if err := f.db.SaveDesiredService(ctx, *svc); err != nil {
		t.Fatal(err)
	}
	want[pendingKindEnv] = []string{"LOG_LEVEL"}
	if got := waiting("worker"); !reflect.DeepEqual(got, want) {
		t.Errorf("after another variable = %v, want %v", got, want)
	}
	if got := waiting("builder"); got[pendingKindShared] != nil {
		t.Errorf("builder keeps its own value but lists %v", got)
	}
}
