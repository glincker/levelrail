package alerting

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

func TestRestartTracker_FirstStart_NotCountedAsRestart(t *testing.T) {
	tr := NewRestartTracker()
	now := time.Now()
	tr.Observe("service:web", "web-abc12345", now)

	if got := tr.CountSince("service:web", now.Add(-time.Hour)); got != 0 {
		t.Errorf("CountSince() = %d, want 0 (a container's first-ever start is not a restart)", got)
	}
}

func TestRestartTracker_SubsequentStarts_CountAsRestarts(t *testing.T) {
	tr := NewRestartTracker()
	base := time.Now()
	tr.Observe("service:web", "web-abc12345", base)                    // first: not counted
	tr.Observe("service:web", "web-abc12345", base.Add(time.Minute))   // restart 1
	tr.Observe("service:web", "web-abc12345", base.Add(2*time.Minute)) // restart 2

	if got := tr.CountSince("service:web", base.Add(-time.Hour)); got != 2 {
		t.Errorf("CountSince() = %d, want 2", got)
	}
}

// Can return a canned error to exercise Observe's log-and-continue path.
type fakeRestartRecorder struct {
	calls []fakeRestartRecord
	err   error
}

type fakeRestartRecord struct {
	serviceName string
	at          time.Time
}

func (f *fakeRestartRecorder) RecordContainerRestart(_ context.Context, serviceName string, at time.Time) error {
	f.calls = append(f.calls, fakeRestartRecord{serviceName: serviceName, at: at})
	return f.err
}

func TestRestartTracker_WithRecorder_PersistsEachRealRestart(t *testing.T) {
	recorder := &fakeRestartRecorder{}
	tr := NewRestartTracker().WithRecorder(recorder, nil)
	base := time.Now()

	tr.Observe("service:web", "web-abc12345", base)                    // first start: not a restart, not recorded
	tr.Observe("service:web", "web-abc12345", base.Add(time.Minute))   // restart 1
	tr.Observe("service:web", "web-abc12345", base.Add(2*time.Minute)) // restart 2

	if len(recorder.calls) != 2 {
		t.Fatalf("recorder.calls = %+v, want 2 (one per real restart, first start excluded)", recorder.calls)
	}
	if recorder.calls[0].serviceName != "web" || !recorder.calls[0].at.Equal(base.Add(time.Minute)) {
		t.Errorf("recorder.calls[0] = %+v, want {web, %v}", recorder.calls[0], base.Add(time.Minute))
	}
	if recorder.calls[1].serviceName != "web" || !recorder.calls[1].at.Equal(base.Add(2*time.Minute)) {
		t.Errorf("recorder.calls[1] = %+v, want {web, %v}", recorder.calls[1], base.Add(2*time.Minute))
	}

	// The tracker's own in-memory crashloop bookkeeping is unaffected by
	// having a recorder attached.
	if got := tr.CountSince("service:web", base.Add(-time.Hour)); got != 2 {
		t.Errorf("CountSince() = %d, want 2", got)
	}
}

func TestRestartTracker_NoRecorder_ObserveStillWorks(t *testing.T) {
	// A nil recorder must be safe, which the other tests rely on implicitly.
	tr := NewRestartTracker()
	base := time.Now()
	tr.Observe("service:web", "web-abc12345", base)
	tr.Observe("service:web", "web-abc12345", base.Add(time.Minute))

	if got := tr.CountSince("service:web", base.Add(-time.Hour)); got != 1 {
		t.Errorf("CountSince() = %d, want 1", got)
	}
}

func TestRestartTracker_WithRecorder_RecordFailure_DoesNotBlockObserve(t *testing.T) {
	recorder := &fakeRestartRecorder{err: errors.New("telemetry store unreachable")}
	tr := NewRestartTracker().WithRecorder(recorder, nil)
	base := time.Now()

	tr.Observe("service:web", "web-abc12345", base)
	tr.Observe("service:web", "web-abc12345", base.Add(time.Minute))

	if len(recorder.calls) != 1 {
		t.Fatalf("recorder.calls = %+v, want 1 (the write was attempted despite the canned error)", recorder.calls)
	}
	// A failed persistence write must not stop this tracker's own
	// in-memory count from updating: crashloop detection stays correct
	// even if telemetry is down.
	if got := tr.CountSince("service:web", base.Add(-time.Hour)); got != 1 {
		t.Errorf("CountSince() = %d, want 1 (in-memory tracking unaffected by the recorder failure)", got)
	}
}

