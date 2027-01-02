package api

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/agentundo"
	"github.com/glincker/levelrail/internal/store"
)

const (
	envAgentSessionGap     = "APP_AGENT_SESSION_GAP"
	defaultAgentSessionGap = 30 * time.Minute

	reversalExact        = "exact"
	reversalRestorePoint = "restore point"
	reversalNone         = "none"
)

type agentSessionStep struct {
	CreatedAt string `json:"created_at"`
	Method    string `json:"method"`
	Path      string `json:"path"`
	Risk      string `json:"risk,omitempty"`
	Reversal  string `json:"reversal"`
	// Command is the CLI arguments that reverse the step, without the program name.
	Command string `json:"command,omitempty"`
	Note    string `json:"note,omitempty"`
	auditID string
}

// agentUndoAction is one command to run. Step and Covers index the sitting's steps.
type agentUndoAction struct {
	Step   int   `json:"step"`
	Covers []int `json:"covers"`
}

// agentUndoSkipped is a step the action of step By already reverses.
type agentUndoSkipped struct {
	Step int `json:"step"`
	By   int `json:"by"`
}

type agentUndoBlocked struct {
	Step   int    `json:"step"`
	Code   string `json:"code"`
	Reason string `json:"reason"`
}

type agentSitting struct {
	StartedAt string             `json:"started_at"`
	EndedAt   string             `json:"ended_at"`
	Steps     []agentSessionStep `json:"steps"`
	// Order is the actions in the order to run them. Nothing here is executed.
	Order   []agentUndoAction  `json:"order"`
	Skipped []agentUndoSkipped `json:"skipped"`
	Blocked []agentUndoBlocked `json:"blocked"`
}

type agentSessionPlan struct {
	Grouping string         `json:"grouping"`
	Sessions []agentSitting `json:"sessions"`
	// Truncated means the oldest sitting may be missing earlier steps.
	Truncated bool `json:"truncated"`
}

// handleGetAgentSessionPlan lists what reversing each sitting of one agent would take. It executes nothing.
// It takes the timeline's filters: since, until, limit, before.
func (rt *Router) handleGetAgentSessionPlan(w http.ResponseWriter, r *http.Request) {
	// ref: d9d327b4180e
	a, ok := rt.loadAgentFor(w, r)
	if !ok {
		return
	}
	limit, before, filter, ok := parseAuditLogQuery(w, r)
	if !ok {
		return
	}
	filter.NonHumanOnly, filter.AgentID = true, a.ID
	entries, err := rt.auditLog.ListAuditEntries(r.Context(), limit, before, filter)
	if err != nil {
		rt.internalError(w, "api: agent session plan failed", err)
		return
	}
	rows := toAgentActivity(entries)
	rt.addTimelineUndo(r.Context(), rows)
	gap := envDuration(envAgentSessionGap, defaultAgentSessionGap)
	sittings := groupAgentSittings(rows, gap)
	if sittings, err = rt.readableSittings(r, sittings); err != nil {
		rt.internalError(w, "api: agent session plan failed", err)
		return
	}
	if err := rt.orderSittings(r.Context(), sittings); err != nil {
		rt.internalError(w, "api: agent session plan failed", err)
		return
	}
	writeJSON(w, http.StatusOK, agentSessionPlan{
		Grouping:  "a guess: changes less than " + gap.String() + " apart are shown as one sitting",
		Sessions:  sittings,
		Truncated: len(entries) == limit,
	})
}

// groupAgentSittings keeps successful changes only. rows are newest first, and so is the result.
func groupAgentSittings(rows []agentActivityEntryResource, gap time.Duration) []agentSitting {
	out := []agentSitting{}
	var newer time.Time
	for i := range rows {
		e := &rows[i]
		if e.Method == http.MethodGet || e.Method == http.MethodHead || e.StatusCode >= http.StatusBadRequest {
			continue
		}
		at, err := time.Parse(time.RFC3339Nano, e.CreatedAt)
		if err != nil {
			continue
		}
		if len(out) == 0 || newer.Sub(at) > gap {
			out = append(out, agentSitting{EndedAt: e.CreatedAt})
		}
		newer = at
		s := &out[len(out)-1]
		s.StartedAt = e.CreatedAt
		s.Steps = append(s.Steps, sessionStep(e))
	}
	return out
}

