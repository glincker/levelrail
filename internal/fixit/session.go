package fixit

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/diagnose"
	"github.com/glincker/levelrail/internal/envsensitive"
)

// RepairStatus is where a repair session for a failed deploy stands.
type RepairStatus string

// RepairStatus values.
const (
	RepairOpen             RepairStatus = "open"
	RepairApplying         RepairStatus = "applying"
	RepairAwaitingApproval RepairStatus = "awaiting_approval"
	RepairVerifying        RepairStatus = "verifying"
	RepairFixed            RepairStatus = "fixed"
	RepairExhausted        RepairStatus = "exhausted"
	RepairClosed           RepairStatus = "closed"
)

// Outcomes of one repair attempt.
const (
	RepairAttemptPending      = "pending"
	RepairAttemptFixed        = "fixed"
	RepairAttemptStillFailing = "still_failing"
	RepairAttemptBlocked      = "blocked"
	RepairAttemptUnverified   = "unverified"
)

// Proposal kinds: an env edit, an app setting change, a plain redeploy, or text only.
const (
	ProposalEnv      = "env"
	ProposalConfig   = "config"
	ProposalRedeploy = "redeploy"
	ProposalManual   = "manual"
)

// Fields a config proposal may change.
const (
	FieldPort       = "port"
	FieldMemory     = "resources.memory_bytes"
	FieldHealthPath = "health.readiness.path"
	FieldEnvPrefix  = "env."
)

// RedeployProposalCode marks the always offered redeploy proposal.
const RedeployProposalCode = "REDEPLOY"

// Errors returned by session transitions.
var (
	ErrRepairNotOpen         = errors.New("fixit: the repair session is not waiting for an approval")
	ErrRepairCapReached      = errors.New("fixit: the repair attempt cap is reached")
	ErrRepairUnknownProposal = errors.New("fixit: unknown proposal")
	ErrRepairNotAppliable    = errors.New("fixit: this proposal is advice only and cannot be applied")
	ErrRepairWrongState      = errors.New("fixit: the repair session cannot do that now")
)

// RepairChange is one field a proposal would edit.
type RepairChange struct {
	Field      string `json:"field"`
	From       string `json:"from,omitempty"`
	To         string `json:"to,omitempty"`
	NeedsInput bool   `json:"needs_input,omitempty"`
	// FromHidden marks a current value withheld because it looks like a secret.
	FromHidden bool `json:"from_hidden,omitempty"`
}

// RepairProposal is one typed fix waiting for approval.
type RepairProposal struct {
	N           int            `json:"n"`
	Code        string         `json:"code"`
	Title       string         `json:"title"`
	Label       string         `json:"label"`
	Kind        string         `json:"kind"`
	Explanation string         `json:"explanation,omitempty"`
	Confidence  string         `json:"confidence,omitempty"`
	Hint        string         `json:"hint,omitempty"`
	Appliable   bool           `json:"appliable"`
	Changes     []RepairChange `json:"changes"`
}

// Fields lists the field names a proposal edits, never a value.
func (p RepairProposal) Fields() []string {
	// ref: 7b43dd1fe648
	out := make([]string, 0, len(p.Changes))
	for _, c := range p.Changes {
		out = append(out, c.Field)
	}
	return out
}

// RepairAttempt is one approved proposal and what came of it.
type RepairAttempt struct {
	N          int        `json:"n"`
	Proposal   int        `json:"proposal"`
	Label      string     `json:"label"`
	Fields     []string   `json:"fields"`
	Actor      string     `json:"actor"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	DeployID   string     `json:"deploy_id,omitempty"`
	ApprovalID string     `json:"approval_id,omitempty"`
	Outcome    string     `json:"outcome"`
	Detail     string     `json:"detail,omitempty"`
}

// RepairSession is the repair of one failed deploy, across its attempts.
type RepairSession struct {
	ID             string           `json:"id"`
	App            string           `json:"app"`
	FailedDeployID string           `json:"failed_deploy_id"`
	CurrentDeploy  string           `json:"current_deploy_id"`
	Status         RepairStatus     `json:"status"`
	Detail         string           `json:"detail,omitempty"`
	MaxAttempts    int              `json:"max_attempts"`
	Proposals      []RepairProposal `json:"proposals"`
	Attempts       []RepairAttempt  `json:"attempts"`
	// PriorAttempts are those earlier sessions spent on the same chain of failures.
	PriorAttempts int       `json:"prior_attempts,omitempty"`
	CreatedBy     string    `json:"created_by"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
	// Rev guards concurrent writes and binds an approval to what was read; the store owns it.
	Rev int `json:"rev"`
}