func TestRestartTracker_NewContainerName_FirstStartNotCounted(t *testing.T) {
	// A redeploy produces a new container name (different image hash):
	// its first start must not be counted as a restart, even though the
	// same resourceID already has restart history from the old name.
	tr := NewRestartTracker()
	base := time.Now()
	tr.Observe("service:web", "web-oldhash1", base)
	tr.Observe("service:web", "web-oldhash1", base.Add(time.Minute)) // 1 restart on the old container

	tr.Observe("service:web", "web-newhash2", base.Add(2*time.Minute)) // new deploy: first start of a new name

	if got := tr.CountSince("service:web", base.Add(-time.Hour)); got != 1 {
		t.Errorf("CountSince() = %d, want 1 (only the old container's real restart, not the new deploy's first start)", got)
	}
}

func TestRestartTracker_CountSince_RespectsWindow(t *testing.T) {
	tr := NewRestartTracker()
	base := time.Now()
	tr.Observe("service:web", "web-abc12345", base)
	tr.Observe("service:web", "web-abc12345", base.Add(time.Minute))    // inside a 5m window from base+10m
	tr.Observe("service:web", "web-abc12345", base.Add(20*time.Minute)) // outside if we ask relative to base+10m-5m..base+10m

	if got := tr.CountSince("service:web", base.Add(9*time.Minute)); got != 1 {
		t.Errorf("CountSince(base+9m) = %d, want 1 (only base+20m falls after that cutoff)", got)
	}
}

func TestRestartTracker_Prune_DropsOldEntriesOnly(t *testing.T) {
	tr := NewRestartTracker()
	base := time.Now()
	tr.Observe("service:web", "web-abc12345", base)
	tr.Observe("service:web", "web-abc12345", base.Add(time.Minute)) // old, should be pruned
	tr.Observe("service:web", "web-abc12345", base.Add(2*time.Hour)) // recent, should stay

	tr.Prune(base.Add(time.Hour))

	if got := tr.CountSince("service:web", base.Add(-24*time.Hour)); got != 1 {
		t.Errorf("CountSince() after Prune = %d, want 1 (only the recent restart survives)", got)
	}
}

func TestResolveResourceID(t *testing.T) {
	services := []store.DesiredService{{Name: "web"}, {Name: "web-worker"}}

	tests := []struct {
		name          string
		containerName string
		wantID        string
		wantOK        bool
	}{
		{name: "exact match", containerName: "web-abc12345", wantID: "service:web", wantOK: true},
		{name: "different service that happens to prefix-match", containerName: "web-worker-abc12345", wantID: "service:web-worker", wantOK: true},
		{name: "replica suffix", containerName: "web-abc12345-r1", wantID: "service:web", wantOK: true},
		{name: "replica suffix on prefixed service", containerName: "web-worker-abc12345-r12", wantID: "service:web-worker", wantOK: true},
		{name: "bad replica suffix", containerName: "web-abc12345-rx", wantOK: false},
		{name: "unrelated name", containerName: "totally-unrelated", wantOK: false},
		{name: "right prefix, wrong suffix length", containerName: "web-abc", wantOK: false},
		{name: "right prefix, non-hex suffix", containerName: "web-zzzzzzzz", wantOK: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			id, ok := resolveResourceID(services, tt.containerName)
			if ok != tt.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tt.wantOK)
			}
			if ok && id != tt.wantID {
				t.Errorf("id = %q, want %q", id, tt.wantID)
			}
		})
	}
}

func TestEvaluateCrashloop_BelowThreshold_NotFiring(t *testing.T) {
	tr := NewRestartTracker()
	now := time.Now()
	tr.Observe("service:web", "web-h1", now)
	tr.Observe("service:web", "web-h1", now.Add(time.Second)) // 1 restart

	r := Rule{ID: "cl1", Kind: KindCrashloop, ResourceID: "service:web", RestartCountThreshold: 3, RestartWindow: time.Hour}
	got := EvaluateCrashloop(tr, r, now.Add(time.Minute))

	if got.Firing {
		t.Error("Firing = true, want false: only 1 restart against a threshold of 3")
	}
	if got.LastValue == nil || *got.LastValue != 1 {
		t.Errorf("LastValue = %v, want 1", got.LastValue)
	}
}