func sessionStep(e *agentActivityEntryResource) agentSessionStep {
	step := agentSessionStep{CreatedAt: e.CreatedAt, Method: e.Method, Path: e.Path, Risk: e.Risk, Reversal: reversalNone, auditID: e.ID}
	if e.Undo == nil {
		return step
	}
	parts := strings.Split(strings.TrimPrefix(e.Undo.Path, "/api/v1/"), "/")
	switch {
	// apps/{name}/deploys/{id}/rollback
	case e.Undo.Kind == "rollback" && len(parts) == 5:
		step.Reversal = reversalExact
		step.Command = "apps deploys rollback-to " + parts[1] + " " + e.Undo.TargetID
		step.Note = "returns the image of the earlier deploy; variables and data stay as they are"
	// recently-deleted/{kind}/{name}/restore
	case e.Undo.Kind == "restore" && len(parts) == 4:
		step.Reversal = reversalRestorePoint
		step.Command = "apps recently-deleted restore " + parts[1] + " " + parts[2]
		step.Note = "brings it back from its saved configuration"
	}
	return step
}

// undoStepResource names the app or database a request path changed; the zero value means unknown.
func undoStepResource(path string) agentundo.Resource {
	parts := strings.Split(strings.TrimPrefix(path, "/api/v1/"), "/")
	kind := map[string]string{"apps": store.RecentlyDeletedApp, "databases": store.RecentlyDeletedDatabase}[parts[0]]
	switch {
	case parts[0] == "resource-advisor" && len(parts) >= 3 && parts[1] == "apps":
		return agentundo.Resource{Kind: store.RecentlyDeletedApp, Name: parts[2]}
	case parts[0] == "recently-deleted" && len(parts) >= 3:
		return agentundo.Resource{Kind: parts[1], Name: parts[2]}
	case kind == "" || len(parts) < 2:
		return agentundo.Resource{}
	}
	// Collection actions can touch any number of resources.
	switch parts[1] {
	case "bulk", "import-bundle", "repo-plan":
		return agentundo.Resource{}
	}
	return agentundo.Resource{Kind: kind, Name: parts[1]}
}

// serviceParents maps each member of a multi-service app to that app.
func serviceParents(services []store.DesiredService) map[string]string {
	out := map[string]string{}
	for i := range services {
		if app := services[i].AppID; app != "" && strings.HasPrefix(services[i].Name, app+"-") {
			out[services[i].Name] = app
		}
	}
	return out
}

func parentApp(name string, parents map[string]string) string {
	if p := parents[name]; p != "" {
		return p
	}
	return name
}

// familyChanges repeats each app change on every step resource of the same parent app, so a change
// to one counts against the other. Steps keep their own names: one rollback never covers two services.
func familyChanges(changes []agentundo.Change, steps []agentundo.Step, parents map[string]string) []agentundo.Change {
	out := slices.Clone(changes)
	for _, c := range changes {
		if c.Resource.Kind != store.RecentlyDeletedApp {
			continue
		}
		seen := map[agentundo.Resource]bool{c.Resource: true}
		for _, s := range steps {
			if s.Resource.Kind == c.Resource.Kind && !seen[s.Resource] && parentApp(s.Resource.Name, parents) == parentApp(c.Resource.Name, parents) {
				seen[s.Resource] = true
				out = append(out, agentundo.Change{At: c.At, Resource: s.Resource})
			}
		}
	}
	return out
}

// familyNames lists name, its parent app and that app's members.
func familyNames(name string, parents map[string]string) []string {
	parent := parentApp(name, parents)
	out := []string{parent}
	for member, p := range parents {
		if p == parent {
			out = append(out, member)
		}
	}
	slices.Sort(out)
	return out
}

