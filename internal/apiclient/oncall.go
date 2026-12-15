package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// OnCallMember is one person in a rotation.
type OnCallMember struct {
	UserID    string `json:"user_id"`
	ChannelID string `json:"channel_id,omitempty"`
}

// OnCallOverride puts one person on call for a time range.
type OnCallOverride struct {
	ID        string    `json:"id,omitempty"`
	UserID    string    `json:"user_id"`
	ChannelID string    `json:"channel_id,omitempty"`
	StartsAt  time.Time `json:"starts_at"`
	EndsAt    time.Time `json:"ends_at"`
}

// OnCallStep notifies a target after an alert has fired unacknowledged for AfterMinutes.
type OnCallStep struct {
	AfterMinutes int    `json:"after_minutes"`
	Target       string `json:"target"`
	ChannelID    string `json:"channel_id,omitempty"`
}

// OnCallSchedule mirrors internal/oncall's Schedule.
type OnCallSchedule struct {
	ID               string           `json:"id,omitempty"`
	Name             string           `json:"name"`
	Timezone         string           `json:"timezone"`
	Handoff          string           `json:"handoff"`
	HandoffWeekday   int              `json:"handoff_weekday"`
	HandoffTime      string           `json:"handoff_time"`
	StartDate        string           `json:"start_date,omitempty"`
	App              string           `json:"app,omitempty"`
	DefaultChannelID string           `json:"default_channel_id,omitempty"`
	Members          []OnCallMember   `json:"members"`
	Overrides        []OnCallOverride `json:"overrides,omitempty"`
	Steps            []OnCallStep     `json:"steps"`
	Enabled          bool             `json:"enabled"`
}

// OnCallNow is who is on call for one schedule right now.
type OnCallNow struct {
	ScheduleID string       `json:"schedule_id"`
	Schedule   string       `json:"schedule"`
	UserID     string       `json:"user_id"`
	ChannelID  string       `json:"channel_id,omitempty"`
	Override   bool         `json:"override"`
	Next       OnCallMember `json:"next"`
}

// ListOnCallSchedules calls GET /api/v1/oncall/schedules.
func (c *Client) ListOnCallSchedules(ctx context.Context) ([]OnCallSchedule, error) {
	// ref: 3e5cc9b4dd17
	return getJSON[[]OnCallSchedule](ctx, c, "/api/v1/oncall/schedules")
}

// GetOnCallSchedule calls GET /api/v1/oncall/schedules/{id}.
func (c *Client) GetOnCallSchedule(ctx context.Context, id string) (OnCallSchedule, error) {
	return getJSON[OnCallSchedule](ctx, c, "/api/v1/oncall/schedules/"+url.PathEscape(id))
}

// OnCallNow calls GET /api/v1/oncall/now, optionally for one schedule.
func (c *Client) OnCallNow(ctx context.Context, schedule string) ([]OnCallNow, error) {
	path := "/api/v1/oncall/now"
	if schedule != "" {
		path += "?schedule=" + url.QueryEscape(schedule)
	}
	return getJSON[[]OnCallNow](ctx, c, path)
}

// CreateOnCallSchedule calls POST /api/v1/oncall/schedules.
func (c *Client) CreateOnCallSchedule(ctx context.Context, s OnCallSchedule) (OnCallSchedule, error) {
	var out OnCallSchedule
	err := c.do(ctx, http.MethodPost, "/api/v1/oncall/schedules", s, &out)
	return out, err
}

// DeleteOnCallSchedule calls DELETE /api/v1/oncall/schedules/{id}.
func (c *Client) DeleteOnCallSchedule(ctx context.Context, id string) error {
	return c.del(ctx, "/api/v1/oncall/schedules/"+url.PathEscape(id))
}

// AddOnCallOverride calls POST /api/v1/oncall/schedules/{id}/overrides.
func (c *Client) AddOnCallOverride(ctx context.Context, scheduleID string, o OnCallOverride) (OnCallOverride, error) {
	var out OnCallOverride
	err := c.do(ctx, http.MethodPost, "/api/v1/oncall/schedules/"+url.PathEscape(scheduleID)+"/overrides", o, &out)
	return out, err
}

// DeleteOnCallOverride calls DELETE /api/v1/oncall/schedules/{id}/overrides/{override_id}.
func (c *Client) DeleteOnCallOverride(ctx context.Context, scheduleID, overrideID string) error {
	return c.del(ctx, "/api/v1/oncall/schedules/"+url.PathEscape(scheduleID)+"/overrides/"+url.PathEscape(overrideID))
}