func TestEvaluateCrashloop_AtThreshold_FiresImmediately(t *testing.T) {
	tr := NewRestartTracker()
	now := time.Now()
	tr.Observe("service:web", "web-h1", now)
	tr.Observe("service:web", "web-h1", now.Add(1*time.Second))
	tr.Observe("service:web", "web-h1", now.Add(2*time.Second))
	tr.Observe("service:web", "web-h1", now.Add(3*time.Second)) // 3 restarts

	r := Rule{ID: "cl1", Kind: KindCrashloop, ResourceID: "service:web", RestartCountThreshold: 3, RestartWindow: time.Hour}
	got := EvaluateCrashloop(tr, r, now.Add(time.Minute))

	if !got.Firing {
		t.Error("Firing = false, want true: 3 restarts meets a threshold of 3, no ForDuration debounce for crashloop")
	}
	if got.FiringSince == nil {
		t.Error("FiringSince = nil, want set")
	}
}

func TestEvaluateCrashloop_RestartsAgeOutOfWindow_Clears(t *testing.T) {
	tr := NewRestartTracker()
	now := time.Now()
	tr.Observe("service:web", "web-h1", now)
	tr.Observe("service:web", "web-h1", now.Add(time.Second))
	tr.Observe("service:web", "web-h1", now.Add(2*time.Second))
	tr.Observe("service:web", "web-h1", now.Add(3*time.Second))

	r := Rule{ID: "cl1", Kind: KindCrashloop, ResourceID: "service:web", RestartCountThreshold: 3, RestartWindow: time.Minute, Firing: true}
	// Evaluate far enough later that the restart window (1m) no longer covers those old restarts.
	got := EvaluateCrashloop(tr, r, now.Add(time.Hour))

	if got.Firing {
		t.Error("Firing = true, want false: all restarts have aged out of the 1m window")
	}
}

// fakeEventSource and fakeServiceLister support Run's integration test.
type fakeEventSource struct {
	events chan docker.Event
	errs   chan error
}

func (f *fakeEventSource) Events(_ context.Context) (<-chan docker.Event, <-chan error) {
	return f.events, f.errs
}

type fakeServiceLister struct {
	services []store.DesiredService
	err      error
}

func (f *fakeServiceLister) ListDesiredServices(_ context.Context) ([]store.DesiredService, error) {
	return f.services, f.err
}

func TestRestartTracker_Run_ResolvesAndTracksRealEvents(t *testing.T) {
	tr := NewRestartTracker()
	source := &fakeEventSource{events: make(chan docker.Event, 10), errs: make(chan error, 1)}
	lister := &fakeServiceLister{services: []store.DesiredService{{Name: "web"}}}

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	done := make(chan error, 1)
	go func() { done <- tr.Run(ctx, source, lister, 20*time.Millisecond, nil) }()

	now := time.Now()
	source.events <- docker.Event{Action: docker.EventStart, ContainerName: "web-abc12345", Time: now}
	source.events <- docker.Event{Action: docker.EventStart, ContainerName: "web-abc12345", Time: now.Add(time.Second)} // restart
	source.events <- docker.Event{Action: docker.EventDie, ContainerName: "web-abc12345", Time: now.Add(2 * time.Second)}
	source.events <- docker.Event{Action: docker.EventStart, ContainerName: "unrelated-thing-99999999", Time: now} // no matching service: ignored

	<-ctx.Done()
	if err := <-done; !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Run() error = %v, want context.DeadlineExceeded", err)
	}

	if got := tr.CountSince("service:web", now.Add(-time.Hour)); got != 1 {
		t.Errorf("CountSince() = %d, want 1 (one real restart; the die event and the unrelated container's start must not count)", got)
	}
}

// Records each save so a test can assert whether a rollback was triggered.
type fakeAutoRollbackStore struct {
	svc            store.DesiredService
	getErr         error
	attempts       []store.DeployAttempt
	listErr        error
	saveErr        error
	saveAttemptErr error
	savedServices  []store.DesiredService
	savedAttempts  []store.DeployAttempt
	finishedIDs    []string
	audits         []store.AuditEntry
}

func (f *fakeAutoRollbackStore) SaveAuditEntry(_ context.Context, e store.AuditEntry) error {
	f.audits = append(f.audits, e)
	return nil
}

func (f *fakeAutoRollbackStore) GetDesiredService(_ context.Context, _ string) (*store.DesiredService, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	svc := f.svc
	return &svc, nil
}

func (f *fakeAutoRollbackStore) ListDeployAttempts(_ context.Context, _ string) ([]store.DeployAttempt, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.attempts, nil
}

