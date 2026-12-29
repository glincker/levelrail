package alerting

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

type fakeDeployFacts struct {
	attempts []store.DeployAttempt
	domains  []string
}

func (f fakeDeployFacts) ListDeployAttempts(context.Context, string) ([]store.DeployAttempt, error) {
	return f.attempts, nil
}

func (f fakeDeployFacts) GetDesiredService(context.Context, string) (*store.DesiredService, error) {
	return &store.DesiredService{Domains: f.domains}, nil
}

func TestDispatchFillsDeployFacts(t *testing.T) {
	var text string
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		var body slackPayload
		_ = json.NewDecoder(r.Body).Decode(&body)
		text = body.Text
	}))
	defer srv.Close()
	db := newTestDeployNotifyDB(t)
	if err := db.SaveDeployTarget(t.Context(), DeployTarget{ID: "dnt_1", ResourceID: "service:web", NotifyURL: srv.URL, NotifyKind: NotifySlack, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	facts := fakeDeployFacts{
		domains: []string{"web.example.test"},
		attempts: []store.DeployAttempt{
			{ID: "dep_3", Status: store.DeployAttemptStatusSucceeded, CommitSHA: "abcdef0123456789", Author: "Ana <ana@example.test>"},
			{ID: "dep_2", Status: store.DeployAttemptStatusFailed},
			{ID: "dep_1", Status: store.DeployAttemptStatusSucceeded},
		},
	}
	d := NewDeployDispatcher(db, srv.Client(), nil, nil, nil).WithDeployFacts(facts).
		WithDashboardURL(func(context.Context) string { return "https://dash.example.test" })

	d.Dispatch(t.Context(), "service:web", DeployOutcome{AppName: "web", Image: "web:1", Succeeded: true, AttemptID: "dep_3"})
	for _, want := range []string{"(recovered)", "Commit: abcdef0 by Ana", "App: https://web.example.test", "Open the deploy: https://dash.example.test/apps/web/deploys/dep_3/logs"} {
		if !strings.Contains(text, want) {
			t.Errorf("text %q lacks %q", text, want)
		}
	}

	d.Dispatch(t.Context(), "service:web", DeployOutcome{AppName: "web", Image: "web:1", Succeeded: true, AttemptID: "dep_1"})
	if strings.Contains(text, "recovered") {
		t.Errorf("first success must not say recovered: %q", text)
	}
}

func TestDeployFactsAddNothingWhenUnknown(t *testing.T) {
	d := NewDeployDispatcher(newTestDB(t), nil, nil, nil, nil).WithDeployFacts(fakeDeployFacts{})
	var seen DeployOutcome
	d.ObserveOutcomes(func(_ context.Context, ev DeployOutcome) { seen = ev })
	d.Dispatch(t.Context(), "service:web", DeployOutcome{AppName: "web", Image: "web:1", Succeeded: true})
	if got := summaryDeployText(seen); got != "[DEPLOY SUCCEEDED] web -> web:1" {
		t.Fatalf("text = %q", got)
	}
}

func TestDeployTemplateURL(t *testing.T) {
	ev := DeployOutcome{AppName: "web", Commit: "abc1234", DashboardURL: "https://dash.example.test/x"}
	if got := RenderMessageTemplate("{{commit}} {{url}}", deployTemplateVars(ev)); got != "abc1234 https://dash.example.test/x" {
		t.Fatalf("render = %q", got)
	}
}
