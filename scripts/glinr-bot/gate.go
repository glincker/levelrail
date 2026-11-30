package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
)

// State labels the bot owns. Exactly one is set at a time.
const (
	StateNeedsAuthor = "state/needs-author"
	StateNeedsReview = "state/needs-review"
	StateReady       = "state/ready"
	StateBlocked     = "state/blocked"
)

var stateLabels = []string{StateNeedsAuthor, StateNeedsReview, StateReady, StateBlocked}

// GatePolicy lists check names by role. Unlisted checks count as advisory.
type GatePolicy struct {
	Required []string `yaml:"required"`
	Advisory []string `yaml:"advisory"`
	MaxRows  int      `yaml:"max_rows"`
	// RequiredAppID is the app that must own a required check, so a fork job with the same name cannot stand in.
	RequiredAppID int64 `yaml:"required_app_id"`
}

// githubActionsAppID is the app behind workflow check runs.
const githubActionsAppID int64 = 15368

// CheckRun is the slice of a check run the gate reads.
type CheckRun struct {
	Name       string
	Status     string
	Conclusion string
	URL        string
	AppID      int64
	// CompletedAt is RFC 3339 and empty while the run is in progress, which counts as the newest.
	CompletedAt string
}

// Check groups.
const (
	groupRequired = "required"
	groupAdvisory = "advisory"
	groupSkipped  = "skipped"
)

// GateRow is one rendered line of the verdict table.
type GateRow struct {
	Group  string
	Name   string
	Result string
	URL    string
}

// GateReport is the aggregated verdict over a head commit's check runs.
type GateReport struct {
	Rows            []GateRow
	RequiredFailed  []string
	RequiredPending []string
}

// BuildGate classifies check runs. A duplicate name keeps the run that
// completed last, since reruns add newer runs in no fixed order. A required
// name only counts when the trusted app owns the run.
func BuildGate(gp GatePolicy, runs []CheckRun) GateReport {
	wantApp := gp.RequiredAppID
	if wantApp == 0 {
		wantApp = githubActionsAppID
	}
	latest := map[string]CheckRun{}
	var order []string
	for _, r := range runs {
		key := r.Name
		if contains(gp.Required, r.Name) && r.AppID != wantApp {
			key = r.Name + " (untrusted source)"
		}
		prev, ok := latest[key]
		if !ok {
			order = append(order, key)
		}
		if !ok || !newerRun(prev, r) {
			latest[key] = r
		}
	}
	var rep GateReport
	seen := map[string]bool{}
	for _, name := range order {
		r := latest[name]
		seen[name] = true
		row := GateRow{Name: name, Result: runResult(r), URL: r.URL, Group: groupAdvisory}
		switch {
		case r.Conclusion == "skipped" || r.Conclusion == "neutral":
			row.Group = groupSkipped
		case contains(gp.Required, name):
			row.Group = groupRequired
			switch row.Result {
			case "fail":
				rep.RequiredFailed = append(rep.RequiredFailed, name)
			case "pending":
				rep.RequiredPending = append(rep.RequiredPending, name)
			}
		}
		rep.Rows = append(rep.Rows, row)
	}
	for _, name := range gp.Required {
		if !seen[name] {
			rep.RequiredPending = append(rep.RequiredPending, name)
			rep.Rows = append(rep.Rows, GateRow{Group: groupRequired, Name: name, Result: "pending"})
		}
	}
	sort.SliceStable(rep.Rows, func(i, j int) bool { return groupRank(rep.Rows[i].Group) < groupRank(rep.Rows[j].Group) })
	return rep
}

// newerRun reports whether prev completed after next; an empty time is still running and wins.
func newerRun(prev, next CheckRun) bool {
	if next.CompletedAt == "" {
		return false
	}
	if prev.CompletedAt == "" {
		return true
	}
	return prev.CompletedAt > next.CompletedAt
}

func groupRank(g string) int {
	switch g {
	case groupRequired:
		return 0
	case groupAdvisory:
		return 1
	}
	return 2
}

func runResult(r CheckRun) string {
	if r.Status != "completed" {
		return "pending"
	}
	switch r.Conclusion {
	case "success":
		return "pass"
	case "skipped", "neutral":
		return "skipped"
	}
	return "fail"
}

// StateInput is everything the label decision reads.
type StateInput struct {
	Blocked       bool
	Draft         bool
	RequiredFail  bool
	RequiredWait  bool
	HumanApproved bool
	RuleApproves  bool
}

// DecideState maps the inputs to one state label. Empty means keep the
// current label, because the gate has not settled yet.
func DecideState(in StateInput) string {
	switch {
	case in.Blocked:
		return StateBlocked
	case in.RequiredFail:
		return StateNeedsAuthor
	case in.Draft, in.RequiredWait:
		return ""
	case in.HumanApproved || in.RuleApproves:
		return StateReady
	}
	return StateNeedsReview
}

// nextSteps tells the author what to do, in order of urgency.
func nextSteps(rep GateReport, state string) []string {
	var steps []string
	for _, n := range rep.RequiredFailed {
		steps = append(steps, "Fix the failing required check: "+escapeMD(n)+".")
	}
	if len(rep.RequiredPending) > 0 {
		steps = append(steps, "Wait for required checks: "+escapeMD(strings.Join(rep.RequiredPending, ", "))+".")
	}
	switch state {
	case StateBlocked:
		steps = append(steps, "Remove the blocking label or finish the work when ready.")
	case StateNeedsReview:
		steps = append(steps, "Checks are green. A maintainer review is next.")
	case StateReady:
		steps = append(steps, "Nothing left for the author. Ready for a maintainer to merge.")
	}
	return steps
}