// Covers reports whether deployID belongs to this session's chain of deploys.
func (s *RepairSession) Covers(deployID string) bool {
	if deployID == "" {
		return false
	}
	if s.FailedDeployID == deployID || s.CurrentDeploy == deployID {
		return true
	}
	return slices.ContainsFunc(s.Attempts, func(a RepairAttempt) bool { return a.DeployID == deployID })
}

// Active reports whether the session can still change on its own or by approval.
func (s *RepairSession) Active() bool {
	switch s.Status {
	case RepairOpen, RepairApplying, RepairAwaitingApproval, RepairVerifying:
		return true
	}
	return false
}

// SetProposals replaces the proposals, numbering them from 1.
func (s *RepairSession) SetProposals(p []RepairProposal) {
	for i := range p {
		p[i].N = i + 1
	}
	s.Proposals = p
}

// Proposal returns proposal n.
func (s *RepairSession) Proposal(n int) (RepairProposal, bool) {
	for _, p := range s.Proposals {
		if p.N == n {
			return p, true
		}
	}
	return RepairProposal{}, false
}

// Used counts the attempts held against the cap.
func (s *RepairSession) Used() int { return s.PriorAttempts + len(s.Attempts) }

// Exhaust ends a session whose failure chain has no attempts left.
func (s *RepairSession) Exhaust(limit int) {
	s.MaxAttempts, s.Status = limit, RepairExhausted
	s.Detail = fmt.Sprintf("all %d attempts for this chain of failed deploys are used", limit)
}

// Last returns the newest attempt, or nil.
func (s *RepairSession) Last() *RepairAttempt {
	if len(s.Attempts) == 0 {
		return nil
	}
	return &s.Attempts[len(s.Attempts)-1]
}

// Begin approves proposal n and records a pending attempt against the cap.
func (s *RepairSession) Begin(n int, actor string, limit int, now time.Time) (RepairProposal, error) {
	s.MaxAttempts = limit
	if s.Status == RepairExhausted || s.Used() >= limit {
		return RepairProposal{}, ErrRepairCapReached
	}
	if s.Status != RepairOpen {
		return RepairProposal{}, ErrRepairNotOpen
	}
	p, ok := s.Proposal(n)
	if !ok {
		return RepairProposal{}, ErrRepairUnknownProposal
	}
	if !p.Appliable {
		return RepairProposal{}, ErrRepairNotAppliable
	}
	s.Attempts = append(s.Attempts, RepairAttempt{
		N: len(s.Attempts) + 1, Proposal: n, Label: p.Label, Fields: p.Fields(),
		Actor: actor, StartedAt: now, Outcome: RepairAttemptPending,
	})
	s.Status, s.Detail, s.UpdatedAt = RepairApplying, "applying the approved change", now
	return p, nil
}

// Abort drops the pending attempt when nothing was changed, so it costs nothing.
func (s *RepairSession) Abort(detail string, now time.Time) error {
	if s.Status != RepairApplying || len(s.Attempts) == 0 {
		return ErrRepairWrongState
	}
	s.Attempts = s.Attempts[:len(s.Attempts)-1]
	s.Status, s.Detail, s.UpdatedAt = RepairOpen, detail, now
	return nil
}

// Redeployed records the deploy that will prove or disprove the attempt.
func (s *RepairSession) Redeployed(deployID string, now time.Time) error {
	a := s.Last()
	if a == nil || (s.Status != RepairApplying && s.Status != RepairAwaitingApproval) {
		return ErrRepairWrongState
	}
	a.DeployID = deployID
	s.Status, s.Detail, s.UpdatedAt = RepairVerifying, "waiting for the new release to become healthy", now
	return nil
}

