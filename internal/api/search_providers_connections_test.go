package api

import (
	"context"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/search"
	"github.com/glincker/levelrail/internal/store"
)

func TestSearchConnectionHitsNeedTheListAbility(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	cases := []struct {
		name      string
		abilities []string
		prefix    string
		resource  string
		ability   string
		want      bool
	}{
		{"reader sees a channel", []string{AbilityRead}, searchPrefixConnection, "channel:1", AbilityRead, true},
		{"reader without sensitive read misses git", []string{AbilityRead}, searchPrefixConnection, "git-connection:1", AbilityReadSensitive, false},
		{"sensitive reader sees git", []string{AbilityReadSensitive}, searchPrefixConnection, "git-connection:1", AbilityReadSensitive, true},
		{"no abilities", nil, searchPrefixConnection, "model:llm", AbilityRead, false},
		{"reader sees an unbound bucket", []string{AbilityRead}, searchPrefixBucket, searchNoOwner, AbilityRead, true},
		{"no abilities, no bucket", nil, searchPrefixBucket, searchNoOwner, AbilityRead, false},
	}
	for _, c := range cases {
		a := &searchAuthorizer{rt: rt, r: authedRequest(t, cookie, "GET", "/api/v1/search", ""), abilities: c.abilities,
			caller: &refCaller{principalType: store.PrincipalTypeUser, principalID: "u1"}}
		if got := a.Allowed(c.prefix, c.resource, c.ability); got != c.want {
			t.Errorf("%s: allowed=%v want %v", c.name, got, c.want)
		}
	}
}

type searchChannelStore struct {
	NotificationChannels
	list []alerting.NotificationChannel
}

func (s searchChannelStore) ListNotificationChannels(context.Context) ([]alerting.NotificationChannel, error) {
	return s.list, nil
}

func TestSearchConnectionDocsCarryNoSecrets(t *testing.T) {
	rt, _ := newTestRouter(t)
	ctx := context.Background()
	rt.notificationChannels = searchChannelStore{list: []alerting.NotificationChannel{{
		ID: "ch1", Name: "ops alerts", Kind: alerting.NotifyKind("webhook"),
		NotifyURL: "https://hooks.example.com/s3cret", InteractiveSecret: "s3cret", Enabled: true,
	}}}
	var found bool
	for _, p := range rt.connectionSearchProviders() {
		docs, err := p.Docs(ctx)
		if err != nil {
			t.Fatalf("%s: %v", p.Kind(), err)
		}
		for _, d := range docs {
			if err := d.Validate(); err != nil {
				t.Error(err)
			}
			all := d.Title + " " + d.Body + " " + d.Href + " " + d.Name
			if strings.Contains(all, "s3cret") || strings.Contains(all, "example.com") {
				t.Errorf("doc %s leaks a URL or secret: %q", d.Ref, all)
			}
			found = found || d.Kind == search.KindChannel
		}
	}
	if !found {
		t.Fatal("channel was not indexed")
	}
}
