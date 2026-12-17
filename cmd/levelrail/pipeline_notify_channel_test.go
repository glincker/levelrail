package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/store"
)

type fakeChannelStore struct {
	channels []alerting.NotificationChannel
	records  *[]alerting.NotificationDelivery
}

func (f fakeChannelStore) ListNotificationChannels(context.Context) ([]alerting.NotificationChannel, error) {
	return f.channels, nil
}

func (f fakeChannelStore) RecordNotificationDelivery(_ context.Context, d alerting.NotificationDelivery) error {
	if f.records != nil {
		*f.records = append(*f.records, d)
	}
	return nil
}

func (f fakeChannelStore) CountDeliveriesByTrigger(_ context.Context, trigger string) (int, error) {
	n := 0
	if f.records != nil {
		for _, d := range *f.records {
			if d.Trigger == trigger {
				n++
			}
		}
	}
	return n, nil
}

type fakeChannelSender struct {
	sent []string
	err  error
}

func (f *fakeChannelSender) SendUntrustedNotice(_ context.Context, c alerting.NotificationChannel, _ string) error {
	f.sent = append(f.sent, c.ID)
	return f.err
}

func testChannels(s pipelineChannelStore, sender pipelineChannelSender) pipelineChannels {
	return pipelineChannels{store: s, sender: sender, maxPerRun: 2, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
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
	own, instance := store.ProjectPipelineOwner("p1"), store.InstancePipelineOwner()
	for _, tc := range []struct {
		owner, ref string
		want       bool
	}{
		{own, "ops", true}, {own, "chn_own", true}, {own, "sibling", false}, {own, "chn_sibling", false},
		{own, "theirs", false}, {own, "chn_other", false}, {own, "global", false}, {own, "root", false}, {own, "missing", false},
		{store.ProjectPipelineOwner(""), "global", false}, {"web", "ops", false}, {"@unknown", "ops", false},
		{instance, "theirs", true}, {instance, "global", true}, {instance, "root", true},
	} {
		sender := &fakeChannelSender{}
		p := testChannels(channels, sender)
		err := p.send(context.Background(), tc.owner, tc.ref, false, "nightly failed")
		if (err == nil) != tc.want || (len(sender.sent) == 1) != tc.want {
			t.Errorf("owner %s channel %s: err=%v sent=%v, want allowed=%v", tc.owner, tc.ref, err, sender.sent, tc.want)
		}
	}
}

func TestScopedPipelineNotifyHidesSendError(t *testing.T) {
	t.Parallel()
	p := testChannels(
		fakeChannelStore{channels: []alerting.NotificationChannel{{ID: "chn_1", Name: "ops", Enabled: true}}},
		&fakeChannelSender{err: errors.New("post https://hooks.example.com/sensitive-part: refused")},
	)
	err := p.send(context.Background(), store.InstancePipelineOwner(), "ops", false, "x")
	if err == nil || strings.Contains(err.Error(), "sensitive-part") {
		t.Fatalf("err = %v, want a failure without the destination", err)
	}
}

func TestScopedPipelineNotifyCapPerRun(t *testing.T) {
	t.Parallel()
	var records []alerting.NotificationDelivery
	p := testChannels(fakeChannelStore{channels: []alerting.NotificationChannel{{ID: "chn_1", Name: "ops", Enabled: true}}, records: &records}, &fakeChannelSender{})
	owner := store.InstancePipelineOwner()
	send := func(run string) error {
		return p.send(pipeline.WithRunID(context.Background(), run), owner, "ops", false, "x")
	}
	if send("r1") != nil || send("r1") != nil || send("r1") == nil || send("r2") != nil { //nolint:staticcheck // each send has side effects: the third r1 send is the one over the cap
		t.Fatalf("cap not applied per run: %+v", records)
	}
	if want := "pipeline owner=@instance run=r1"; records[0].Trigger != want {
		t.Errorf("trigger = %q, want %q", records[0].Trigger, want)
	}
}