// stepsAs relabels the parent app's steps as name, since a parent deploy also deploys its members.
func stepsAs(name string, steps []agentundo.Step, parents map[string]string) []agentundo.Step {
	out := slices.Clone(steps)
	for i := range out {
		if out[i].Resource.Kind == store.RecentlyDeletedApp && out[i].Resource.Name == parentApp(name, parents) {
			out[i].Resource.Name = name
		}
	}
	return out
}

// changesNoResource is true for requests that cannot have touched an app or database.
func changesNoResource(path string) bool {
	if path == "/api/v1/apps/repo-plan" {
		return true
	}
	first, _, _ := strings.Cut(strings.TrimPrefix(path, "/api/v1/"), "/")
	switch first {
	case "auth", "agents", "users", "tokens", "me", "sessions", "inbox", "audit-log":
		return true
	}
	return false
}

// readableSittings drops steps on apps and databases the caller cannot read, and sittings left empty.
func (rt *Router) readableSittings(r *http.Request, sittings []agentSitting) ([]agentSitting, error) {
	canApp, err := rt.appVisibilityFilter(r)
	if err != nil {
		return nil, err
	}
	canDB, err := rt.databaseVisibilityFilter(r)
	if err != nil {
		return nil, err
	}
	out := []agentSitting{}
	for _, s := range sittings {
		s.Steps = slices.DeleteFunc(s.Steps, func(step agentSessionStep) bool {
			res := undoStepResource(step.Path)
			switch res.Kind {
			case store.RecentlyDeletedApp:
				return !canApp(res.Name)
			case store.RecentlyDeletedDatabase:
				return !canDB(res.Name)
			}
			return false
		})
		if len(s.Steps) == 0 {
			continue
		}
		s.EndedAt, s.StartedAt = s.Steps[0].CreatedAt, s.Steps[len(s.Steps)-1].CreatedAt
		out = append(out, s)
	}
	return out, nil
}

// orderSittings fills each sitting's order from every change made outside it since it started.
func (rt *Router) orderSittings(ctx context.Context, sittings []agentSitting) error {
	if len(sittings) == 0 {
		return nil
	}
	since, err := time.Parse(time.RFC3339Nano, sittings[len(sittings)-1].StartedAt)
	if err != nil {
		return err
	}
	all, err := rt.auditLog.ListAuditEntries(ctx, maxAuditLogLimit, nil, store.AuditEntryFilter{Since: since})
	if err != nil {
		return err
	}
	// The list is newest first, so a full page still covers sittings younger than its last entry.
	var readFrom time.Time
	if len(all) >= maxAuditLogLimit {
		if readFrom, err = time.Parse(time.RFC3339Nano, all[len(all)-1].CreatedAt); err != nil {
			return err
		}
	}
	services, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return err
	}
	parents := serviceParents(services)
	attempts := map[string][]store.DeployAttempt{}
	failed := map[string]bool{}
	for i := range sittings {
		s := &sittings[i]
		start, err := time.Parse(time.RFC3339Nano, s.StartedAt)
		if err != nil {
			return err
		}
		in := agentundo.Input{LaterComplete: readFrom.IsZero() || readFrom.Before(start)}
		own := map[string]bool{}
		var apps []string
		for _, step := range s.Steps {
			own[step.auditID] = true
			res := undoStepResource(step.Path)
			at, _ := time.Parse(time.RFC3339Nano, step.CreatedAt)
			op := agentundo.OpOther
			switch step.Risk {
			case timelineRiskDeploy, timelineRiskRollback:
				op = agentundo.OpDeploy
			case timelineRiskDelete:
				op = agentundo.OpDelete
			}
			in.Steps = append(in.Steps, agentundo.Step{At: at, Resource: res, Op: op, Reversal: step.Reversal})
			if res.Kind != store.RecentlyDeletedApp {
				continue
			}
			for _, name := range familyNames(res.Name, parents) {
				if !slices.Contains(apps, name) {
					apps = append(apps, name)
				}
			}
		}
		in.Later = laterChanges(all, own)
		// A push or schedule deploys without an audit row, so the deploy history is checked too.
		for _, app := range apps {
			if _, ok := attempts[app]; !ok && rt.deployAttempts != nil {
				list, err := rt.deployAttempts.ListDeployAttempts(ctx, app)
				if err != nil {
					rt.logger.Warn("api: agent session plan: deploy attempts failed", slog.String("error", err.Error()))
					failed[app] = true
				}
				attempts[app] = list
			}
			if failed[app] {
				in.LaterComplete = false
			}
			res := agentundo.Resource{Kind: store.RecentlyDeletedApp, Name: app}
			in.Later = append(in.Later, unmatchedDeploys(res, stepsAs(app, in.Steps, parents), attempts[app], start)...)
		}
		in.Later = familyChanges(in.Later, in.Steps, parents)
		fillUndoOrder(s, agentundo.Plan(in))
	}
	return nil
}