// HeldForApproval records that the redeploy waits for a deploy approval.
func (s *RepairSession) HeldForApproval(approvalID string, now time.Time) error {
	a := s.Last()
	if a == nil || s.Status != RepairApplying {
		return ErrRepairWrongState
	}
	a.ApprovalID = approvalID
	s.Status, s.Detail, s.UpdatedAt = RepairAwaitingApproval, "the change is saved; the redeploy waits for a deploy approval", now
	return nil
}

// Fixed closes the pending attempt and the session as repaired.
func (s *RepairSession) Fixed(detail string, now time.Time) error {
	if s.Status != RepairVerifying || s.Last() == nil {
		return ErrRepairWrongState
	}
	s.finishLast(RepairAttemptFixed, detail, now)
	s.Status, s.Detail, s.UpdatedAt = RepairFixed, detail, now
	return nil
}

// NotFixed closes the pending attempt as outcome and reopens or exhausts the
// session. nextDeploy, when set, is the failed deploy to propose fixes for next.
func (s *RepairSession) NotFixed(outcome, detail, nextDeploy string, limit int, now time.Time) error {
	if s.Last() == nil || (s.Status != RepairApplying && s.Status != RepairAwaitingApproval && s.Status != RepairVerifying) {
		return ErrRepairWrongState
	}
	s.finishLast(outcome, detail, now)
	if nextDeploy != "" {
		s.CurrentDeploy = nextDeploy
	}
	s.MaxAttempts, s.UpdatedAt = limit, now
	if s.Used() >= limit {
		s.Status = RepairExhausted
		s.Detail = fmt.Sprintf("not fixed after %d of %d attempts: %s", s.Used(), limit, detail)
		return nil
	}
	s.Status, s.Detail = RepairOpen, "not fixed: "+detail
	return nil
}

func (s *RepairSession) finishLast(outcome, detail string, now time.Time) {
	a := s.Last()
	a.Outcome, a.Detail = outcome, detail
	at := now
	a.FinishedAt = &at
}

// Close ends a session that nobody is in the middle of applying.
func (s *RepairSession) Close(now time.Time) error {
	switch s.Status {
	case RepairApplying, RepairFixed, RepairClosed:
		return ErrRepairWrongState
	}
	if a := s.Last(); a != nil && a.Outcome == RepairAttemptPending {
		s.finishLast(RepairAttemptUnverified, "closed before the result was known", now)
	}
	s.Status, s.Detail, s.UpdatedAt = RepairClosed, "closed", now
	return nil
}

// Reopen revives a closed or exhausted session; used attempts still count.
func (s *RepairSession) Reopen(limit int, now time.Time) {
	if s.Status != RepairClosed && s.Status != RepairExhausted {
		return
	}
	s.MaxAttempts, s.UpdatedAt = limit, now
	if s.Used() >= limit {
		s.Status = RepairExhausted
		s.Detail = fmt.Sprintf("all %d attempts are used", limit)
		return
	}
	s.Status, s.Detail = RepairOpen, ""
}

// Verdict is what an observation of the repair deploy means.
type Verdict string

// Verdict values.
const (
	VerdictWait         Verdict = "wait"
	VerdictFixed        Verdict = "fixed"
	VerdictStillFailing Verdict = "still_failing"
	VerdictUnverified   Verdict = "unverified"
)

// Deploy outcomes an observation may carry.
const (
	ObservedHealthy    = "healthy"
	ObservedInProgress = "in_progress"
	ObservedBlocked    = "blocked"
	ObservedSuperseded = "superseded"
)

// Observation is the live state of the repair deploy.
type Observation struct {
	Outcome string
	Reason  string
	// Newest is false once a later deploy replaced this one.
	Newest bool
	// AppHealthy is true when every app condition passes right now.
	AppHealthy bool
	// SinceFinish is how long ago the deploy finished, zero while it runs.
	SinceFinish time.Duration
	// Elapsed is how long ago the attempt started.
	Elapsed time.Duration
}

