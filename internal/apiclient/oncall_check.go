package apiclient

import (
	"context"
	"net/url"
	"strconv"
	"time"
)

// OnCallIssue is one problem found by the reach check.
type OnCallIssue struct {
	Code      string `json:"code"`
	Step      int    `json:"step,omitempty"`
	UserID    string `json:"user_id,omitempty"`
	ChannelID string `json:"channel_id,omitempty"`
	Channel   string `json:"channel,omitempty"`
	Warning   bool   `json:"warning,omitempty"`
}

// OnCallSpan is a time range with problems.
type OnCallSpan struct {
	From     time.Time     `json:"from"`
	Until    time.Time     `json:"until"`
	UserID   string        `json:"user_id,omitempty"`
	Override bool          `json:"override,omitempty"`
	Verdict  string        `json:"verdict"`
	Issues   []OnCallIssue `json:"issues"`
}

// OnCallReport says whether pages of one schedule reach someone.
type OnCallReport struct {
	ScheduleID string       `json:"schedule_id"`
	Schedule   string       `json:"schedule"`
	Verdict    string       `json:"verdict"`
	From       time.Time    `json:"from"`
	Until      time.Time    `json:"until"`
	Spans      []OnCallSpan `json:"spans"`
}

func onCallDaysQuery(days int) string {
	// ref: 4295e01de731
	if days <= 0 {
		return ""
	}
	return "?days=" + strconv.Itoa(days)
}

// OnCallCheck calls GET /api/v1/oncall/check.
func (c *Client) OnCallCheck(ctx context.Context, days int) ([]OnCallReport, error) {
	return getJSON[[]OnCallReport](ctx, c, "/api/v1/oncall/check"+onCallDaysQuery(days))
}

// OnCallScheduleCheck calls GET /api/v1/oncall/schedules/{id}/check.
func (c *Client) OnCallScheduleCheck(ctx context.Context, scheduleID string, days int) (OnCallReport, error) {
	return getJSON[OnCallReport](ctx, c, "/api/v1/oncall/schedules/"+url.PathEscape(scheduleID)+"/check"+onCallDaysQuery(days))
}
