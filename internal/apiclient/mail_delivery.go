package apiclient

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/mailrecords"
)

// MailStuckMessage is one stuck message, metadata only.
type MailStuckMessage struct {
	ID          int64     `json:"id"`
	Domain      string    `json:"domain"`
	Cause       string    `json:"cause"`
	Attempts    int       `json:"attempts"`
	Queued      time.Time `json:"queued"`
	NextAttempt time.Time `json:"next_attempt"`
	Hold        bool      `json:"hold"`
	LastTry     bool      `json:"last_try"`
	Answer      string    `json:"answer"`
}

// MailDomainCount is how many stuck messages go to one receiving domain.
type MailDomainCount struct {
	Domain string `json:"domain"`
	Count  int    `json:"count"`
}

// MailCauseGroup is every stuck message with the same cause.
type MailCauseGroup struct {
	Cause    string             `json:"cause"`
	Action   string             `json:"action"`
	Summary  string             `json:"summary"`
	NextStep string             `json:"next_step"`
	Count    int                `json:"count"`
	Held     int                `json:"held"`
	LastTry  int                `json:"last_try"`
	Oldest   time.Time          `json:"oldest"`
	Domains  []MailDomainCount  `json:"domains"`
	Messages []MailStuckMessage `json:"messages"`
	RetryAt  *time.Time         `json:"retry_at,omitempty"`
}

// MailDeliveryQueue is the queue in numbers and grouped by cause.
type MailDeliveryQueue struct {
	Total     int              `json:"total"`
	Stuck     int              `json:"stuck"`
	Held      int              `json:"held"`
	Sending   int              `json:"sending"`
	Truncated bool             `json:"truncated"`
	Groups    []MailCauseGroup `json:"groups"`
}

// MailDeliveryCheckItem is one check; Set is the exact value to put in place and Where the place.
type MailDeliveryCheckItem struct {
	ID      string `json:"id"`
	Target  string `json:"target"`
	Status  string `json:"status"`
	Message string `json:"message"`
	Value   string `json:"value,omitempty"`
	Set     string `json:"set,omitempty"`
	Where   string `json:"where,omitempty"`
}

// MailDNSFix is a mail DNS plan limited to the records that are wrong.
type MailDNSFix struct {
	mailrecords.Spec
	Only []string `json:"only"`
}

// MailDeliveryCheck is the result of one delivery check.
type MailDeliveryCheck struct {
	App       string                  `json:"app,omitempty"`
	CheckedAt time.Time               `json:"checked_at"`
	Checks    []MailDeliveryCheckItem `json:"checks"`
	Fixes     []MailDNSFix            `json:"fixes"`
	Partial   bool                    `json:"partial"`
}

// MailDeliveryFollow says what became of messages that were sent again.
type MailDeliveryFollow struct {
	Asked   int `json:"asked"`
	Left    int `json:"left"`
	Sending int `json:"sending"`
	Waiting int `json:"waiting"`
	Failed  int `json:"failed"`
}

// MailDelivery is the queue grouped by cause.
type MailDelivery struct {
	App                string                  `json:"app"`
	Queue              MailDeliveryQueue       `json:"queue"`
	Check              *MailDeliveryCheck      `json:"check"`
	Broken             []MailDeliveryCheckItem `json:"broken"`
	CanAct             bool                    `json:"can_act"`
	RetryWindowMinutes int                     `json:"retry_window_minutes"`
	Follow             *MailDeliveryFollow     `json:"follow,omitempty"`
}

// MailQueueRetryRequest asks for a delivery attempt now for one cause.
type MailQueueRetryRequest struct {
	App            string  `json:"app,omitempty"`
	Cause          string  `json:"cause"`
	IDs            []int64 `json:"ids,omitempty"`
	SenderDomain   string  `json:"sender_domain,omitempty"`
	IncludeLastTry bool    `json:"include_last_try,omitempty"`
}

// MailQueueRetryResult says which messages are sent again.
type MailQueueRetryResult struct {
	App            string    `json:"app"`
	Cause          string    `json:"cause"`
	Changed        int       `json:"changed"`
	IDs            []int64   `json:"ids"`
	SkippedHeld    int       `json:"skipped_held"`
	SkippedLastTry int       `json:"skipped_last_try"`
	SkippedChanged int       `json:"skipped_changed"`
	SkippedRecent  int       `json:"skipped_recent"`
	RetryAt        time.Time `json:"retry_at"`
}

// MailQueueDropRequest plans (DryRun) or confirms (PlanHash) giving up on messages.
type MailQueueDropRequest struct {
	App      string       `json:"app,omitempty"`
	IDs      []int64      `json:"ids"`
	DryRun   bool         `json:"dry_run,omitempty"`
	PlanHash string       `json:"plan_hash,omitempty"`
	StepUp   *StepUpProof `json:"step_up,omitempty"`
}

// MailQueueDropResult is the plan, and after a confirmed call what was given up.
type MailQueueDropResult struct {
	App      string             `json:"app"`
	DryRun   bool               `json:"dry_run"`
	Count    int                `json:"count"`
	Held     int                `json:"held"`
	Skipped  int                `json:"skipped"`
	Messages []MailStuckMessage `json:"messages"`
	PlanHash string             `json:"plan_hash"`
	Changed  int                `json:"changed"`
}

// MailDelivery calls GET /api/v1/mail/delivery; ids adds what became of those messages.
func (c *Client) MailDelivery(ctx context.Context, app string, ids []int64) (MailDelivery, error) {
	// ref: 707eac6ae99f
	q := url.Values{}
	if app != "" {
		q.Set("app", app)
	}
	if len(ids) > 0 {
		parts := make([]string, len(ids))
		for i, id := range ids {
			parts[i] = strconv.FormatInt(id, 10)
		}
		q.Set("ids", strings.Join(parts, ","))
	}
	path := "/api/v1/mail/delivery"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return getJSON[MailDelivery](ctx, c, path)
}

// CheckMailDelivery calls POST /api/v1/mail/delivery/check.
func (c *Client) CheckMailDelivery(ctx context.Context, app string) (MailDeliveryCheck, error) {
	var out MailDeliveryCheck
	return out, c.do(ctx, http.MethodPost, "/api/v1/mail/delivery/check", map[string]string{"app": app}, &out)
}

// RetryMailQueue calls POST /api/v1/mail/queue/retry.
func (c *Client) RetryMailQueue(ctx context.Context, req MailQueueRetryRequest) (MailQueueRetryResult, error) {
	var out MailQueueRetryResult
	return out, c.do(ctx, http.MethodPost, "/api/v1/mail/queue/retry", req, &out)
}

// DropMailQueue calls POST /api/v1/mail/queue/drop.
func (c *Client) DropMailQueue(ctx context.Context, req MailQueueDropRequest) (MailQueueDropResult, error) {
	var out MailQueueDropResult
	return out, c.do(ctx, http.MethodPost, "/api/v1/mail/queue/drop", req, &out)
}