// Applies the save to svc so a rearm test re-reads the rolled-back image; a non-nil saveErr fails before anything is recorded.
func (f *fakeAutoRollbackStore) SaveDesiredService(_ context.Context, svc store.DesiredService) error {
	if f.saveErr != nil {
		return f.saveErr
	}
	f.savedServices = append(f.savedServices, svc)
	f.svc = svc
	return nil
}

// Prepends to attempts, newest first, so a rollback is visible to PreviousKnownGoodImage.
func (f *fakeAutoRollbackStore) SaveDeployAttempt(_ context.Context, a store.DeployAttempt) error {
	f.savedAttempts = append(f.savedAttempts, a)
	if f.saveAttemptErr != nil {
		return f.saveAttemptErr
	}
	f.attempts = append([]store.DeployAttempt{a}, f.attempts...)
	return nil
}

// Marks the matching attempt's status in place, so a rollback's attempt reads back as succeeded.
func (f *fakeAutoRollbackStore) FinishDeployAttempt(_ context.Context, id, status string, _ time.Time, _ string) error {
	f.finishedIDs = append(f.finishedIDs, id)
	for i := range f.attempts {
		if f.attempts[i].ID == id {
			f.attempts[i].Status = status
		}
	}
	return nil
}

func TestMaybeAutoRollback_Enabled_RollsBackToPreviousImage(t *testing.T) {
	st := &fakeAutoRollbackStore{
		svc: store.DesiredService{Name: "web", Image: "web:v3", AutoRollbackOnCrashloop: true},
		attempts: []store.DeployAttempt{
			{Image: "web:v3", Status: store.DeployAttemptStatusSucceeded},
			{Image: "web:v2", Status: store.DeployAttemptStatusSucceeded},
			{Image: "web:v1", Status: store.DeployAttemptStatusSucceeded},
		},
	}
	nudger := &fakeAutoRollbackNudger{}

	MaybeAutoRollback(context.Background(), st, nudger, nil, "service:web", nil)

	if len(st.savedServices) != 1 || st.savedServices[0].Image != "web:v2" {
		t.Fatalf("savedServices = %+v, want one save with image web:v2", st.savedServices)
	}
	if len(st.savedAttempts) != 1 || st.savedAttempts[0].Source != store.DeployAttemptSourceAutoRollback {
		t.Fatalf("savedAttempts = %+v, want one with Source=%q", st.savedAttempts, store.DeployAttemptSourceAutoRollback)
	}
	if nudger.calls != 1 {
		t.Errorf("nudger.calls = %d, want 1", nudger.calls)
	}
}

// Covers a SaveDeployAttempt failure after the desired state already moved: the tracker must still be marked handled.
func TestMaybeAutoRollback_AttemptRecordFails_DesiredStateStillMovesAndTrackerStillRecords(t *testing.T) {
	st := &fakeAutoRollbackStore{
		svc: store.DesiredService{Name: "web", Image: "web:v3", AutoRollbackOnCrashloop: true},
		attempts: []store.DeployAttempt{
			{Image: "web:v3", Status: store.DeployAttemptStatusSucceeded},
			{Image: "web:v2", Status: store.DeployAttemptStatusSucceeded},
		},
		saveAttemptErr: errors.New("db unavailable"),
	}
	nudger := &fakeAutoRollbackNudger{}
	tracker := NewAutoRollbackTracker()

	MaybeAutoRollback(context.Background(), st, nudger, tracker, "service:web", nil)

	if len(st.savedServices) != 1 || st.savedServices[0].Image != "web:v2" {
		t.Fatalf("savedServices = %+v, want one save with image web:v2 despite the attempt-record failure", st.savedServices)
	}
	if nudger.calls != 1 {
		t.Errorf("nudger.calls = %d, want 1: desired state landed, the reconciler must still be nudged", nudger.calls)
	}
	if !tracker.alreadyHandled("service:web", "web:v2") {
		t.Error("tracker did not record the rollback: a retry on the next tick would fire again for the same incident")
	}
}

func TestMaybeAutoRollback_Disabled_NeverFires(t *testing.T) {
	st := &fakeAutoRollbackStore{
		svc: store.DesiredService{Name: "web", Image: "web:v3", AutoRollbackOnCrashloop: false},
		attempts: []store.DeployAttempt{
			{Image: "web:v2", Status: store.DeployAttemptStatusSucceeded},
		},
	}
	nudger := &fakeAutoRollbackNudger{}

	MaybeAutoRollback(context.Background(), st, nudger, nil, "service:web", nil)

	if len(st.savedServices) != 0 {
		t.Errorf("savedServices = %+v, want none: auto-rollback is off for this app", st.savedServices)
	}
	if nudger.calls != 0 {
		t.Errorf("nudger.calls = %d, want 0", nudger.calls)
	}
}

