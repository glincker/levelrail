package runtimesettings

import (
	"fmt"
	"regexp"
	"strings"
)

const (
	// KeyChatCommandApps lists the apps each chat conversation may ask about.
	KeyChatCommandApps = "chat.command_apps"
	// KeyChatCommandDeploys is how many deploys the chat "deploys" command lists.
	KeyChatCommandDeploys = "chat.command_deploys"

	chatCommandDeploysMax = 20
)

var chatCommandAppEntry = regexp.MustCompile(`^chn_[A-Za-z0-9_]+/[A-Za-z0-9_-]+/[A-Za-z0-9][A-Za-z0-9._-]*$`)

// ChatCommandAppEntry is one stored allow entry: notification channel, chat conversation, app.
func ChatCommandAppEntry(channelID, conversationID, app string) string {
	// ref: d17d864bde6a
	return channelID + "/" + conversationID + "/" + app
}

// SplitChatCommandAppEntry reverses ChatCommandAppEntry.
func SplitChatCommandAppEntry(entry string) (channelID, conversationID, app string, ok bool) {
	if !chatCommandAppEntry.MatchString(entry) {
		return "", "", "", false
	}
	p := strings.SplitN(entry, "/", 3)
	return p[0], p[1], p[2], true
}

func init() {
	Register(Definition{
		Key: KeyChatCommandApps, Category: CategorySecurity, Kind: KindStringList, Default: "",
		Apply: ApplyLive, Risk: RiskWeakensSecurity, AdditionIsWeaker: true,
		CheckItem: func(item string) error {
			if !chatCommandAppEntry.MatchString(item) {
				return fmt.Errorf("%q must be <notification channel id>/<chat conversation id>/<app name>", item)
			}
			return nil
		},
		Title:       "Apps visible to chat commands",
		Description: "Each entry lets one Slack or Discord conversation read the status and deploys of one app. Anyone who can write in that conversation can ask. Empty means chat commands show no app.",
	})
	Register(Definition{
		Key: KeyChatCommandDeploys, Category: CategoryDeploys, Kind: KindInt, Default: "5",
		Apply: ApplyLive,
		CheckValue: func(c string) error {
			var n int
			if _, err := fmt.Sscanf(c, "%d", &n); err != nil || n < 1 || n > chatCommandDeploysMax {
				return fmt.Errorf("must be between 1 and %d", chatCommandDeploysMax)
			}
			return nil
		},
		Title:       "Deploys listed in chat",
		Description: "How many of an app's latest deploys the chat \"deploys\" command shows.",
	})
}
