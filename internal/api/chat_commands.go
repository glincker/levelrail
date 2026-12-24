package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/appwizard"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// Read only Slack and Discord commands. They arrive on the button click routes, so the
// same signature check applies. Authority belongs to a (channel, conversation) pair
// listed in the chat.command_apps setting; see docs/chat-commands.md.

const (
	chatCommandStatus  = "status"
	chatCommandDeploys = "deploys"
	chatCommandHelp    = "help"

	discordInteractionTypeApplicationCommand = 2
	discordResponseTypeChannelMessage        = 4
	discordFlagEphemeral                     = 64

	chatNoSuchApp = "That app is not available in this conversation. Run help to see what is."
)

type chatCommandRequest struct {
	platform     string
	channels     []alerting.NotificationChannel // every channel whose secret verified the request
	conversation string
	user         string // display name, for the audit row
	userID       string // platform id, for the rate limit
	verb         string
	app          string
}

// parseChatCommandText splits "status shop" into verb and app; anything unknown is help.
func parseChatCommandText(text string) (verb, app string) {
	// ref: 4e7387ba5e6a
	f := strings.Fields(text)
	if len(f) == 0 {
		return chatCommandHelp, ""
	}
	verb = strings.ToLower(f[0])
	if len(f) > 1 {
		app = f[1]
	}
	if len(app) > appwizard.MaxAppNameLen {
		app = strings.ToValidUTF8(app[:appwizard.MaxAppNameLen], "")
	}
	switch verb {
	case chatCommandStatus, chatCommandDeploys:
		return verb, app
	default:
		return chatCommandHelp, ""
	}
}

// chatAllowedApps returns app name to the channel that grants it. A read error allows nothing.
func (rt *Router) chatAllowedApps(ctx context.Context, req chatCommandRequest) (map[string]alerting.NotificationChannel, error) {
	entries, err := rt.runtimeSettings.ListChecked(ctx, runtimesettings.KeyChatCommandApps)
	if err != nil {
		return nil, err
	}
	out := map[string]alerting.NotificationChannel{}
	for _, e := range entries {
		channelID, conversation, app, ok := runtimesettings.SplitChatCommandAppEntry(e)
		if !ok || conversation != req.conversation {
			continue
		}
		i := slices.IndexFunc(req.channels, func(c alerting.NotificationChannel) bool { return c.ID == channelID })
		if i < 0 {
			continue
		}
		// A project scoped channel never reaches outside its project, whatever the list says.
		served, err := rt.channelServesApproval(ctx, req.channels[i].ProjectID, store.DeployApproval{ServiceName: app})
		if err != nil {
			return nil, err
		}
		if served {
			out[app] = req.channels[i]
		}
	}
	return out, nil
}

// runChatCommand answers one verified command and records it.
func (rt *Router) runChatCommand(r *http.Request, req chatCommandRequest) string {
	ctx := r.Context()
	if len(req.channels) == 0 {
		return chatNoSuchApp
	}
	key := "chat-command|" + req.platform + "|" + req.conversation + "|" + req.userID
	if rt.webhookRateLimit != nil {
		if ok, _ := rt.webhookRateLimit.allow(key); !ok {
			return "Too many commands. Try again in a minute."
		}
	}
	allowed, err := rt.chatAllowedApps(ctx, req)
	if err != nil {
		rt.logger.Warn("api: chat command: scope check failed", slog.String("error", err.Error()))
		rt.auditChatCommand(r, req, req.channels[0], http.StatusInternalServerError)
		return "Levelrail could not check access, so nothing is shown. Try again."
	}
	names := make([]string, 0, len(allowed))
	for n := range allowed {
		names = append(names, n)
	}
	slices.Sort(names)

	channel, status := req.channels[0], http.StatusOK
	if c, ok := allowed[req.app]; ok {
		channel = c
	} else if req.app != "" || (req.verb != chatCommandHelp && len(names) == 0) {
		status = http.StatusForbidden
	}
	rt.auditChatCommand(r, req, channel, status)

	switch {
	case req.verb == chatCommandHelp:
		return chatCommandHelpText(req, names)
	case status != http.StatusOK && req.app == "":
		return chatCommandHelpText(req, names)
	case status != http.StatusOK:
		return chatNoSuchApp
	case req.verb == chatCommandDeploys:
		if req.app == "" {
			return "Name an app: deploys APP."
		}
		return rt.chatDeploysText(ctx, req.app)
	case req.app != "":
		return rt.chatStatusText(ctx, req.app, true)
	default:
		lines := make([]string, 0, len(names))
		for _, n := range names {
			lines = append(lines, rt.chatStatusText(ctx, n, false))
		}
		return strings.Join(lines, "\n")
	}
}

func chatCommandHelpText(req chatCommandRequest, apps []string) string {
	lines := []string{"Commands: status [APP], deploys APP, help."}
	if len(apps) > 0 {
		return strings.Join(append(lines, "Apps here: "+strings.Join(apps, ", ")), "\n")
	}
	ids := make([]string, 0, len(req.channels))
	for _, c := range req.channels {
		ids = append(ids, c.ID)
	}
	return strings.Join(append(lines,
		"No app is available in this conversation yet. A Levelrail admin can allow one with:",
		fmt.Sprintf("levelrail-cli channels commands %s --conversation %s --allow APP", strings.Join(ids, "|"), req.conversation),
	), "\n")
}

