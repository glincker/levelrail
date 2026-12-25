package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// AlertRuleLimit is the threshold of a rule and how long it must hold.
type AlertRuleLimit struct {
	Threshold   float64 `json:"threshold"`
	ForDuration string  `json:"for_duration,omitempty"`
}

// AlertTuningSuggestion is a calmer limit with what a replay on past data says about it.
type AlertTuningSuggestion struct {
	AlertRuleLimit
	FiringsNow  int  `json:"firings_now"`
	FiringsThen int  `json:"firings_then"`
	AtLeast     bool `json:"at_least,omitempty"`
}

// AlertTuningRow mirrors internal/api's tuningRow.
type AlertTuningRow struct {
	RuleID              string                 `json:"rule_id"`
	RuleName            string                 `json:"rule_name"`
	Kind                string                 `json:"kind"`
	App                 string                 `json:"app,omitempty"`
	Severity            string                 `json:"severity,omitempty"`
	Finding             string                 `json:"finding"`
	Reason              string                 `json:"reason"`
	Firings             int                    `json:"firings"`
	Outcomes            map[string]int         `json:"outcomes,omitempty"`
	MedianFiringSeconds int                    `json:"median_firing_seconds,omitempty"`
	LastFiredAt         *time.Time             `json:"last_fired_at,omitempty"`
	Metric              string                 `json:"metric,omitempty"`
	Comparator          string                 `json:"comparator,omitempty"`
	Current             *AlertRuleLimit        `json:"current,omitempty"`
	Suggestion          *AlertTuningSuggestion `json:"suggestion,omitempty"`
	Actions             []string               `json:"actions"`
	SilenceID           string                 `json:"silence_id,omitempty"`
	SilenceBroad        bool                   `json:"silence_broad,omitempty"`
	Testable            bool                   `json:"testable,omitempty"`
}

// AlertTuning is the answer of GET /api/v1/alert-history/tuning.
type AlertTuning struct {
	Days    int              `json:"days"`
	From    time.Time        `json:"from"`
	Checked int              `json:"checked"`
	Rows    []AlertTuningRow `json:"rows"`
}

// ListAlertTuning calls GET /api/v1/alert-history/tuning. Zero days uses the server default.
func (c *Client) ListAlertTuning(ctx context.Context, days int, app string) (AlertTuning, error) {
	// ref: cfbea8073394
	q := url.Values{}
	if days > 0 {
		q.Set("days", strconv.Itoa(days))
	}
	if app != "" {
		q.Set("app", app)
	}
	return getJSON[AlertTuning](ctx, c, "/api/v1/alert-history/tuning"+queryString(q))
}

func queryString(q url.Values) string {
	if len(q) == 0 {
		return ""
	}
	return "?" + q.Encode()
}

// AlertTuningChange is one item of an apply request. Old must be the limit that was shown.
type AlertTuningChange struct {
	RuleID      string          `json:"rule_id"`
	Action      string          `json:"action"`
	Old         *AlertRuleLimit `json:"old,omitempty"`
	New         *AlertRuleLimit `json:"new,omitempty"`
	SilenceID   string          `json:"silence_id,omitempty"`
	ConfirmName string          `json:"confirm_name,omitempty"`
}

// AlertTuningResult says what became of one change.
type AlertTuningResult struct {
	RuleID   string          `json:"rule_id"`
	RuleName string          `json:"rule_name,omitempty"`
	App      string          `json:"app,omitempty"`
	Action   string          `json:"action"`
	Status   string          `json:"status"`
	Message  string          `json:"message,omitempty"`
	Old      *AlertRuleLimit `json:"old,omitempty"`
	New      *AlertRuleLimit `json:"new,omitempty"`
}

// AlertTuningApplied is the answer of POST /api/v1/alert-history/tuning/apply.
type AlertTuningApplied struct {
	DryRun  bool                `json:"dry_run,omitempty"`
	Applied int                 `json:"applied"`
	Results []AlertTuningResult `json:"results"`
}

