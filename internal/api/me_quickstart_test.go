package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func decodeQuickstart(t *testing.T, body string) meQuickstartResource {
	t.Helper()
	var out meQuickstartResource
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatalf("decode %q: %v", body, err)
	}
	return out
}

func TestMeQuickstart_DerivedStepsAndChoices(t *testing.T) {
	h := newCodeHarness(t, false)
	own := h.userSession()
	ctx := context.Background()

	rec := h.send(http.MethodGet, "/api/v1/me/quickstart", "", "", own)
	if rec.Code != http.StatusOK {
		t.Fatalf("get = %d %s", rec.Code, rec.Body.String())
	}
	got := decodeQuickstart(t, rec.Body.String())
	if got.NextStep == nil || *got.NextStep != quickstartConnect || got.Done != 0 || got.Total != 3 || len(got.Steps) != 4 || got.FirstDeploySeconds != nil {
		t.Fatalf("empty state = %+v", got)
	}

	if err := h.db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "levelrail/web:1", Port: 3000, Domains: []string{"web.example.com"}}); err != nil {
		t.Fatal(err)
	}
	fin := h.user.CreatedAt.Add(90 * time.Second)
	if err := h.db.SaveDeployAttempt(ctx, store.DeployAttempt{
		ID: "dep_ok", ServiceName: "web", Image: "levelrail/web:1", Source: store.DeployAttemptSourceImage,
		Status: store.DeployAttemptStatusRunning, StartedAt: fin.Add(-time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	if err := h.db.FinishDeployAttempt(ctx, "dep_ok", store.DeployAttemptStatusSucceeded, fin, ""); err != nil {
		t.Fatal(err)
	}
	got = decodeQuickstart(t, h.send(http.MethodGet, "/api/v1/me/quickstart", "", "", own).Body.String())
	if got.NextStep != nil || got.Done != 3 || got.Steps[2].Href != "/apps/web" || !got.Steps[2].Done {
		t.Fatalf("after deploy = %+v", got)
	}
	if got.FirstDeploySeconds == nil || *got.FirstDeploySeconds < 85 || *got.FirstDeploySeconds > 95 {
		t.Fatalf("first_deploy_seconds = %v", got.FirstDeploySeconds)
	}

	post := func(path, body string) meQuickstartResource {
		rec := h.send(http.MethodPost, "/api/v1/me/quickstart/"+path, body, "", own)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s = %d %s", path, rec.Code, rec.Body.String())
		}
		return decodeQuickstart(t, rec.Body.String())
	}
	if got = post("skip", `{"step":"connect_hub"}`); !got.Steps[3].Skipped {
		t.Fatalf("skip = %+v", got.Steps)
	}
	if got = post("unskip", `{"step":"connect_hub"}`); got.Steps[3].Skipped {
		t.Fatalf("unskip = %+v", got.Steps)
	}
	post("skip", `{"step":"connect_hub"}`)
	if got = post("dismiss", `{}`); !got.Dismissed {
		t.Fatalf("dismiss = %+v", got)
	}
	if got = post("reset", `{}`); got.Dismissed || got.Steps[3].Skipped {
		t.Fatalf("reset = %+v", got)
	}
	rec = h.send(http.MethodPost, "/api/v1/me/quickstart/skip", `{"step":"bogus"}`, "", own)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "unknown_step") {
		t.Fatalf("unknown step = %d %s", rec.Code, rec.Body.String())
	}
}
