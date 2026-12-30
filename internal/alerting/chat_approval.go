package alerting

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
)

// Sends the interactive deploy-approval message (Approve/Deny buttons) to channels that opted in.

// ApprovalRequestInfo identifies the gated change and the approval ID each button carries back on click.
type ApprovalRequestInfo struct {
	// RequesterUserID is the account behind the request, empty for none.
	RequesterUserID string
	ApprovalID      string
	ServiceName     string
	// Action is one of store.DeployApprovalAction* ("deploy" or
	// "promote"), duplicated here as a plain string so this package
	// doesn't need to import internal/store just for two constants.
	Action        string
	Image         string
	RequestedBy   string
	EnvironmentID string
	// Function says ServiceName is a function, so the text names it as one.
	Function bool
	// AlsoRemoves says in words what an approved delete removes besides the app.
	AlsoRemoves []string
	// ComposePath and ProfilesChange describe a held compose deploy, empty for any other.
	ComposePath    string
	ProfilesChange string
}

// ApprovalVerb names what an approval releases.
func ApprovalVerb(action string) string {
	switch action {
	case store.DeployApprovalActionPromote:
		return "Promote"
	case store.DeployApprovalActionDeleteApp:
		return "Delete"
	case store.DeployApprovalActionRestoreApp:
		return "Restore"
	}
	return "Deploy"
}

// ApprovalRemovesText tells an approver everything a parked delete takes along; empty for other actions.
func ApprovalRemovesText(action string, function bool, alsoRemoves []string) string {
	if action != store.DeployApprovalActionDeleteApp {
		return ""
	}
	if len(alsoRemoves) == 0 {
		noun := "app"
		if function {
			noun = "function"
		}
		return "This removes only the " + noun + ". Its data volumes are kept."
	}
	return "This also removes: " + strings.Join(alsoRemoves, ", ") + ". Its data volumes are kept."
}

// approvalComposeMax keeps a long profile list inside the Slack and Discord message limits.
const approvalComposeMax = 600

// approvalComposeText names the compose file and profiles a compose deploy would run.
func approvalComposeText(kind NotifyKind, info ApprovalRequestInfo) string {
	var b strings.Builder
	for _, l := range [][2]string{{"Compose file", info.ComposePath}, {"Profiles", info.ProfilesChange}} {
		if l[1] == "" {
			continue
		}
		value := strings.ReplaceAll(strings.Join(strings.Fields(l[1]), " "), "`", "'")
		fmt.Fprintf(&b, "\n%s: `%s`", l[0], neutralizeNotice(kind, capRunes(value, approvalComposeMax)))
	}
	return b.String()
}

// approvalIntroText is the one line both Slack and Discord payloads
// lead with.
func approvalIntroText(kind NotifyKind, info ApprovalRequestInfo) string {
	verb := ApprovalVerb(info.Action)
	switch info.Action {
	case store.DeployApprovalActionDeleteApp:
		return fmt.Sprintf("*%s approval requested*\n%s\n%s\nRequested by %s", verb, info.ServiceName, ApprovalRemovesText(info.Action, info.Function, info.AlsoRemoves), info.RequestedBy)
	case store.DeployApprovalActionRestoreApp:
		return fmt.Sprintf("*%s approval requested*\n%s\nRequested by %s", verb, info.ServiceName, info.RequestedBy)
	}
	return fmt.Sprintf("*%s approval requested*\n%s -> `%s`\nRequested by %s", verb, info.ServiceName, info.Image, info.RequestedBy) + approvalComposeText(kind, info)
}

// Slack webhook shape plus a Block Kit actions block. Clicks post to the app's Request URL, verified in chat_interactions.go.
type slackApprovalPayload struct {
	Text   string             `json:"text"`
	Blocks []slackApprovalBlk `json:"blocks"`
}

type slackApprovalBlk struct {
	Type     string                `json:"type"`
	Text     *slackApprovalText    `json:"text,omitempty"`
	Elements []slackApprovalButton `json:"elements,omitempty"`
}

type slackApprovalText struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type slackApprovalButton struct {
	Type     string             `json:"type"`
	Text     slackApprovalText  `json:"text"`
	Style    string             `json:"style,omitempty"`
	ActionID string             `json:"action_id"`
	Value    string             `json:"value"`
	Confirm  *slackApprovalConf `json:"confirm,omitempty"`
}

