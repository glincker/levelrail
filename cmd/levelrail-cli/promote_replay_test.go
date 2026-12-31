package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestRun_PromoteReplayFollowsEarlierDeploy(t *testing.T) {
	old := waitPollInterval
	waitPollInterval = 5 * time.Millisecond
	defer func() { waitPollInterval = old }()

	const row = `{"source_app":"api","target_app":"web","to_image":"levelrail/web:new","status":"promoted","app":"web","result":"restored"}`
	commands := map[string][]string{
		"apps":         {"apps", "promote", "api", "--to", "env_b"},
		"environments": {"environments", "promote", "proj", "--from", "env_a", "--to", "env_b"},
		"undo":         {"environments", "undo-promotion", "env_b", "p1"},
	}
	// The first request ran in an earlier process, an hour ago by the server's clock.
	promotedAt := time.Now().Add(-time.Hour).UTC()
	ours, older := promotedAt.Add(-time.Second), promotedAt.Add(-24*time.Hour)
	attempt := func(id, image, outcome string, at time.Time) string {
		return fmt.Sprintf(`{"id":%q,"status":"succeeded","outcome":%q,"image":%q,"started_at":%q}`, id, outcome, image, at.Format(time.RFC3339Nano))
	}
	const image = "levelrail/web:new"
	history := `{"items":[{"id":"p2","at":"` + promotedAt.Format(time.RFC3339Nano) + `","apps":[{"app":"web","to_image":"` + image + `"}]}]}`
	cases := []struct {
		name     string
		replayed bool
		history  string
		attempts string
		want     int
		wantErr  string
	}{
		{"replayed healthy", true, history, attempt("d1", image, "healthy", ours), exitOK, ""},
		{"replayed failed", true, history, attempt("d1", image, "failed", ours), exitDeployFailed, ""},
		{"replayed skips an older run of the same image", true, history, attempt("d0", image, "healthy", older), exitDeployTimeout, "timed out looking"},
		{"replayed without history skips an older run", true, `[]`, attempt("d0", image, "healthy", ours), exitDeployTimeout, "timed out looking"},
		{"replayed without history takes a fresh run", true, `[]`, attempt("d1", image, "healthy", time.Now()), exitOK, ""},
		{"replayed then superseded", true, history, attempt("d2", "levelrail/web:newer", "healthy", promotedAt.Add(time.Minute)) + "," + attempt("d1", image, "healthy", ours), exitDeployFailed, "superseded"},
		{"not replayed ignores prior attempt", false, history, attempt("d1", image, "healthy", ours), exitDeployTimeout, ""},
	}
	for _, tc := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.Method == http.MethodPost && tc.replayed {
				w.Header().Set("Idempotent-Replayed", "true")
			}
			switch {
			case strings.HasSuffix(r.URL.Path, "/promote/preview"):
				_, _ = w.Write([]byte(`{"target_app":"web"}`))
			case strings.HasSuffix(r.URL.Path, "/promote-preview"):
				_, _ = w.Write([]byte(`{"apps":[` + row + `]}`))
			case strings.HasSuffix(r.URL.Path, "/apps/api/promote"):
				_, _ = w.Write([]byte(`{"name":"web","image":"levelrail/web:new","port":3000}`))
			case r.Method == http.MethodPost:
				_, _ = w.Write([]byte(`{"apps":[` + row + `]}`))
			case strings.HasSuffix(r.URL.Path, "/environments/env_b/promotions"):
				_, _ = w.Write([]byte(tc.history))
			case strings.HasSuffix(r.URL.Path, "/deploy-attempts"):
				_, _ = w.Write([]byte(`[` + tc.attempts + `]`))
			default:
				_, _ = w.Write([]byte(`[]`))
			}
		}))
		for verb, args := range commands {
			t.Run(tc.name+" "+verb, func(t *testing.T) {
				var stdout, stderr bytes.Buffer
				full := append(append([]string{}, args...), "--wait", "--timeout", "500ms", "--api-url", srv.URL, "--json")
				got := run("levelrail-cli-test", full, &stdout, &stderr, envMap())
				if got != tc.want {
					t.Fatalf("exit = %d, want %d (stdout=%q stderr=%q)", got, tc.want, stdout.String(), stderr.String())
				}
				if !strings.Contains(stderr.String(), tc.wantErr) {
					t.Errorf("stderr = %q, want %q", stderr.String(), tc.wantErr)
				}
				if noted := strings.Contains(stderr.String(), replayedPromotionNotice); noted != tc.replayed {
					t.Errorf("replay notice = %v, want %v (stderr=%q)", noted, tc.replayed, stderr.String())
				}
			})
		}
		srv.Close()
	}
}

type attemptsByApp map[string][]deployAttemptResource

func (f attemptsByApp) ListDeployAttemptsPage(_ context.Context, name string, _ apiclient.DeployAttemptFilter) ([]deployAttemptResource, string, error) {
	return f[name], "", nil
}

func (f attemptsByApp) GetDeploy(_ context.Context, name, id string) (deployAttemptResource, error) {
	for _, a := range f[name] {
		if a.ID == id {
			return a, nil
		}
	}
	return deployAttemptResource{}, fmt.Errorf("no attempt %q", id)
}

func (f attemptsByApp) GetDeployStatus(context.Context, string) ([]conditionResource, error) {
	return nil, nil
}

func TestPromotionWaitSharesDeadline(t *testing.T) {
	old := waitPollInterval
	waitPollInterval = 5 * time.Millisecond
	defer func() { waitPollInterval = old }()

	now := time.Now()
	run := func(image, status string, at time.Time) deployAttemptResource {
		return deployAttemptResource{ID: image, Image: image, Status: status, Outcome: "healthy", StartedAt: at}
	}
	healthy := []deployAttemptResource{run("b:1", "succeeded", now)}
	cases := []struct {
		name    string
		first   []deployAttemptResource
		want    int
		wantErr string
	}{
		{"superseded and its own attempt is missing", []deployAttemptResource{run("a:2", "running", now.Add(time.Minute))}, exitDeployFailed, `"a" was superseded`},
		{"never found", nil, exitDeployTimeout, `earlier promotion of "a"`},
		{"newer refused deploy replaced nothing", []deployAttemptResource{run("a:2", "refused", now.Add(time.Minute)), run("a:1", "succeeded", now)}, exitOK, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			w := promotionWait{
				client: attemptsByApp{"a": tc.first, "b": healthy}, replay: &replayedPromotion{sentAt: now},
				deadline: time.Now().Add(time.Second), what: "promotion", stdout: &stdout, stderr: &stderr,
			}
			if got := w.all([]promotionTarget{{"a", "a:1"}, {"b", "b:1"}}, nil); got != tc.want {
				t.Errorf("exit = %d, want %d (stderr=%q)", got, tc.want, stderr.String())
			}
			if !strings.Contains(stderr.String(), tc.wantErr) || !strings.Contains(stderr.String(), `promotion of "b": `) {
				t.Errorf("stderr = %q, want %q and app b followed", stderr.String(), tc.wantErr)
			}
		})
	}
}
