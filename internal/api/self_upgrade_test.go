package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/selfupgrade"
	"github.com/glincker/levelrail/kit/upgrade"
)

func newSelfUpgradeRouter(t *testing.T, canLaunch bool, notesErr error) (*Router, *http.Cookie, *[][]string) {
	t.Helper()
	setVersion(t, "v1.0.0")
	rt, db := newTestRouter(t)
	rt.dataDir = t.TempDir()
	var launched [][]string
	WithSelfUpgrade(db, func(_ context.Context, args []string) error {
		launched = append(launched, args)
		return nil
	})(rt)
	WithUpgradeHistory(db)(rt)
	rt.selfUpgrade.canLaunch = func() (bool, string) {
		if canLaunch {
			return true, ""
		}
		return false, "not root"
	}
	rt.selfUpgrade.notes = func(context.Context) ([]upgrade.HistoryRelease, error) {
		if notesErr != nil {
			return nil, notesErr
		}
		return []upgrade.HistoryRelease{
			{Tag: "v1.2.0", Body: "<!-- levelrail-upgrade: {\"breaking\":[{\"id\":\"ports\",\"summary\":\"ingress ports move\",\"ack\":true}]} -->"},
			{Tag: "v1.1.0", Body: "## Breaking changes\n- env var renamed\n"},
			{Tag: "v1.0.0", Body: "## Breaking changes\n- ancient\n"},
		}, nil
	}
	return rt, loginTestSession(t, rt, db), &launched
}

func suDo(t *testing.T, rt *Router, cookie *http.Cookie, method, path, body string) (int, []byte) {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, path, body))
	return rec.Code, rec.Body.Bytes()
}

func TestSelfUpgradePlan(t *testing.T) {
	rt, cookie, _ := newSelfUpgradeRouter(t, true, nil)
	code, body := suDo(t, rt, cookie, http.MethodGet, "/api/v1/updates/self-upgrade/plan?target=v1.2.0", "")
	if code != http.StatusOK {
		t.Fatalf("status %d: %s", code, body)
	}
	var plan selfUpgradePlanResource
	if err := json.Unmarshal(body, &plan); err != nil {
		t.Fatal(err)
	}
	if len(plan.Breaking) != 2 || plan.Breaking[0].Version != "v1.1.0" || plan.Breaking[1].ID != "ports" {
		t.Fatalf("breaking = %+v", plan.Breaking)
	}
	if len(plan.Skipped) != 2 || plan.Skipped[0].Version != "v1.1.0" || len(plan.Skipped[1].Breaking) != 1 {
		t.Fatalf("skipped = %+v", plan.Skipped)
	}
	if !plan.CanApply || !strings.Contains(plan.Command, "--ack") {
		t.Fatalf("plan = %+v", plan)
	}

	tests := []struct {
		name   string
		target string
		want   int
	}{
		{"unsafe tag", "..%2Fetc", http.StatusBadRequest},
		{"not newer", "v1.0.0", http.StatusConflict},
		{"unknown release", "v7.7.7", http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, body := suDo(t, rt, cookie, http.MethodGet, "/api/v1/updates/self-upgrade/plan?target="+tt.target, "")
			if code != tt.want {
				t.Fatalf("status %d, want %d: %s", code, tt.want, body)
			}
		})
	}
}

