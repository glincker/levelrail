package oncall

import (
	"errors"
	"slices"
	"strings"
	"time"
)

// Verdicts: whether a page raised during a span gets to someone.
const (
	VerdictReaches = "reaches"
	VerdictLate    = "late"
	VerdictNobody  = "nobody"
)

// Issue codes reported by Check.
const (
	IssueEmptyRotation   = "empty_rotation"
	IssueNoSteps         = "no_steps"
	IssueNoNext          = "no_next"
	IssuePersonRemoved   = "person_removed"
	IssuePersonUnknown   = "person_unknown"
	IssueNoChannel       = "no_channel"
	IssueChannelMissing  = "channel_missing"
	IssueChannelDisabled = "channel_disabled"
	IssueChannelFailing  = "channel_failing"
)

// userIDPrefix tells a stored account id from a name typed by hand.
const userIDPrefix = "user_"

// ChannelState is what Check knows about one notification channel, never its target.
type ChannelState struct {
	Name    string
	Enabled bool
	Failing bool
}

// Directory is the people and channels a schedule is checked against.
type Directory struct {
	people   map[string]bool
	Channels map[string]ChannelState
}

// NewDirectory builds an empty directory.
func NewDirectory() Directory {
	// ref: 4b47c75d05b5
	return Directory{people: map[string]bool{}, Channels: map[string]ChannelState{}}
}

// AddPerson records every value a rotation may store for one account.
func (d Directory) AddPerson(values ...string) {
	for _, v := range values {
		if v != "" {
			d.people[strings.ToLower(v)] = true
		}
	}
}

// Issue is one thing wrong in a span. A warning does not stop delivery.
type Issue struct {
	Code      string `json:"code"`
	Step      int    `json:"step,omitempty"`
	UserID    string `json:"user_id,omitempty"`
	ChannelID string `json:"channel_id,omitempty"`
	Channel   string `json:"channel,omitempty"`
	Warning   bool   `json:"warning,omitempty"`
}

// Span is a time range in which the same person is on call with the same problems.
type Span struct {
	From     time.Time `json:"from"`
	Until    time.Time `json:"until"`
	UserID   string    `json:"user_id,omitempty"`
	Override bool      `json:"override,omitempty"`
	Verdict  string    `json:"verdict"`
	Issues   []Issue   `json:"issues"`
}

// Report is one schedule's verdict; Spans lists only the ranges with a problem.
type Report struct {
	ScheduleID string    `json:"schedule_id"`
	Schedule   string    `json:"schedule"`
	Verdict    string    `json:"verdict"`
	From       time.Time `json:"from"`
	Until      time.Time `json:"until"`
	Spans      []Span    `json:"spans"`
}

// Check walks every handoff and override between from and until and follows each step to its channel.
func Check(s Schedule, d Directory, from, until time.Time) (Report, error) {
	out := Report{ScheduleID: s.ID, Schedule: s.Name, Verdict: VerdictReaches, From: from, Until: until, Spans: []Span{}}
	cuts, err := s.boundaries(from, until)
	if err != nil {
		return out, err
	}
	var all []Span
	for i := 0; i+1 < len(cuts); i++ {
		sp, err := s.checkAt(d, cuts[i])
		if err != nil {
			return out, err
		}
		sp.Until = cuts[i+1]
		if n := len(all); n > 0 && all[n-1].UserID == sp.UserID && all[n-1].Override == sp.Override &&
			all[n-1].Verdict == sp.Verdict && slices.Equal(all[n-1].Issues, sp.Issues) {
			all[n-1].Until = sp.Until
			continue
		}
		all = append(all, sp)
	}
	for _, sp := range all {
		if verdictRank(sp.Verdict) > verdictRank(out.Verdict) {
			out.Verdict = sp.Verdict
		}
		if len(sp.Issues) > 0 {
			out.Spans = append(out.Spans, sp)
		}
	}
	return out, nil
}

func verdictRank(v string) int {
	switch v {
	case VerdictNobody:
		return 2
	case VerdictLate:
		return 1
	}
	return 0
}