// chatStatusText never includes condition messages, errors, logs or variables.
func (rt *Router) chatStatusText(ctx context.Context, app string, detail bool) string {
	svc, err := rt.apps.GetDesiredService(ctx, app)
	if err != nil {
		return app + ": not found"
	}
	line := app + ": status unknown"
	if s := rt.appStatusOf(ctx, *svc); s != nil {
		line = app + ": " + s.Label
	}
	if !detail {
		return line
	}
	rows, err := rt.chatDeployRows(ctx, app, 1)
	if err != nil || len(rows) == 0 {
		return line
	}
	return line + "\nLatest deploy: " + chatDeployLine(rows[0])
}

func (rt *Router) chatDeploysText(ctx context.Context, app string) string {
	rows, err := rt.chatDeployRows(ctx, app, rt.runtimeSettings.Limit(ctx, runtimesettings.KeyChatCommandDeploys))
	if err != nil {
		rt.logger.Warn("api: chat command: list deploys failed", slog.String("app", app), slog.String("error", err.Error()))
		return "Could not read the deploys of " + app + "."
	}
	if len(rows) == 0 {
		return app + " has no deploys yet."
	}
	lines := []string{"Latest deploys of " + app + ":"}
	for _, a := range rows {
		lines = append(lines, chatDeployLine(a))
	}
	return strings.Join(lines, "\n")
}

func (rt *Router) chatDeployRows(ctx context.Context, app string, limit int) ([]store.DeployAttempt, error) {
	if rt.deployAttempts == nil {
		return nil, nil
	}
	if p, ok := rt.deployAttempts.(deployAttemptPager); ok {
		return p.ListDeployAttemptsPage(ctx, app, nil, limit)
	}
	rows, err := rt.deployAttempts.ListDeployAttempts(ctx, app)
	if len(rows) > limit {
		rows = rows[:limit]
	}
	return rows, err
}

// chatDeployLine leaves out commit messages, authors and errors: they are free text.
func chatDeployLine(a store.DeployAttempt) string {
	line := a.StartedAt.UTC().Format("2006-01-02 15:04 UTC") + " " + strings.ReplaceAll(a.Status, "_", " ")
	if sha := a.CommitSHA; sha != "" {
		line += " " + sha[:min(len(sha), 7)]
	}
	return line
}

func (rt *Router) auditChatCommand(r *http.Request, req chatCommandRequest, channel alerting.NotificationChannel, status int) {
	if rt.auditLog == nil {
		return
	}
	id, err := store.NewAuditEntryID()
	if err != nil {
		rt.logger.Warn("api: chat command audit id failed", slog.String("error", err.Error()))
		return
	}
	detail, err := json.Marshal(map[string]string{"app": req.app, "conversation": req.conversation, "user": req.user})
	if err != nil {
		detail = nil
	}
	if err := rt.auditLog.SaveAuditEntry(context.WithoutCancel(r.Context()), store.AuditEntry{
		ID: id, ActorType: chatApprovalActorType, ActorID: channel.ID,
		ActorName: fmt.Sprintf("%s:%s (%s)", req.platform, channel.Name, req.user),
		Ability:   AbilityRead, Method: r.Method, Path: r.URL.Path, StatusCode: status,
		RemoteAddr: clientIP(r), CreatedAt: store.FormatAuditTime(time.Now()),
		Action: "chat.command." + req.verb, Detail: string(detail),
	}); err != nil {
		rt.logger.Warn("api: save chat command audit failed", slog.String("error", err.Error()))
	}
}

// writeSlackCommandReply is seen only by the person who typed the command.
func writeSlackCommandReply(w http.ResponseWriter, text string) {
	writeJSON(w, http.StatusOK, map[string]string{"response_type": "ephemeral", "text": text})
}

type discordCommandOption struct {
	Name    string                 `json:"name"`
	Value   json.RawMessage        `json:"value"`
	Options []discordCommandOption `json:"options"`
}

// discordCommandText flattens "/levelrail status app:shop" into "status shop".
func discordCommandText(opts []discordCommandOption) string {
	var words []string
	for _, o := range opts {
		var v string
		if len(o.Value) == 0 {
			words = append(words, o.Name, discordCommandText(o.Options))
		} else if json.Unmarshal(o.Value, &v) == nil {
			words = append(words, v)
		}
	}
	return strings.Join(words, " ")
}

// discordTimestampFresh bounds replays of a captured command; button clicks are already single use.
func discordTimestampFresh(timestamp string) bool {
	ts, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return false
	}
	age := time.Since(time.Unix(ts, 0))
	return age <= slackSignatureTolerance && age >= -slackSignatureTolerance
}

func writeDiscordCommandReply(w http.ResponseWriter, text string) {
	writeJSON(w, http.StatusOK, map[string]any{
		"type": discordResponseTypeChannelMessage,
		"data": map[string]any{"content": text, "flags": discordFlagEphemeral, "allowed_mentions": map[string]any{"parse": []string{}}},
	})
}