func TestSelfUpgradeStart(t *testing.T) {
	tests := []struct {
		name      string
		canLaunch bool
		notesErr  error
		body      string
		wantCode  int
		wantLaunc int
	}{
		{"missing acknowledgement", true, nil, `{"target":"v1.2.0","ack":["ports"]}`, http.StatusConflict, 0},
		{"all acknowledged", true, nil, `{"target":"v1.2.0","ack":["ports","` + headingID() + `"]}`, http.StatusAccepted, 1},
		{"host cannot launch", false, nil, `{"target":"v1.1.0","ack":["` + headingID() + `"]}`, http.StatusConflict, 0},
		{"notes unavailable refuses", true, errors.New("offline"), `{"target":"v1.2.0"}`, http.StatusBadGateway, 0},
		{"bad json", true, nil, `{`, http.StatusBadRequest, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rt, cookie, launched := newSelfUpgradeRouter(t, tt.canLaunch, tt.notesErr)
			code, body := suDo(t, rt, cookie, http.MethodPost, "/api/v1/updates/self-upgrade", tt.body)
			if code != tt.wantCode {
				t.Fatalf("status %d, want %d: %s", code, tt.wantCode, body)
			}
			if len(*launched) != tt.wantLaunc {
				t.Fatalf("launched %d times, want %d", len(*launched), tt.wantLaunc)
			}
			if tt.wantLaunc == 1 {
				args := strings.Join((*launched)[0], " ")
				if !strings.Contains(args, "--to v1.2.0") || !strings.Contains(args, "--yes") || !strings.Contains(args, "--initiator dashboard:") {
					t.Fatalf("args = %s", args)
				}
			}
		})
	}
}

func headingID() string {
	const summary = "env var renamed"
	for _, b := range selfupgrade.ParseBreaking("v1.1.0", "## Breaking changes\n- "+summary+"\n") {
		return b.ID
	}
	return ""
}

