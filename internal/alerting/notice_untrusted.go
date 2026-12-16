package alerting

import (
	"context"
	"regexp"
	"strings"

	"github.com/glincker/levelrail/kit/netguard"
)

// Group mention words across chat services, plus Zulip's @** form.
var groupMentionRe = regexp.MustCompile(`(?i)@+((?:everyone|here|channel|all)\b|\*\*)`)

var (
	mentionSyntax = strings.NewReplacer("<!", "< !", "<@", "< @", "<users/", "< users/", "](", "] (")
	chatEscapes   = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
)

type discordQuietPayload struct {
	Content         string                 `json:"content"`
	AllowedMentions discordAllowedMentions `json:"allowed_mentions"`
}

type discordAllowedMentions struct {
	Parse []string `json:"parse"`
}

// neutralizeNotice stops author-controlled text from pinging groups or disguising links.
func neutralizeNotice(kind NotifyKind, text string) string {
	// ref: 30e35b342a6c
	switch kind {
	case NotifyDiscord:
		// allowed_mentions covers pings here.
		return strings.ReplaceAll(text, "](", "] (")
	case NotifySlack, NotifyMattermost, NotifyRocketChat:
		return chatEscapes.Replace(strings.ReplaceAll(groupMentionRe.ReplaceAllString(text, "$1"), "](", "] ("))
	default:
		return mentionSyntax.Replace(groupMentionRe.ReplaceAllString(text, "$1"))
	}
}

// SendUntrustedNotice is SendSystemNotice for text an author controls, such as a pipeline message.
func (d *DeployDispatcher) SendUntrustedNotice(ctx context.Context, c NotificationChannel, text string) error {
	text = neutralizeNotice(c.Kind, text)
	if c.Kind != NotifyDiscord {
		return d.sendSystemNotice(ctx, c, text)
	}
	revealed, err := d.db.RevealNotificationChannel(ctx, c)
	if err != nil {
		return err
	}
	if IsMaskedNotifyTarget(revealed.NotifyURL) {
		return ErrChannelSecretNotRevealed
	}
	client := d.client
	if client == nil {
		client = netguard.NewClient()
	}
	return postJSON(ctx, client, revealed.NotifyURL, discordQuietPayload{
		Content:         capRunes(text, discordMaxContent),
		AllowedMentions: discordAllowedMentions{Parse: []string{}},
	})
}