type slackApprovalConf struct {
	Title   slackApprovalText `json:"title"`
	Text    slackApprovalText `json:"text"`
	Confirm slackApprovalText `json:"confirm"`
	Deny    slackApprovalText `json:"deny"`
}

// Shared action_id constants, so the Slack buttons and their handler in internal/api cannot drift apart.
const (
	SlackApprovalActionApprove = "deploy_approval_approve"
	SlackApprovalActionReject  = "deploy_approval_reject"
)

func buildSlackApprovalPayload(info ApprovalRequestInfo) slackApprovalPayload {
	text := approvalIntroText(NotifySlack, info)
	return slackApprovalPayload{
		Text: text,
		Blocks: []slackApprovalBlk{
			{Type: "section", Text: &slackApprovalText{Type: "mrkdwn", Text: text}},
			{Type: "actions", Elements: []slackApprovalButton{
				{
					Type: "button", Text: slackApprovalText{Type: "plain_text", Text: "Approve"},
					Style: "primary", ActionID: SlackApprovalActionApprove, Value: info.ApprovalID,
				},
				{
					Type: "button", Text: slackApprovalText{Type: "plain_text", Text: "Deny"},
					Style: "danger", ActionID: SlackApprovalActionReject, Value: info.ApprovalID,
					Confirm: &slackApprovalConf{
						Title:   slackApprovalText{Type: "plain_text", Text: "Deny this request?"},
						Text:    slackApprovalText{Type: "plain_text", Text: "This cannot be undone from here."},
						Confirm: slackApprovalText{Type: "plain_text", Text: "Deny"},
						Deny:    slackApprovalText{Type: "plain_text", Text: "Cancel"},
					},
				},
			}},
		},
	}
}

// Discord webhook shape plus an action row, which only renders when the webhook app has an Interactions Endpoint URL.
type discordApprovalPayload struct {
	discordPayload
	Components []discordApprovalRow `json:"components"`
}

type discordApprovalRow struct {
	Type       int                  `json:"type"`
	Components []discordApprovalBtn `json:"components"`
}

type discordApprovalBtn struct {
	Type     int    `json:"type"`
	Style    int    `json:"style"`
	Label    string `json:"label"`
	CustomID string `json:"custom_id"`
}

// Discord component/button type and style constants
// (discord.com/developers/docs/interactions/message-components).
const (
	discordComponentTypeActionRow = 1
	discordComponentTypeButton    = 2
	discordButtonStyleSuccess     = 3
	discordButtonStyleDanger      = 4
)

// DiscordApprovalCustomIDApprove/Reject prefix a button's custom_id;
// chat_interactions.go splits on ":" to recover the approval ID.
const (
	DiscordApprovalCustomIDApprove = "deploy_approval_approve"
	DiscordApprovalCustomIDReject  = "deploy_approval_reject"
)

func buildDiscordApprovalPayload(info ApprovalRequestInfo) discordApprovalPayload {
	return discordApprovalPayload{
		discordPayload: newDiscordPayload(approvalIntroText(NotifyDiscord, info)),
		Components: []discordApprovalRow{{
			Type: discordComponentTypeActionRow,
			Components: []discordApprovalBtn{
				{Type: discordComponentTypeButton, Style: discordButtonStyleSuccess, Label: "Approve", CustomID: DiscordApprovalCustomIDApprove + ":" + info.ApprovalID},
				{Type: discordComponentTypeButton, Style: discordButtonStyleDanger, Label: "Deny", CustomID: DiscordApprovalCustomIDReject + ":" + info.ApprovalID},
			},
		}},
	}
}

// ErrInteractiveApprovalUnsupported is returned for channel kinds other than Slack or Discord.
// Reaching it means the row predates save-time validation.
var ErrInteractiveApprovalUnsupported = fmt.Errorf("alerting: send approval request: channel kind does not support interactive approval")