// ApplyAlertTuning calls POST /api/v1/alert-history/tuning/apply.
func (c *Client) ApplyAlertTuning(ctx context.Context, items []AlertTuningChange, dryRun bool) (AlertTuningApplied, error) {
	var out AlertTuningApplied
	body := struct {
		Items  []AlertTuningChange `json:"items"`
		DryRun bool                `json:"dry_run,omitempty"`
	}{items, dryRun}
	err := c.do(ctx, http.MethodPost, "/api/v1/alert-history/tuning/apply", body, &out)
	return out, err
}

// AlertBacktestFiring is one time the rule would have fired.
type AlertBacktestFiring struct {
	At    time.Time  `json:"at"`
	Until *time.Time `json:"until,omitempty"`
	Peak  float64    `json:"peak"`
}

// AlertBacktestRun is one replay of a rule with one limit.
type AlertBacktestRun struct {
	AlertRuleLimit
	Count   int                   `json:"count"`
	Firings []AlertBacktestFiring `json:"firings"`
}

// AlertBacktestPoint is one reading of the chart series.
type AlertBacktestPoint struct {
	At    time.Time `json:"at"`
	Value float64   `json:"value"`
}

// AlertBacktest is the answer of GET /api/v1/apps/{name}/alerts/{id}/backtest.
type AlertBacktest struct {
	RuleID            string               `json:"rule_id"`
	Days              int                  `json:"days"`
	Testable          bool                 `json:"testable"`
	Reason            string               `json:"reason,omitempty"`
	AtLeast           bool                 `json:"at_least,omitempty"`
	ResolutionSeconds int                  `json:"resolution_seconds,omitempty"`
	From              time.Time            `json:"from"`
	To                time.Time            `json:"to"`
	Metric            string               `json:"metric,omitempty"`
	Comparator        string               `json:"comparator,omitempty"`
	Current           *AlertBacktestRun    `json:"current,omitempty"`
	Candidate         *AlertBacktestRun    `json:"candidate,omitempty"`
	Points            []AlertBacktestPoint `json:"points,omitempty"`
}

// AlertBacktestQuery picks the limit to test. A nil field keeps what the rule has now.
type AlertBacktestQuery struct {
	Threshold *float64
	For       *string
	Days      int
}

// BacktestAlertRule calls GET /api/v1/apps/{name}/alerts/{id}/backtest.
func (c *Client) BacktestAlertRule(ctx context.Context, app, ruleID string, q AlertBacktestQuery) (AlertBacktest, error) {
	v := url.Values{}
	if q.Threshold != nil {
		v.Set("threshold", strconv.FormatFloat(*q.Threshold, 'g', -1, 64))
	}
	if q.For != nil {
		v.Set("for", *q.For)
	}
	if q.Days > 0 {
		v.Set("days", strconv.Itoa(q.Days))
	}
	return getJSON[AlertBacktest](ctx, c, "/api/v1/apps/"+url.PathEscape(app)+"/alerts/"+url.PathEscape(ruleID)+"/backtest"+queryString(v))
}

// AlertSilencePreview says what a silence would cover.
type AlertSilencePreview struct {
	Rules     int    `json:"rules"`
	NeedsRoot bool   `json:"needs_root"`
	Allowed   bool   `json:"allowed"`
	Reason    string `json:"reason,omitempty"`
}

// PreviewAlertSilence calls GET /api/v1/alert-silences/preview. Labels are not part of the preview.
func (c *Client) PreviewAlertSilence(ctx context.Context, m SilenceMatchers) (AlertSilencePreview, error) {
	v := url.Values{"rule": m.RuleIDs, "app": m.Apps, "node": m.Nodes, "kind": m.Kinds, "severity": m.Severities, "metric": m.Metrics}
	return getJSON[AlertSilencePreview](ctx, c, "/api/v1/alert-silences/preview"+queryString(v))
}
