package alerting

import (
	"context"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/secretmask"
)

func TestDeployFailureCarriesLinkAndMaskedReason(t *testing.T) {
	const maskedValue = "deploy-link-secret-value"
	secretmask.Add(maskedValue)
	for _, tc := range []struct{ name, base, link string }{
		{"configured", "https://dash.example.test/", "https://dash.example.test/apps/web/deploys/dep_1/logs"},
		{"unset", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var seen DeployOutcome
			d := NewDeployDispatcher(newTestDB(t), nil, nil, nil, nil).
				WithDashboardURL(func(context.Context) string { return tc.base })
			d.ObserveOutcomes(func(_ context.Context, ev DeployOutcome) { seen = ev })
			d.Dispatch(t.Context(), "service:web", DeployOutcome{AppName: "web", AttemptID: "dep_1", Error: "bad token " + maskedValue})

			if seen.DashboardURL != tc.link {
				t.Fatalf("link = %q, want %q", seen.DashboardURL, tc.link)
			}
			text := summaryDeployText(seen)
			if strings.Contains(text, maskedValue) || !strings.Contains(text, "web") || strings.Contains(text, "Open the deploy:") != (tc.link != "") {
				t.Fatalf("text = %q", text)
			}
		})
	}
}
