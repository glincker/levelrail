package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/store"
)

type pipelineChannelStore interface {
	ListNotificationChannels(ctx context.Context) ([]alerting.NotificationChannel, error)
	RecordNotificationDelivery(ctx context.Context, d alerting.NotificationDelivery) error
}

type pipelineChannelSender interface {
	SendSystemNotice(ctx context.Context, c alerting.NotificationChannel, text string) error
}

type projectTeamLookup interface {
	TeamOfProject(ctx context.Context, projectID string) (string, error)
}

// pipelineChannels sends a notify step's message to a channel its pipeline may use.
type pipelineChannels struct {
	store  pipelineChannelStore
	sender pipelineChannelSender
	teams  projectTeamLookup
	logger *slog.Logger
}

func (a *pipelineActions) NotifyChannel(ctx context.Context, owner, channel string, succeeded bool, message string) error {
	// ref: f79045b65aac
	if a.notifier == nil || a.notifier.Store() == nil {
		return errors.New("notifications are not configured on this control plane")
	}
	p := pipelineChannels{store: a.notifier.Store(), sender: a.notifier, teams: a.db, logger: a.logger}
	return p.send(ctx, owner, channel, succeeded, message)
}

// mayUse is the authorization rule, checked on every send. Unknown owners and lookups fail closed.
func (p pipelineChannels) mayUse(ctx context.Context, owner string, c alerting.NotificationChannel) (bool, error) {
	if owner == store.InstancePipelineOwner() {
		return true, nil
	}
	scope, projectID := store.ParsePipelineOwner(owner)
	// Channels carrying approval buttons or login notices are set up by root only.
	if scope != store.PipelineScopeProject || c.InteractiveApprovals || c.NotifyDeviceLogin || c.NotifyDeviceLoginExpired {
		return false, nil
	}
	team, err := p.teams.TeamOfProject(ctx, projectID)
	if err != nil {
		return false, fmt.Errorf("resolve the pipeline's team: %w", err)
	}
	// A channel with no project belongs to the instance, so to the default team.
	if c.ProjectID == "" {
		return team == store.DefaultTeamID, nil
	}
	other, err := p.teams.TeamOfProject(ctx, c.ProjectID)
	if errors.Is(err, store.ErrProjectNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("resolve the channel's team: %w", err)
	}
	return other == team, nil
}

// resolve finds the channel by id, else by name, among those the owner may use. A refused
// channel and a missing one give the same error, so neither reveals what exists.
func (p pipelineChannels) resolve(ctx context.Context, owner, ref string) (alerting.NotificationChannel, error) {
	var none alerting.NotificationChannel
	all, err := p.store.ListNotificationChannels(ctx)
	if err != nil {
		return none, errors.New("could not read notification channels")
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
		ok, err := p.mayUse(ctx, owner, c)
		if err != nil {
			return none, err
		}
		if ok {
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

func (p pipelineChannels) send(ctx context.Context, owner, ref string, succeeded bool, message string) error {
	c, err := p.resolve(ctx, owner, ref)
	if err != nil {
		return err
	}
	status := "failed"
	if succeeded {
		status = "succeeded"
	}
	ctx = alerting.WithPushAudience(ctx, alerting.PushAudience{ProjectID: c.ProjectID})
	sendErr := p.sender.SendSystemNotice(ctx, c, fmt.Sprintf("Pipeline %s: %s", status, message))
	p.record(ctx, c.ID, sendErr == nil)
	if sendErr != nil {
		// The send error can quote the webhook URL, so it never reaches logs or the step.
		return fmt.Errorf("sending to channel %q failed", ref)
	}
	return nil
}

func (p pipelineChannels) record(ctx context.Context, channelID string, ok bool) {
	id, err := alerting.NewNotificationDeliveryID()
	if err == nil {
		d := alerting.NotificationDelivery{ID: id, ChannelID: channelID, Trigger: "pipeline", Success: ok}
		if !ok {
			d.Error = "delivery failed"
		}
		err = p.store.RecordNotificationDelivery(context.WithoutCancel(ctx), d)
	}
	if err != nil {
		p.logger.Warn("pipeline: record notification delivery failed", slog.String("channel_id", channelID), slog.String("error", err.Error()))
	}
}
