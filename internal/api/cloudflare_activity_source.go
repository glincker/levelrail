package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/secretmask"
)

// cloudflareAuditPageMax is the largest per_page the account audit log accepts.
const cloudflareAuditPageMax = 1000

// cloudflareAuditLog is one entry of GET /accounts/{id}/audit_logs.
type cloudflareAuditLog struct {
	ID     string `json:"id"`
	When   string `json:"when"`
	Action struct {
		Type   string          `json:"type"`
		Result json.RawMessage `json:"result"`
	} `json:"action"`
	Actor struct {
		ID    string `json:"id"`
		Email string `json:"email"`
		Type  string `json:"type"`
		IP    string `json:"ip"`
	} `json:"actor"`
	Resource struct {
		ID   string `json:"id"`
		Type string `json:"type"`
	} `json:"resource"`
	Zone struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"zone"`
	Interface string          `json:"interface"`
	Metadata  json.RawMessage `json:"metadata"`
}

// cloudflareActivityConsole returns a console for the audit log, or the source status that explains why not.
func (rt *Router) cloudflareActivityConsole(ctx context.Context) (*cloudflarehub.Console, string, string) {
	// ref: bd9e4b6a3c19
	if rt.cloudflareHub == nil {
		return nil, "", "not_connected"
	}
	tok, err := rt.cloudflareHub.TokenFor(ctx, cloudflarehub.FeatureAccount)
	if err != nil {
		return nil, "", "unavailable"
	}
	if tok == "" {
		if st, err := rt.cloudflareHub.Status(ctx); err != nil || !st.Connected {
			return nil, "", "not_connected"
		}
		return nil, "", "forbidden"
	}
	acct := rt.cloudflareAccountID(ctx)
	if acct == "" {
		return nil, "", "unavailable"
	}
	c := cloudflarehub.NewConsole(tok)
	if cloudflareConsoleBase != "" {
		c = c.WithBase(cloudflareConsoleBase)
	}
	return c, acct, ""
}

func cloudflareActivityStatus(err error) string {
	var forbidden *cloudflarehub.ForbiddenError
	switch {
	case errors.As(err, &forbidden):
		return "forbidden"
	case errors.Is(err, cloudflarehub.ErrNotConnected):
		return "not_connected"
	}
	return "unavailable"
}

// cloudflareAuditActivity reads one page of the account audit log; it never fails the feed.
func (rt *Router) cloudflareAuditActivity(ctx context.Context, q cloudflareActivityQuery, want int) (activityBatch, string) {
	c, acct, status := rt.cloudflareActivityConsole(ctx)
	if c == nil {
		return activityBatch{}, status
	}
	since, until := q.window()
	asked := min(want, cloudflareAuditPageMax)
	qs := url.Values{"direction": {"desc"}, "per_page": {strconv.Itoa(asked)}}
	if !since.IsZero() {
		qs.Set("since", since.UTC().Format(time.RFC3339))
	}
	if !until.IsZero() {
		// The API takes whole seconds, so round up and let keep drop the overlap.
		qs.Set("before", until.UTC().Truncate(time.Second).Add(time.Second).Format(time.RFC3339))
	}
	var logs []cloudflareAuditLog
	if err := c.Do(ctx, "GET", "/accounts/"+url.PathEscape(acct)+"/audit_logs", qs, nil, &logs); err != nil {
		rt.logger.Warn("api: cloudflare audit log read failed", "error", err.Error())
		return activityBatch{}, cloudflareActivityStatus(err)
	}
	out := make([]cloudflareActivityItem, 0, len(logs))
	for _, l := range logs {
		out = append(out, cloudflareLogItem(l))
	}
	return activityBatch{items: out, asked: asked}, "ok"
}

// cloudflareAuditDetail fetches one Cloudflare log entry by its raw id.
func (rt *Router) cloudflareAuditDetail(ctx context.Context, raw string) (cloudflareActivityItem, map[string]any, bool) {
	c, acct, _ := rt.cloudflareActivityConsole(ctx)
	if c == nil {
		return cloudflareActivityItem{}, nil, false
	}
	var logs []cloudflareAuditLog
	qs := url.Values{"id": {raw}, "per_page": {"1"}}
	if err := c.Do(ctx, "GET", "/accounts/"+url.PathEscape(acct)+"/audit_logs", qs, nil, &logs); err != nil {
		rt.logger.Warn("api: cloudflare audit log detail failed", "error", err.Error())
		return cloudflareActivityItem{}, nil, false
	}
	for _, l := range logs {
		if l.ID == raw {
			return cloudflareLogItem(l), cloudflareLogDetail(l), true
		}
	}
	return cloudflareActivityItem{}, nil, false
}

func cloudflareLogItem(l cloudflareAuditLog) cloudflareActivityItem {
	when, _ := time.Parse(time.RFC3339Nano, l.When)
	result := "ok"
	if r := strings.Trim(string(l.Action.Result), `" `); r == "false" || r == "failure" || r == "failed" {
		result = "failed"
	}
	name := l.Actor.Email
	if name == "" {
		name = l.Actor.ID
	}
	target := l.Zone.Name
	if target == "" {
		target = l.Resource.ID
	}
	action := "cloudflare." + strings.ToLower(strings.TrimSpace(l.Resource.Type+"."+l.Action.Type))
	return cloudflareActivityItem{
		ID: "c_" + l.ID, At: when.UTC().Format(time.RFC3339Nano), Area: activityAreaCloudflare, Action: action,
		By: name, Target: target, ZoneID: l.Zone.ID, Result: result,
		Summary: l.Action.Type + " " + l.Resource.Type + " " + l.Resource.ID, Source: "cloudflare", when: when,
	}
}

// cloudflareLogDetail keeps the log fields and masks anything token-shaped in the free-form metadata.
func cloudflareLogDetail(l cloudflareAuditLog) map[string]any {
	d := map[string]any{
		"id": l.ID, "when": l.When, "action": l.Action.Type, "resource_type": l.Resource.Type, "resource_id": l.Resource.ID,
		"actor_email": l.Actor.Email, "actor_type": l.Actor.Type, "actor_id": l.Actor.ID, "actor_ip": l.Actor.IP,
		"zone_id": l.Zone.ID, "zone_name": l.Zone.Name, "interface": l.Interface,
	}
	if len(l.Metadata) > 0 {
		var m any
		if json.Unmarshal([]byte(secretmask.Mask(string(l.Metadata))), &m) == nil {
			d["metadata"] = m
		}
	}
	return d
}