// boundaries splits at local handoff times so a clock change never shifts a span.
func (s Schedule) boundaries(from, until time.Time) ([]time.Time, error) {
	loc, err := time.LoadLocation(s.Timezone)
	if err != nil {
		return nil, err
	}
	hh, mm, err := parseClock(s.HandoffTime)
	if err != nil {
		return nil, err
	}
	cuts := []time.Time{from, until}
	add := func(t time.Time) {
		if t.After(from) && t.Before(until) {
			cuts = append(cuts, t.UTC())
		}
	}
	local := from.In(loc)
	for d := time.Date(local.Year(), local.Month(), local.Day(), 12, 0, 0, 0, time.UTC); ; d = d.AddDate(0, 0, 1) {
		t := time.Date(d.Year(), d.Month(), d.Day(), hh, mm, 0, 0, loc)
		if !t.Before(until) {
			break
		}
		if s.Handoff == HandoffWeekly && int(d.Weekday()) != s.HandoffWeekday {
			continue
		}
		add(t)
	}
	for _, o := range s.Overrides {
		add(o.StartsAt)
		add(o.EndsAt)
	}
	slices.SortFunc(cuts, time.Time.Compare)
	return slices.CompactFunc(cuts, time.Time.Equal), nil
}

func (s Schedule) checkAt(d Directory, at time.Time) (Span, error) {
	sp := Span{From: at, Verdict: VerdictNobody, Issues: []Issue{}}
	who, err := s.WhoIsOn(at)
	if errors.Is(err, ErrNoMembers) {
		sp.Issues = append(sp.Issues, Issue{Code: IssueEmptyRotation})
		return sp, nil
	}
	if err != nil {
		return sp, err
	}
	sp.UserID, sp.Override = who.UserID, who.Override
	if len(s.Steps) == 0 {
		sp.Issues = append(sp.Issues, Issue{Code: IssueNoSteps})
		return sp, nil
	}
	first := -1
	for i, st := range s.Steps {
		ok := s.checkStep(d, who, st, i+1, &sp)
		if ok && first < 0 {
			first = i
		}
	}
	switch {
	case first == 0:
		sp.Verdict = VerdictReaches
	case first > 0:
		sp.Verdict = VerdictLate
	}
	return sp, nil
}

// checkStep mirrors how escalate picks the channel, and reports whether the step would be delivered to someone.
func (s Schedule) checkStep(d Directory, who Who, st Step, step int, sp *Span) bool {
	user, channel := who.UserID, who.ChannelID
	switch st.Target {
	case TargetNext:
		user, channel = who.Next.UserID, who.Next.ChannelID
		if who.Next.UserID == "" {
			sp.Issues = append(sp.Issues, Issue{Code: IssueNoNext, Step: step, Warning: true})
		}
	case TargetChannel:
		user, channel = "", st.ChannelID
	}
	ok := true
	if user != "" && !d.people[strings.ToLower(user)] {
		if strings.HasPrefix(user, userIDPrefix) {
			sp.Issues = append(sp.Issues, Issue{Code: IssuePersonRemoved, Step: step, UserID: user})
			ok = false
		} else {
			sp.Issues = append(sp.Issues, Issue{Code: IssuePersonUnknown, Step: step, UserID: user, Warning: true})
		}
	}
	if channel == "" {
		channel = s.DefaultChannelID
	}
	if channel == "" {
		sp.Issues = append(sp.Issues, Issue{Code: IssueNoChannel, Step: step, UserID: user})
		return false
	}
	c, found := d.Channels[channel]
	issue := Issue{Step: step, ChannelID: channel, Channel: c.Name}
	switch {
	case !found:
		issue.Code = IssueChannelMissing
	case !c.Enabled:
		issue.Code = IssueChannelDisabled
	case c.Failing:
		issue.Code, issue.Warning = IssueChannelFailing, true
	default:
		return ok
	}
	sp.Issues = append(sp.Issues, issue)
	return ok && issue.Warning
}