func TestMaybeAutoRollback_NoOlderImage_NoPanicNoRollback(t *testing.T) {
	st := &fakeAutoRollbackStore{
		svc: store.DesiredService{Name: "web", Image: "web:v1", AutoRollbackOnCrashloop: true},
		attempts: []store.DeployAttempt{
			{Image: "web:v1", Status: store.DeployAttemptStatusSucceeded},
		},
	}
	nudger := &fakeAutoRollbackNudger{}

	MaybeAutoRollback(context.Background(), st, nudger, nil, "service:web", nil)

	if len(st.savedServices) != 0 {
		t.Errorf("savedServices = %+v, want none: already on the oldest known image", st.savedServices)
	}
	if nudger.calls != 0 {
		t.Errorf("nudger.calls = %d, want 0", nudger.calls)
	}
}

func TestMaybeAutoRollback_NotServiceScopedResourceID_NoOp(t *testing.T) {
	st := &fakeAutoRollbackStore{svc: store.DesiredService{Name: "web", Image: "web:v1", AutoRollbackOnCrashloop: true}}

	MaybeAutoRollback(context.Background(), st, nil, nil, "node:some-node-id", nil)

	if len(st.savedServices) != 0 {
		t.Errorf("savedServices = %+v, want none for a non-service resourceID", st.savedServices)
	}
}

func TestAutoRollbackTracker_NilReceiver_NeverPanicsAlwaysUnarmed(t *testing.T) {
	var tr *AutoRollbackTracker
	if tr.armed("service:web") {
		t.Error("armed() on a nil tracker = true, want false")
	}
	if tr.alreadyHandled("service:web", "web:v1") {
		t.Error("alreadyHandled() on a nil tracker = true, want false")
	}
	tr.record("service:web", "web:v1") // must not panic
}

func TestAutoRollbackTracker_RecordThenAlreadyHandled(t *testing.T) {
	tr := NewAutoRollbackTracker()
	if tr.armed("service:web") {
		t.Error("armed() before any record = true, want false")
	}

	tr.record("service:web", "web:v1")

	if !tr.armed("service:web") {
		t.Error("armed() after a record = false, want true")
	}
	if !tr.alreadyHandled("service:web", "web:v1") {
		t.Error("alreadyHandled(same image) = false, want true")
	}
	if tr.alreadyHandled("service:web", "web:v2") {
		t.Error("alreadyHandled(different image) = true, want false: a changed desired image is a new incident")
	}
	if tr.alreadyHandled("service:other", "web:v1") {
		t.Error("alreadyHandled() leaked across resourceIDs")
	}
}

// Reproduces the field bug: a second bad image deployed while the rule stays Firing must still roll back.
func TestMaybeAutoRollback_Rearm_NewDeployAfterRollback_FiresAgain(t *testing.T) {
	st := &fakeAutoRollbackStore{
		svc: store.DesiredService{Name: "web", Image: "web:badA", AutoRollbackOnCrashloop: true},
		attempts: []store.DeployAttempt{
			{Image: "web:badA", Status: store.DeployAttemptStatusSucceeded},
			{Image: "web:good", Status: store.DeployAttemptStatusSucceeded},
		},
	}
	nudger := &fakeAutoRollbackNudger{}
	tracker := NewAutoRollbackTracker()

	// Episode 1: web:badA is crash-looping. Rolls back to web:good.
	MaybeAutoRollback(context.Background(), st, nudger, tracker, "service:web", nil)
	if len(st.savedServices) != 1 || st.savedServices[0].Image != "web:good" {
		t.Fatalf("after episode 1: savedServices = %+v, want one save with image web:good", st.savedServices)
	}

	// The rule never resolves, but a different bad image is deployed, so the rollback must fire again.
	st.svc.Image = "web:badB"
	st.attempts = append([]store.DeployAttempt{{Image: "web:badB", Status: store.DeployAttemptStatusSucceeded}}, st.attempts...)

	// Episode 2, same tracker, called again exactly as Engine.Tick's new
	// stillFiring branch would.
	MaybeAutoRollback(context.Background(), st, nudger, tracker, "service:web", nil)

	if len(st.savedServices) != 2 {
		t.Fatalf("after episode 2: savedServices = %+v, want two saves total (one per distinct bad deploy)", st.savedServices)
	}
	if got := st.savedServices[1].Image; got != "web:good" {
		t.Errorf("episode 2 rolled back to %q, want web:good (not web:badB, the image that just caused it)", got)
	}
	if nudger.calls != 2 {
		t.Errorf("nudger.calls = %d, want 2", nudger.calls)
	}

	// Nothing else changes: a third call against the same still-unresolved
	// image must not fire a third time.
	MaybeAutoRollback(context.Background(), st, nudger, tracker, "service:web", nil)
	if len(st.savedServices) != 2 {
		t.Errorf("after a repeat call with no image change: savedServices = %+v, want still exactly 2", st.savedServices)
	}
}

