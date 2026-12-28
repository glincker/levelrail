package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// pipelineNotifyMaxRunes bounds the author's message before any escaping.
const pipelineNotifyMaxRunes = 1000

var errChannelCheck = errors.New("could not check channel access")

type pipelineChannelStore interface {
	ListNotificationChannels(ctx context.Context) ([]alerting.NotificationChannel, error)
	RecordNotificationDelivery(ctx context.Context, d alerting.NotificationDelivery) error
	CountDeliveriesByTrigger(ctx context.Context, trigger string) (int, error)
}

type pipelineChannelSender interface {
	SendUntrustedNotice(ctx context.Context, c alerting.NotificationChannel, text string) error
}

// pipelineChannels sends a notify step's message to a channel its pipeline may use.
type pipelineChannels struct {
	store     pipelineChannelStore
	sender    pipelineChannelSender
	maxPerRun int
	logger    *slog.Logger
}

// notifyInFlight counts sends not yet recorded, so parallel jobs cannot pass the cap together.
var notifyInFlight = struct {
	sync.Mutex
	n map[string]int
}{n: map[string]int{}}

func (a *pipelineActions) NotifyChannel(ctx context.Context, owner, channel string, succeeded bool, message string) error {
	// ref: f79045b65aac
	if a.notifier == nil || a.notifier.Store() == nil {
		return errors.New("notifications are not configured on this control plane")
	}
	p := pipelineChannels{store: a.notifier.Store(), sender: a.notifier, maxPerRun: a.settings.Int(ctx, runtimesettings.KeyPipelineNotifyMaxPerRun), logger: a.logger}
	return p.send(ctx, owner, channel, succeeded, message)
}

// mayUseChannel is the authorization rule, checked on every send. Unknown owners fail closed.
func mayUseChannel(owner string, c alerting.NotificationChannel) bool {
	if owner == store.InstancePipelineOwner() {
		return true
	}
	scope, projectID := store.ParsePipelineOwner(owner)
	// Channels carrying approval buttons or login notices are set up by root only.
	if scope != store.PipelineScopeProject || c.InteractiveApprovals || c.NotifyDeviceLogin || c.NotifyDeviceLoginExpired {
		return false
	}
	return projectID != "" && c.ProjectID == projectID
}

// resolve finds the channel by id, else by name, among those the owner may use. A refused
// channel and a missing one give the same error, so neither reveals what exists.
func (p pipelineChannels) resolve(ctx context.Context, owner, ref string) (alerting.NotificationChannel, error) {
	var none alerting.NotificationChannel
	all, err := p.store.ListNotificationChannels(ctx)
	if err != nil {
		p.logger.Error("pipeline: list notification channels failed", slog.String("owner", owner), slog.String("error", err.Error()))
		return none, errChannelCheck
	}
	var byID, byName []alerting.NotificationChannel
	for _, c := range all {
		switch ref {
		case c.ID:
			byID = append(byID, c)
		case c.Name:
			byName = append(byName, c)
		}
	}
	if len(byID) > 0 {
		byName = byID
	}
	var allowed []alerting.NotificationChannel
	for _, c := range byName {
		if mayUseChannel(owner, c) {
			allowed = append(allowed, c)
		}
	}
	switch {
	case len(allowed) == 0:
		return none, fmt.Errorf("channel %q is not available to this pipeline", ref)
	case len(allowed) > 1:
		return none, fmt.Errorf("several channels are named %q: use the channel id", ref)
	case !allowed[0].Enabled:
		return none, fmt.Errorf("channel %q is disabled", ref)
	}
	return allowed[0], nil
}

// reserve takes one of the run's sends; the returned func gives the reservation back once recorded.
func (p pipelineChannels) reserve(ctx context.Context, trigger string) (func(), error) {
	notifyInFlight.Lock()
	defer notifyInFlight.Unlock()
	sent, err := p.store.CountDeliveriesByTrigger(ctx, trigger)
	if err != nil {
		p.logger.Error("pipeline: count notify sends failed", slog.String("trigger", trigger), slog.String("error", err.Error()))
		return nil, errChannelCheck
	}
	if sent+notifyInFlight.n[trigger] >= p.maxPerRun {
		return nil, fmt.Errorf("this run reached its limit of %d notifications", p.maxPerRun)
	}
	notifyInFlight.n[trigger]++
	return func() {
		notifyInFlight.Lock()
		defer notifyInFlight.Unlock()
		if notifyInFlight.n[trigger]--; notifyInFlight.n[trigger] <= 0 {
			delete(notifyInFlight.n, trigger)
		}
	}, nil
}

func (p pipelineChannels) send(ctx context.Context, owner, ref string, succeeded bool, message string) error {
	c, err := p.resolve(ctx, owner, ref)
	if err != nil {
		return err
	}
	// The delivery history has no owner or run column, so the trigger carries both.
	trigger := fmt.Sprintf("pipeline owner=%s run=%s", owner, pipeline.RunIDFrom(ctx))
	release, err := p.reserve(ctx, trigger)
	if err != nil {
		return err
	}
	defer release()
	status := "failed"
	if succeeded {
		status = "succeeded"
	}
	if r := []rune(message); len(r) > pipelineNotifyMaxRunes {
		message = string(r[:pipelineNotifyMaxRunes])
	}
	ctx = alerting.WithPushCategory(alerting.WithPushAudience(ctx, alerting.PushAudience{ProjectID: c.ProjectID}), alerting.PushCategoryPipeline)
	sendErr := p.sender.SendUntrustedNotice(ctx, c, fmt.Sprintf("Pipeline %s: %s", status, message))
	p.record(ctx, c.ID, trigger, sendErr == nil)
	if sendErr != nil {
		// The send error can quote the webhook URL, so it never reaches logs or the step.
		return fmt.Errorf("sending to channel %q failed", ref)
	}
	return nil
}

func (p pipelineChannels) record(ctx context.Context, channelID, trigger string, ok bool) {
	id, err := alerting.NewNotificationDeliveryID()
	if err == nil {
		d := alerting.NotificationDelivery{ID: id, ChannelID: channelID, Trigger: trigger, Success: ok}
		if !ok {
			d.Error = "delivery failed"
		}
		err = p.store.RecordNotificationDelivery(context.WithoutCancel(ctx), d)
	}
	if err != nil {
		p.logger.Warn("pipeline: record notification delivery failed", slog.String("channel_id", channelID), slog.String("error", err.Error()))
	}
}