// renderGate returns the verdict section appended to the single bot comment.
func renderGate(rep GateReport, state string, maxRows int) string {
	var b strings.Builder
	b.WriteString("\n#### Checks (shadow, nothing is enforced)\n\n")
	if len(rep.Rows) == 0 {
		b.WriteString("No check runs reported yet.\n")
	} else {
		b.WriteString("| Group | Check | Result |\n| --- | --- | --- |\n")
		for i, r := range rep.Rows {
			if maxRows > 0 && i >= maxRows {
				fmt.Fprintf(&b, "| | and %d more | |\n", len(rep.Rows)-i)
				break
			}
			name := escapeMD(r.Name)
			if link := safeGitHubURL(r.URL); link != "" {
				name = "[" + name + "](" + link + ")"
			}
			fmt.Fprintf(&b, "| %s | %s | %s |\n", r.Group, name, r.Result)
		}
	}
	if state != "" {
		fmt.Fprintf(&b, "\nState: `%s`\n", state)
	}
	if steps := nextSteps(rep, state); len(steps) > 0 {
		b.WriteString("\nNext steps:\n")
		for _, s := range steps {
			b.WriteString("- " + s + "\n")
		}
	}
	return b.String()
}

// escapeMD neutralizes markdown, mentions and HTML in text a check run controls.
func escapeMD(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	var b strings.Builder
	for _, r := range s {
		if strings.ContainsRune("\\|[]()@`<>*_~!#&", r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// safeGitHubURL returns u only when it is a plain https://github.com/ link.
func safeGitHubURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host != "github.com" || u.User != nil || !strings.HasPrefix(raw, "https://github.com/") {
		return ""
	}
	return strings.NewReplacer("(", "%28", ")", "%29", "|", "%7C", " ", "%20", "<", "%3C", ">", "%3E").Replace(u.String())
}

// loadChecks reads check runs for the head SHA through the API only.
func loadChecks(ctx context.Context, c *client, repo, sha string) ([]CheckRun, error) {
	var out struct {
		CheckRuns []struct {
			Name        string `json:"name"`
			Status      string `json:"status"`
			Conclusion  string `json:"conclusion"`
			HTMLURL     string `json:"html_url"`
			CompletedAt string `json:"completed_at"`
			App         struct {
				ID int64 `json:"id"`
			} `json:"app"`
		} `json:"check_runs"`
	}
	if err := c.do(ctx, http.MethodGet, "/repos/"+repo+"/commits/"+sha+"/check-runs?per_page=100", nil, &out); err != nil {
		return nil, err
	}
	runs := make([]CheckRun, 0, len(out.CheckRuns))
	for _, r := range out.CheckRuns {
		runs = append(runs, CheckRun{Name: r.Name, Status: r.Status, Conclusion: r.Conclusion, URL: r.HTMLURL, AppID: r.App.ID, CompletedAt: r.CompletedAt})
	}
	return runs, nil
}

// trustedAssociation limits approvals to people with a standing in the repo.
func trustedAssociation(a string) bool {
	return a == "OWNER" || a == "MEMBER" || a == "COLLABORATOR"
}

// humanApproved reports an approval of the head commit by a non-bot repo owner, member or collaborator.
func humanApproved(ctx context.Context, c *client, repo, pr, sha string) bool {
	reviews, err := pages[struct {
		State             string `json:"state"`
		CommitID          string `json:"commit_id"`
		AuthorAssociation string `json:"author_association"`
		User              struct {
			Login string `json:"login"`
		} `json:"user"`
	}](ctx, c, "/repos/"+repo+"/pulls/"+pr+"/reviews")
	if err != nil {
		return false
	}
	for _, r := range reviews {
		if r.State == "APPROVED" && r.CommitID == sha && !strings.HasSuffix(r.User.Login, "[bot]") && trustedAssociation(r.AuthorAssociation) {
			return true
		}
	}
	return false
}

// syncStateLabel sets the wanted state label and drops the other state
// labels. Fork PRs are labeled through the API only, no head code runs.
func syncStateLabel(ctx context.Context, c *client, repo, pr string, current []string, want string) error {
	if want == "" {
		return nil
	}
	for _, l := range stateLabels {
		if l != want && contains(current, l) {
			if err := c.do(ctx, http.MethodDelete, "/repos/"+repo+"/issues/"+pr+"/labels/"+url.PathEscape(l), nil, nil); err != nil {
				return err
			}
		}
	}
	if contains(current, want) {
		return nil
	}
	return c.do(ctx, http.MethodPost, "/repos/"+repo+"/issues/"+pr+"/labels", map[string][]string{"labels": {want}}, nil)
}

func ruleApproves(v Verdict) bool {
	return v.Rule != "" && allPass(v.Gates) && contains(v.Actions, ActionApprove)
}

func blockedBy(p Policy, pr PR) bool {
	for _, l := range pr.Labels {
		if contains(p.BlockLabels, l) {
			return true
		}
	}
	return false
}