// fakeAutoRollbackNudger counts Nudge calls for MaybeAutoRollback's own
// tests.
type fakeAutoRollbackNudger struct{ calls int }

func (f *fakeAutoRollbackNudger) Nudge() { f.calls++ }

// A held, failing previous release keeps restarting under the same service;
// only the watched release's own containers may count against it.
func TestRestartTracker_CountContainersSince_IgnoresOtherReleases(t *testing.T) {
	tr := NewRestartTracker()
	base := time.Now()
	for _, name := range []string{"web-aaaaaaaa", "web-bbbbbbbb"} {
		tr.Observe("service:web", name, base)
	}
	tr.Observe("service:web", "web-bbbbbbbb", base.Add(time.Minute))
	tr.Observe("service:web", "web-bbbbbbbb", base.Add(2*time.Minute))

	if got := tr.CountContainersSince([]string{"web-aaaaaaaa"}, base.Add(-time.Hour)); got != 0 {
		t.Errorf("CountContainersSince(healthy release) = %d, want 0", got)
	}
	if got := tr.CountContainersSince([]string{"web-bbbbbbbb"}, base.Add(-time.Hour)); got != 2 {
		t.Errorf("CountContainersSince(crashing release) = %d, want 2", got)
	}
}

// A looping worker fires the app's alert by name, and only web's own loop rolls the release back.
func TestEngine_WorkerCrashloopAlertsWithoutRollback(t *testing.T) {
	now := time.Now()
	tr := NewRestartTracker()
	source := &fakeEventSource{events: make(chan docker.Event, 20), errs: make(chan error, 1)}
	start := func(name string) {
		source.events <- docker.Event{Action: docker.EventStart, ContainerName: name, Time: now}
	}
	for range 3 {
		start("web_p_mail-queue-abc12345")
		start("web_p_release")
		start("web_p_init-seed")
		start("web-api_p_worker-abc12345")
	}
	close(source.events)
	if err := tr.Run(context.Background(), source, &fakeServiceLister{services: []store.DesiredService{{Name: "web"}}}, time.Hour, nil); err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := Rule{ID: "cl1", Kind: KindCrashloop, ResourceID: "service:web", RestartCountThreshold: 2, RestartWindow: time.Hour, Enabled: true}
	spy := &spyNotifier{}
	engine := newTestEngine(newFakeRuleStore(r), nil, &fakeLogsSource{}, tr, spy)
	st := &fakeAutoRollbackStore{
		svc: store.DesiredService{Name: "web", Image: "web:v2", AutoRollbackOnCrashloop: true},
		attempts: []store.DeployAttempt{
			{Image: "web:v2", Status: store.DeployAttemptStatusSucceeded},
			{Image: "web:v1", Status: store.DeployAttemptStatusSucceeded},
		},
	}
	engine.SetAutoRollback(st, &fakeAutoRollbackNudger{})
	tick := func() {
		t.Helper()
		if err := engine.Tick(context.Background()); err != nil {
			t.Fatalf("Tick: %v", err)
		}
	}
	tick()
	tick()
	calls := spy.calls()
	if len(calls) != 1 || !strings.Contains(summaryBody(calls[0]), "App: web worker mail-queue restarted 2 times") {
		t.Fatalf("notifications = %+v, want one naming the worker", calls)
	}
	if len(st.savedServices) != 0 || tr.CountSince("service:web", now.Add(-time.Hour)) != 0 {
		t.Fatalf("worker restarts counted against web: %+v", st.savedServices)
	}
	for range 3 {
		tr.Observe("service:web", "web-abc12345", now)
	}
	tick()
	if len(st.savedServices) != 1 {
		t.Fatalf("saves = %+v, want one rollback once web loops too", st.savedServices)
	}
}
