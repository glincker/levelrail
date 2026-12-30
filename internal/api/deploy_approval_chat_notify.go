package api

import (
	"context"
	"log/slog"
	"strings"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/mailtemplates"
	"github.com/glincker/levelrail/internal/store"
)

// ApprovalChatNotifier is the surface requestDeployApproval needs to
// post an interactive Approve/Deny message. *alerting.DeployDispatcher
// satisfies this structurally, the same "one dispatcher, several narrow
// interfaces" shape NotificationChannelTester already establishes.
type ApprovalChatNotifier interface {
	SendApprovalRequest(ctx context.Context, c alerting.NotificationChannel, info alerting.ApprovalRequestInfo) error
}

// notifyApprovalRequested posts a to every enabled browser push channel and
// every channel that opted into InteractiveApprovals: best
// effort, logged not returned, the same "a notification failing to send
// must never affect the real operation" reasoning
// alerting.DeployDispatcher.Dispatch's own doc comment gives for a
// deploy outcome. No-op when rt.approvalChatNotifier or
// rt.notificationChannels isn't configured, same "optional signal"
// shape as every other nil-is-valid Router dependency.
func (rt *Router) notifyApprovalRequested(ctx context.Context, a store.DeployApproval) {
	channels := rt.deployApprovalChannels(ctx, a)
	if len(channels) == 0 {
		return
	}
	info := alerting.ApprovalRequestInfo{
		ApprovalID: a.ID, ServiceName: a.ServiceName, Action: a.Action,
		Image: a.Image, RequestedBy: a.RequestedByName, EnvironmentID: a.EnvironmentID,
		RequesterUserID: a.RequesterUserID, AlsoRemoves: approvalRemovesLabels(a),
		Function: rt.isFunction(ctx, a.ServiceName),
	}
	path, profiles, deployed := rt.approvalComposeChange(ctx, a)
	if info.ComposePath = path; profiles != nil {
		info.ProfilesChange = compose.ProfilesChange(deployed, profiles)
	}
	for _, c := range channels {
		if c.Kind == alerting.NotifyEmail {
			rt.emailApprovalRequest(ctx, c, a, info)
			continue
		}
		if rt.approvalChatNotifier == nil {
			continue
		}
		if err := rt.approvalChatNotifier.SendApprovalRequest(ctx, c, info); err != nil {
			rt.logger.Error("api: send deploy approval chat request failed",
				slog.String("channel_id", c.ID), slog.String("approval_id", a.ID), slog.String("error", err.Error()))
		}
	}
}

// deployApprovalChannels is who hears about a: enabled push and interactive channels that serve its target.
func (rt *Router) deployApprovalChannels(ctx context.Context, a store.DeployApproval) []alerting.NotificationChannel {
	if rt.notificationChannels == nil {
		return nil
	}
	channels, err := rt.notificationChannels.ListNotificationChannels(ctx)
	if err != nil {
		rt.logger.Error("api: list notification channels for deploy approval failed", slog.String("error", err.Error()), slog.String("approval_id", a.ID))
		return nil
	}
	var out []alerting.NotificationChannel
	// Channels of one project share browsers, so one push per project is enough.
	pushed := map[string]bool{}
	for _, c := range channels {
		push := c.Kind == alerting.NotifyWebpush
		if !c.Enabled || (!c.InteractiveApprovals && !push) || (push && pushed[c.ProjectID]) {
			continue
		}
		if ok, err := rt.channelServesApproval(ctx, c.ProjectID, a); err != nil {
			rt.logger.Error("api: resolve approval channel scope failed", slog.String("channel_id", c.ID), slog.String("approval_id", a.ID), slog.String("error", err.Error()))
			continue
		} else if !ok {
			continue
		}
		pushed[c.ProjectID] = pushed[c.ProjectID] || push
		out = append(out, c)
	}
	return out
}

// approvalOutcomeNotifier is optional, so a notifier that only sends requests stays valid.
type approvalOutcomeNotifier interface {
	SendApprovalOutcome(ctx context.Context, c alerting.NotificationChannel, info alerting.ApprovalOutcomeInfo) error
}

// announceApprovalOutcome sends in the background: a slow or failing channel must not hold or change a decision.
func (rt *Router) announceApprovalOutcome(ctx context.Context, a store.DeployApproval) {
	notifier, ok := rt.approvalChatNotifier.(approvalOutcomeNotifier)
	if !ok {
		return
	}
	ctx = context.WithoutCancel(ctx)
	go func() {
		info := alerting.ApprovalOutcomeInfo{
			ApprovalID: a.ID, ServiceName: a.ServiceName, Action: a.Action,
			Status: a.Status, DecidedBy: a.ApprovedByName, Reason: a.Reason,
		}
		for _, c := range rt.deployApprovalChannels(ctx, a) {
			if err := notifier.SendApprovalOutcome(ctx, c, info); err != nil {
				rt.logger.Error("api: send deploy approval outcome failed",
					slog.String("channel_id", c.ID), slog.String("approval_id", a.ID), slog.String("error", alerting.RedactDeliveryError(err.Error())))
			}
		}
	}()
}

// channelServesApproval reports whether a channel of projectID may see and
// decide a. A project channel needs every owner of the target in that project.
func (rt *Router) channelServesApproval(ctx context.Context, projectID string, a store.DeployApproval) (bool, error) {
	if projectID == "" {
		return true, nil
	}
	owners, err := rt.ownersForResource(ctx, approvalResourcePrefix(a), a.ServiceName)
	if err != nil {
		return false, err
	}
	for _, o := range owners {
		if o.owner == nil || o.owner.ProjectID != projectID {
			return false, nil
		}
	}
	return len(owners) > 0, nil
}

// composeChangeSentence is the compose_change mail value, empty for anything but a compose deploy.
func composeChangeSentence(info alerting.ApprovalRequestInfo) string {
	var parts []string
	if info.ComposePath != "" {
		parts = append(parts, "Compose file: "+info.ComposePath+".")
	}
	if info.ProfilesChange != "" {
		parts = append(parts, "Profiles: "+info.ProfilesChange+".")
	}
	return strings.Join(parts, " ")
}

// emailApprovalRequest sends the deploy_approval template to an email channel, best effort.
func (rt *Router) emailApprovalRequest(ctx context.Context, c alerting.NotificationChannel, a store.DeployApproval, info alerting.ApprovalRequestInfo) {
	if alerting.IsMaskedNotifyTarget(c.NotifyURL) || c.NotifyURL == "" {
		return
	}
	vals := map[string]string{
		"app_name": a.ServiceName, "requester": a.RequestedByName, "approve_link": rt.emailLinkBase(ctx),
		"approval_action":  strings.ToLower(alerting.ApprovalVerb(a.Action)),
		"approval_details": alerting.ApprovalRemovesText(a.Action, info.Function, info.AlsoRemoves),
		"compose_change":   composeChangeSentence(info),
	}
	if err := rt.sendMailEvent(ctx, mailtemplates.EventDeployApproval, c.NotifyURL, vals); err != nil {
		rt.logger.Error("api: email deploy approval request failed",
			slog.String("channel_id", c.ID), slog.String("approval_id", a.ID), slog.String("error", err.Error()))
	}
}
