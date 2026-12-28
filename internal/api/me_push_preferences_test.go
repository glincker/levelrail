package api

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/alerting"
)

type pushPrefStore struct {
	PushRecipientStore
	value string
}

func (s pushPrefStore) GetUserPreference(context.Context, string, string) (string, bool, error) {
	return s.value, s.value != "", nil
}

func TestPushPreferencesMute(t *testing.T) {
	p := NewPushRecipients(pushPrefStore{value: `{"muted_projects":["p1"],"min_severity":"critical"}`})
	for _, tt := range []struct {
		name     string
		audience alerting.PushAudience
		want     bool
	}{
		{"below minimum", alerting.PushAudience{Severity: alerting.SeverityWarning}, false},
		{"at minimum", alerting.PushAudience{Severity: alerting.SeverityCritical}, true},
		{"no severity", alerting.PushAudience{}, true},
		{"muted project", alerting.PushAudience{ProjectID: "p1"}, false},
		{"approval is never muted", alerting.PushAudience{ProjectID: "p1", DeployOnly: true}, true},
		{"addressed to one user", alerting.PushAudience{ProjectID: "p1", UserID: "u"}, true},
	} {
		if got := p.wanted(context.Background(), "u", tt.audience); got != tt.want {
			t.Errorf("%s: wanted = %v", tt.name, got)
		}
	}
}

func TestParsePushPreferencesRejectsUnknownEvent(t *testing.T) {
	if _, err := parsePushPreferences([]byte(`{"muted_events":["approval"]}`)); err == nil {
		t.Fatal("unknown event accepted")
	}
}