// VerifyLimits bounds verification.
type VerifyLimits struct {
	// Settle is how long a release must stay healthy before it counts.
	Settle time.Duration
	// Timeout is how long a release may take to become healthy.
	Timeout time.Duration
}

// Judge reports fixed only for the newest release that is healthy and has stayed so.
func Judge(o Observation, l VerifyLimits) (Verdict, string) {
	if !o.Newest || o.Outcome == ObservedSuperseded {
		return VerdictUnverified, "a newer deploy replaced the repair deploy, so its result cannot be verified"
	}
	switch o.Outcome {
	case ObservedHealthy:
		if o.AppHealthy {
			if o.SinceFinish >= l.Settle {
				return VerdictFixed, "the new release is healthy"
			}
			return VerdictWait, "the new release is up; confirming it stays healthy"
		}
		if o.Elapsed < l.Timeout {
			return VerdictWait, "the release is up but the app is not healthy yet"
		}
		return VerdictStillFailing, "the release is up but the app did not become healthy in time"
	case ObservedBlocked:
		return VerdictWait, "the redeploy is held and has not run yet"
	case ObservedInProgress:
		if o.Elapsed < l.Timeout {
			return VerdictWait, "waiting for the new release to become healthy"
		}
		return VerdictStillFailing, "the new release did not become healthy in time"
	}
	reason := strings.TrimSpace(o.Reason)
	if reason == "" {
		reason = "the repair deploy ended as " + o.Outcome
	}
	return VerdictStillFailing, reason
}

// ProposalsFromCauses turns diagnosed causes into proposals, ending with a plain
// redeploy. clean masks secrets in free text; no secret-looking value is kept.
func ProposalsFromCauses(causes []diagnose.Cause, clean func(string) string) []RepairProposal {
	if clean == nil {
		clean = func(s string) string { return s }
	}
	var out []RepairProposal
	for _, c := range causes {
		for _, f := range c.Fixes {
			p := RepairProposal{
				Code: c.Code, Title: clean(c.Title), Label: clean(f.Label), Hint: clean(f.Hint),
				Explanation: clean(c.Explanation), Confidence: c.Confidence, Changes: []RepairChange{},
			}
			env, config, other := false, false, false
			for _, ch := range f.Changes {
				switch {
				case strings.HasPrefix(ch.Field, FieldEnvPrefix):
					env = true
				case ch.Field == FieldPort || ch.Field == FieldMemory || ch.Field == FieldHealthPath:
					config = true
				default:
					other = true
				}
				p.Changes = append(p.Changes, redactChange(ch, clean))
			}
			p.Appliable = f.Kind != diagnose.FixManual && !other && (env || config)
			switch {
			case !p.Appliable:
				p.Kind = ProposalManual
			case config:
				p.Kind = ProposalConfig
			default:
				p.Kind = ProposalEnv
			}
			out = append(out, p)
		}
	}
	out = append(out, RepairProposal{
		Code: RedeployProposalCode, Title: "Try the deploy again", Label: "Redeploy without changing anything",
		Kind: ProposalRedeploy, Appliable: true, Changes: []RepairChange{},
	})
	return out
}

func redactChange(ch diagnose.Change, clean func(string) string) RepairChange {
	out := RepairChange{Field: ch.Field, From: ch.From, To: ch.To, NeedsInput: ch.NeedsInput}
	key, isEnv := strings.CutPrefix(ch.Field, FieldEnvPrefix)
	if !isEnv {
		out.From, out.To = clean(out.From), clean(out.To)
		return out
	}
	if out.From != "" && (envsensitive.Name(key) || envsensitive.Value(key, out.From) || clean(out.From) != out.From) {
		out.From, out.FromHidden = "", true
	}
	if out.To != "" && (envsensitive.Name(key) || envsensitive.Value(key, out.To) || clean(out.To) != out.To) {
		out.To, out.NeedsInput = "", true
	}
	return out
}