func TestSelfUpgradeAttemptsImportsJournal(t *testing.T) {
	rt, cookie, _ := newSelfUpgradeRouter(t, true, nil)
	j := selfupgrade.NewJournal(rt.dataDir)
	err := j.Save(selfupgrade.Attempt{
		ID: "su-abc", FromVersion: "v1.0.0", ToVersion: "v1.1.0", Outcome: selfupgrade.OutcomeRolledBack,
		FailedStep: selfupgrade.StepHealth, StartedAt: time.Now(), FinishedAt: time.Now(),
		Steps: []selfupgrade.StepRecord{{Name: selfupgrade.StepHealth, Status: selfupgrade.StatusFailed, At: time.Now()}},
	})
	if err != nil {
		t.Fatal(err)
	}
	code, body := suDo(t, rt, cookie, http.MethodGet, "/api/v1/updates/self-upgrade/attempts", "")
	if code != http.StatusOK {
		t.Fatalf("status %d: %s", code, body)
	}
	var out struct {
		Attempts []selfUpgradeAttemptItem `json:"attempts"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Attempts) != 1 || out.Attempts[0].Outcome != selfupgrade.OutcomeRolledBack || len(out.Attempts[0].Steps) != 1 {
		t.Fatalf("attempts = %+v", out.Attempts)
	}
	if left, _ := j.List(); len(left) != 1 {
		t.Fatalf("recent finished journal file should stay for the live log: %d", len(left))
	}
}

// A refusal can only be tried again when its cause can pass by itself, and the retry skips no check.
func TestSelfUpgradeRetryAfterRefusal(t *testing.T) {
	rt, cookie, launched := newSelfUpgradeRouter(t, true, nil)
	j := selfupgrade.NewJournal(rt.dataDir)
	save := func(id, to string, temporary bool) {
		t.Helper()
		if err := j.Save(selfupgrade.Attempt{
			ID: id, FromVersion: "v1.0.0", ToVersion: to, Outcome: selfupgrade.OutcomeRefused,
			FailedStep: selfupgrade.StepSignature, Error: "signature data unreachable", StartedAt: time.Now(), FinishedAt: time.Now(),
			Steps: []selfupgrade.StepRecord{
				{Name: selfupgrade.StepDownload, Status: selfupgrade.StatusOK, At: time.Now(), Warnings: []selfupgrade.Warning{{Check: selfupgrade.CheckRestore, Verdict: selfupgrade.VerdictBad, Detail: "why"}}},
				{Name: selfupgrade.StepSignature, Status: selfupgrade.StatusFailed, At: time.Now(), Check: selfupgrade.CheckAuthentic, Temporary: temporary},
			},
		}); err != nil {
			t.Fatal(err)
		}
	}
	save("su-temp", "v1.1.0", true)
	save("su-bad", "v1.1.0", false)
	save("su-notarget", "", true)
	if err := j.Save(selfupgrade.Attempt{
		ID: "su-slow", FromVersion: "v1.0.0", ToVersion: "v1.1.0", Outcome: selfupgrade.OutcomeFailed,
		FailedStep: selfupgrade.StepMigrationCheck, Error: "the test did not finish", StartedAt: time.Now(), FinishedAt: time.Now(),
		Steps: []selfupgrade.StepRecord{{Name: selfupgrade.StepMigrationCheck, Status: selfupgrade.StatusFailed, At: time.Now(), Temporary: true}},
	}); err != nil {
		t.Fatal(err)
	}
	code, body := suDo(t, rt, cookie, http.MethodGet, "/api/v1/updates/self-upgrade/attempts", "")
	var out struct {
		Attempts []selfUpgradeAttemptItem `json:"attempts"`
	}
	if err := json.Unmarshal(body, &out); err != nil || code != http.StatusOK || len(out.Attempts) != 4 {
		t.Fatalf("status %d err %v: %s", code, err, body)
	}
	for _, a := range out.Attempts {
		if a.ID == "su-slow" {
			if a.Failure == nil || !a.Failure.Retryable || a.Failure.Primary != selfupgrade.FixActionRetry {
				t.Errorf("slow migration test failure = %+v, want Retry", a.Failure)
			}
			continue
		}
		if a.Failure == nil || a.Failure.Retryable != (a.ID == "su-temp") || a.Failure.Check != selfupgrade.CheckAuthentic {
			t.Errorf("%s failure = %+v", a.ID, a.Failure)
		}
		if len(a.Steps) != 2 || len(a.Steps[0].Warnings) != 1 || a.Steps[0].Warnings[0].Check != selfupgrade.CheckRestore {
			t.Errorf("%s steps = %+v, want the warning kept", a.ID, a.Steps)
		}
	}
	for id, want := range map[string]int{"su-temp": http.StatusAccepted, "su-bad": http.StatusConflict, "su-notarget": http.StatusConflict} {
		if code, body := suDo(t, rt, cookie, http.MethodPost, "/api/v1/updates/self-upgrade/attempts/"+id+"/retry", "{}"); code != want {
			t.Errorf("retry %s = %d, want %d: %s", id, code, want, body)
		}
	}
	if len(*launched) != 1 || strings.Contains(strings.Join((*launched)[0], " "), "skip") || strings.Contains(strings.Join((*launched)[0], " "), "--verify") {
		t.Errorf("launched = %v, want one run with every check on", *launched)
	}
}

type fakeContainerUpgrader struct {
	reason   string
	pinned   string
	err      error
	launched [][]string
}

func (f *fakeContainerUpgrader) Supported() (bool, string)    { return f.reason == "", f.reason }
func (f *fakeContainerUpgrader) Disk() selfupgrade.DiskReport { return selfupgrade.DiskReport{} }
func (f *fakeContainerUpgrader) Launch(_ context.Context, args []string) error {
	f.launched = append(f.launched, args)
	return f.err
}
func (f *fakeContainerUpgrader) PinnedImage() string { return f.pinned }
func (f *fakeContainerUpgrader) Install() InstallInfo {
	info := InstallInfo{Kind: InstallContainer, Manager: "compose", ManualCommand: "docker compose pull && docker compose up -d"}
	if f.reason != "" {
		info.Blocker, info.Reason = "no_socket", f.reason
	}
	return info
}

func TestContainerNeverAutoUpgradesWithoutASavedPolicyOrWhenPinned(t *testing.T) {
	rt, cookie, _, _ := newScheduleRouter(t)
	f := &fakeContainerUpgrader{}
	WithContainerSelfUpgrade(f)(rt)
	policy := func() upgradePolicyResource {
		_, body := suDo(t, rt, cookie, http.MethodGet, "/api/v1/updates/auto", "")
		return decodeBody[upgradePolicyResource](t, body)
	}
	if got := policy(); got.Mode != "off" || got.DefaultApplied || got.Notice != nil {
		t.Fatalf("unsaved container policy = %+v", got)
	}
	if rt.UpgradeScheduler().Defaults.Mode != "" {
		t.Fatal("the scheduler still has a default policy")
	}
	if code, body := suDo(t, rt, cookie, http.MethodPut, "/api/v1/updates/auto", `{"mode":"any","window_cron":"0 3 * * *","window_duration_minutes":120,"timezone":"UTC"}`); code != http.StatusOK {
		t.Fatalf("save policy: %d %s", code, body)
	}
	if got := policy(); got.Status.State == autoStateBlocked {
		t.Fatalf("a saved policy on a moving tag is held: %+v", got.Status)
	}
	f.pinned = "ghcr.io/acme/rail:1.0.0"
	if got := policy(); got.Status.State != autoStateBlocked || !strings.Contains(got.Status.Reason, f.pinned) {
		t.Fatalf("pinned status = %+v", got.Status)
	}
	plan, err := (upgradeHost{rt: rt}).Plan(context.Background(), "v1.1.0")
	if err != nil || !plan.CanApply || plan.AutoHold == "" {
		t.Fatalf("a pinned install stays upgradable by hand only: %+v, %v", plan, err)
	}
}

func TestSelfUpgradeInContainer(t *testing.T) {
	const start = "/api/v1/updates/self-upgrade"
	for name, tt := range map[string]struct {
		reason, body string
		err          error
		wantCode     int
		wantLaunch   int
	}{
		"launches by tag":      {"", `{"target":"v1.1.0","ack":["` + headingID() + `"]}`, nil, http.StatusAccepted, 1},
		"never takes an image": {"", `{"target":"evil.example/x:v1.1.0"}`, nil, http.StatusBadRequest, 0},
		"unsupported says why": {"this server runs under Kubernetes", `{"target":"v1.1.0","ack":["` + headingID() + `"]}`, nil, http.StatusConflict, 0},
		"another one is open":  {"", `{"target":"v1.1.0","ack":["` + headingID() + `"]}`, selfupgrade.ErrBusy, http.StatusConflict, 1},
	} {
		t.Run(name, func(t *testing.T) {
			rt, cookie, host := newSelfUpgradeRouter(t, true, nil)
			f := &fakeContainerUpgrader{reason: tt.reason, err: tt.err}
			WithContainerSelfUpgrade(f)(rt)
			code, body := suDo(t, rt, cookie, http.MethodPost, start, tt.body)
			if code != tt.wantCode || len(f.launched) != tt.wantLaunch || len(*host) != 0 {
				t.Fatalf("status %d (want %d), launched %d, host launches %d: %s", code, tt.wantCode, len(f.launched), len(*host), body)
			}
			if !strings.Contains(string(body), tt.reason) {
				t.Errorf("reason missing: %s", body)
			}
			_, body = suDo(t, rt, cookie, http.MethodGet, start+"/plan?target=v1.1.0", "")
			var plan selfUpgradePlanResource
			if err := json.Unmarshal(body, &plan); err != nil {
				t.Fatal(err)
			}
			// A blocked container cannot run the one-click command, so it gets the manual recreate.
			want := "levelrail-cli upgrade --apply --version v1.1.0"
			if tt.reason != "" {
				want = f.Install().ManualCommand
			}
			if plan.CanApply != (tt.reason == "") || want == "" || !strings.HasPrefix(plan.Command, want) || strings.Contains(string(body), "systemctl") {
				t.Errorf("plan = %s", body)
			}
		})
	}
}