// laterChanges lists the successful changes in entries that are not the sitting's own.
func laterChanges(entries []store.AuditEntry, own map[string]bool) []agentundo.Change {
	var out []agentundo.Change
	for _, e := range entries {
		if own[e.ID] || e.StatusCode >= http.StatusBadRequest || changesNoResource(e.Path) {
			continue
		}
		res := undoStepResource(e.Path)
		switch e.Method {
		case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			continue
		default:
			// System changes are audited as EVENT or with no method; they count when they name a resource.
			if res == (agentundo.Resource{}) {
				continue
			}
		}
		at, _ := time.Parse(time.RFC3339Nano, e.CreatedAt)
		out = append(out, agentundo.Change{At: at, Resource: res})
	}
	return out
}

// unmatchedDeploys returns deploys of res since start that none of the sitting's deploy steps caused.
func unmatchedDeploys(res agentundo.Resource, steps []agentundo.Step, attempts []store.DeployAttempt, start time.Time) []agentundo.Change {
	used := make([]bool, len(attempts))
	for _, s := range steps {
		if s.Resource != res || s.Op != agentundo.OpDeploy {
			continue
		}
		best, caused := timelineMatchWindow, -1
		for i, a := range attempts {
			if d := s.At.Sub(a.StartedAt).Abs(); !used[i] && d <= best {
				best, caused = d, i
			}
		}
		if caused >= 0 {
			used[caused] = true
		}
	}
	var out []agentundo.Change
	for i, a := range attempts {
		if !used[i] && !a.StartedAt.Before(start) {
			out = append(out, agentundo.Change{At: a.StartedAt, Resource: res})
		}
	}
	return out
}

var undoReasonCodes = map[agentundo.Reason]string{
	agentundo.ReasonIncompleteHistory: "incomplete_history",
	agentundo.ReasonUnknownResource:   "unknown_resource",
	agentundo.ReasonUnknownTime:       "unknown_time",
	agentundo.ReasonLaterChange:       "later_change",
	agentundo.ReasonUnattributed:      "unmatched_change",
	agentundo.ReasonIrreversible:      "irreversible",
	agentundo.ReasonNoStartState:      "no_start_state",
	agentundo.ReasonReused:            "reused",
	agentundo.ReasonDeleted:           "deleted",
}

func fillUndoOrder(s *agentSitting, plan agentundo.Result) {
	s.Order, s.Skipped, s.Blocked = []agentUndoAction{}, []agentUndoSkipped{}, []agentUndoBlocked{}
	for _, a := range plan.Actions {
		s.Order = append(s.Order, agentUndoAction{Step: a.Step, Covers: a.Covers})
		for _, i := range a.Covers {
			if i != a.Step {
				s.Skipped = append(s.Skipped, agentUndoSkipped{Step: i, By: a.Step})
			}
		}
	}
	for _, b := range plan.Blocked {
		s.Blocked = append(s.Blocked, agentUndoBlocked{Step: b.Step, Code: undoReasonCodes[b.Reason], Reason: string(b.Reason)})
	}
}