// SendApprovalRequest posts a deploy-approval request with Approve/Deny buttons to c.
// Delivery history is recorded under trigger deploy-approval-requested.
func (d *DeployDispatcher) SendApprovalRequest(ctx context.Context, c NotificationChannel, info ApprovalRequestInfo) error {
	started := time.Now()
	var revealed NotificationChannel
	var sendErr error
	// Browser push has no stored target to reveal.
	if c.Kind != NotifyWebpush {
		revealed, sendErr = d.db.RevealNotificationChannel(ctx, c)
	}
	switch {
	case sendErr != nil:
	case c.Kind == NotifySlack:
		sendErr = postJSON(ctx, d.client, revealed.NotifyURL, buildSlackApprovalPayload(info))
	case c.Kind == NotifyDiscord:
		sendErr = postJSON(ctx, d.client, revealed.NotifyURL, buildDiscordApprovalPayload(info))
	case c.Kind == NotifyWebpush:
		sendErr = d.sendApprovalPush(ctx, c, info)
	default:
		sendErr = ErrInteractiveApprovalUnsupported
	}
	recordTimedDelivery(ctx, d.db, d.logger, c.ID, "deploy-approval-requested", sendErr, time.Since(started))
	if sendErr != nil {
		d.logger.Error("alerting: send deploy approval request failed",
			slog.String("channel_id", c.ID), slog.String("approval_id", info.ApprovalID), slog.String("error", RedactDeliveryError(sendErr.Error())))
	}
	return sendErr
}

// ApprovalOutcomeInfo is how a request ended. DecidedBy is empty for an expiry.
type ApprovalOutcomeInfo struct {
	ApprovalID  string
	ServiceName string
	Action      string
	// Status is one of store.DeployApprovalStatus{Approved,Rejected,Expired}.
	Status    string
	DecidedBy string
	Reason    string
}

// approvalReasonMax keeps a long typed reason inside every channel's message limit.
const approvalReasonMax = 300

func approvalOutcomeText(info ApprovalOutcomeInfo) (title, body string) {
	title = ApprovalVerb(info.Action) + " request " + info.Status + ": " + info.ServiceName
	if info.Status == store.DeployApprovalStatusExpired {
		return title, "Nobody decided it in time, so nothing was changed."
	}
	body = "By " + info.DecidedBy
	// The reason is typed by a person and leaves the server, so secrets and URLs are masked.
	if reason := strings.Join(strings.Fields(info.Reason), " "); reason != "" {
		body += "\nReason: " + capRunes(urlInText.ReplaceAllString(secretmask.Mask(reason), "[url]"), approvalReasonMax)
	}
	return title, body
}

// SendApprovalOutcome tells channel c how a request ended, without buttons.
func (d *DeployDispatcher) SendApprovalOutcome(ctx context.Context, c NotificationChannel, info ApprovalOutcomeInfo) error {
	started := time.Now()
	title, body := approvalOutcomeText(info)
	var sendErr error
	switch c.Kind {
	case NotifyWebpush:
		if d.pushSender == nil {
			sendErr = errors.New("alerting: browser push is not configured on this control plane")
			break
		}
		aud := PushAudience{AppName: info.ServiceName, DeployOnly: true, ProjectID: c.ProjectID,
			Database: info.Action == store.DeployApprovalActionMoveDatabase}
		sendErr = d.pushSender.Send(WithPushLink(ctx, approvalPushLink(info.ApprovalID)), title, body, aud)
	case NotifyEmail:
		if d.sender == nil || c.NotifyURL == "" || IsMaskedNotifyTarget(c.NotifyURL) {
			sendErr = errors.New("alerting: email channel cannot be sent to")
			break
		}
		sendErr = sendEmailWithRetry(ctx, d.sender, c.NotifyURL, title, body)
	default:
		sendErr = d.SendUntrustedNotice(ctx, c, title+"\n"+body)
	}
	recordTimedDelivery(ctx, d.db, d.logger, c.ID, "deploy-approval-decided", sendErr, time.Since(started))
	if sendErr != nil {
		d.logger.Error("alerting: send deploy approval outcome failed",
			slog.String("channel_id", c.ID), slog.String("approval_id", info.ApprovalID), slog.String("error", RedactDeliveryError(sendErr.Error())))
	}
	return sendErr
}

// sendApprovalPush tells browsers whose user may decide the request, leaving out the requester.
func (d *DeployDispatcher) sendApprovalPush(ctx context.Context, c NotificationChannel, info ApprovalRequestInfo) error {
	if d.pushSender == nil {
		return errors.New("alerting: browser push is not configured on this control plane")
	}
	aud := PushAudience{AppName: info.ServiceName, DeployOnly: true, ExcludeUserID: info.RequesterUserID, ProjectID: c.ProjectID,
		Database: info.Action == store.DeployApprovalActionMoveDatabase}
	return d.pushSender.Send(WithPushLink(ctx, approvalPushLink(info.ApprovalID)),
		"Approval needed: "+info.ServiceName, ApprovalVerb(info.Action)+" requested. Open to approve or reject.", aud)
}
