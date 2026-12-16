package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/store"
)

type fakeChannelStore struct{ channels []alerting.NotificationChannel }

func (f fakeChannelStore) ListNotificationChannels(context.Context) ([]alerting.NotificationChannel, error) {
	return f.channels, nil
}

func (fakeChannelStore) RecordNotificationDelivery(context.Context, alerting.NotificationDelivery) error {
	return nil
}

type fakeChannelSender struct {
	sent []string
	err  error
}

func (f *fakeChannelSender) SendSystemNotice(_ context.Context, c alerting.NotificationChannel, _ string) error {
	f.sent = append(f.sent, c.ID)
	return f.err
}

type fakeTeams map[string]string

func (f fakeTeams) TeamOfProject(_ context.Context, id string) (string, error) {
	if team, ok := f[id]; ok {
		return team, nil
	}
	return "", store.ErrProjectNotFound
}

func TestScopedPipelineNotifyChannelAuthz(t *testing.T) {
	t.Parallel()
	channels := fakeChannelStore{channels: []alerting.NotificationChannel{
		{ID: "chn_own", Name: "ops", ProjectID: "p1", Enabled: true},
		{ID: "chn_sibling", Name: "sibling", ProjectID: "p2", Enabled: true},
		{ID: "chn_other", Name: "theirs", ProjectID: "p3", Enabled: true},
		{ID: "chn_global", Name: "global", Enabled: true},
		{ID: "chn_root", Name: "root", ProjectID: "p1", Enabled: true, NotifyDeviceLogin: true},
	}}
	teams := fakeTeams{"p1": "team_a", "p2": "team_a", "p3": "team_b"}
	own, instance := store.ProjectPipelineOwner("p1"), store.InstancePipelineOwner()
	for _, tc := range []struct {
		owner, ref string
		want       bool
	}{
		{own, "ops", true}, {own, "chn_own", true}, {own, "sibling", true},
		{own, "theirs", false}, {own, "chn_other", false}, {own, "global", false}, {own, "root", false}, {own, "missing", false},
		{store.ProjectPipelineOwner("gone"), "ops", false}, {"web", "ops", false}, {"@unknown", "ops", false},
		{instance, "theirs", true}, {instance, "global", true}, {instance, "root", true},
	} {
		sender := &fakeChannelSender{}
		p := pipelineChannels{store: channels, sender: sender, teams: teams, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
		err := p.send(context.Background(), tc.owner, tc.ref, false, "nightly failed")
		if (err == nil) != tc.want || (len(sender.sent) == 1) != tc.want {
			t.Errorf("owner %s channel %s: err=%v sent=%v, want allowed=%v", tc.owner, tc.ref, err, sender.sent, tc.want)
		}
	}
}

func TestScopedPipelineNotifyHidesSendError(t *testing.T) {
	t.Parallel()
	p := pipelineChannels{
		store:  fakeChannelStore{channels: []alerting.NotificationChannel{{ID: "chn_1", Name: "ops", Enabled: true}}},
		sender: &fakeChannelSender{err: errors.New("post https://hooks.example.com/sensitive-part: refused")},
		teams:  fakeTeams{},
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	err := p.send(context.Background(), store.InstancePipelineOwner(), "ops", false, "x")
	if err == nil || strings.Contains(err.Error(), "sensitive-part") {
		t.Fatalf("err = %v, want a failure without the destination", err)
	}
}
