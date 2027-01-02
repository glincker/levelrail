// Package sincehealthy lists what was recorded as changing on an app since it
// was last healthy. It is a plain timeline: no cause guessing, no repair plan.
package sincehealthy

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/changes"
	"github.com/glincker/levelrail/internal/store"
)

// Kind classifies an entry.
type Kind string

// Entry kinds.
const (
	KindDeploy   Kind = "deploy"
	KindRollback Kind = "rollback"
	KindConfig   Kind = "config"
	KindLimits   Kind = "limits"
	KindEnv      Kind = "env"
	KindSecret   Kind = "secret"
	KindDomain   Kind = "domain"
	KindDatabase Kind = "database"
	KindRestart  Kind = "restart"
)

// Basis says where the start of the timeline came from.
type Basis string

// Anchor bases.
const (
	BasisHealth Basis = "health_record"
	BasisDeploy Basis = "last_successful_deploy"
	BasisNone   Basis = "not_recorded"
)

// Source names used in notes.
const (
	SourceDeploys   = "deploys"
	SourceEvents    = "app_events"
	SourceEnv       = "env_changes"
	SourceRestarts  = "restarts"
	SourceDatabases = "database_changes"
	SourceDomains   = "domain_audit"
	SourceEntries   = "entries"
)

// Note states.
const (
	StateNotRecorded = "not_recorded"
	StateTrimmed     = "trimmed"
)

// DefaultMaxEntries caps the list when Input.Max is unset.
const DefaultMaxEntries = 200

// sameEnvWrite is how close an env event and an env history row must be to count once.
const sameEnvWrite = 5 * time.Second

// Source is the rows a caller read from one place.
type Source[T any] struct {
	Rows []T
	// Recorded is false when the source is absent or its read failed.
	Recorded bool
	// Limit is the row cap of the read, zero when unbounded.
	Limit int
	// KeptFrom is the oldest time retention still covers, zero when unlimited.
	KeptFrom time.Time
}

// DatabaseChange is one recorded change to a database the app links to.
type DatabaseChange struct {
	At       time.Time
	Database string
	// What is a fixed label such as "version" or "password_rotated", never a value.
	What  string
	Actor string
}

// Input is everything the timeline is built from.
type Input struct {
	App string
	// LastHealthy is the recorded time the app was last healthy, zero if unknown.
	LastHealthy time.Time
	Now         time.Time
	Max         int

	Deploys   Source[store.DeployAttempt] // newest first
	Events    Source[store.AppEvent]
	Env       Source[store.EnvChange]
	Restarts  Source[store.RestartEvent]
	Databases Source[DatabaseChange]
	Domains   Source[store.AuditEntry]
}

// Entry is one recorded change. It carries names only, never values.
type Entry struct {
	At    time.Time `json:"at"`
	Kind  Kind      `json:"kind"`
	Title string    `json:"title"`
	Actor string    `json:"actor,omitempty"`
	Keys  []string  `json:"keys,omitempty"`
	Ref   string    `json:"ref,omitempty"`
	// Count is how many back to back restarts this entry stands for.
	Count int `json:"count,omitempty"`
}

// Note says a source is missing or does not reach back to the start.
type Note struct {
	Source string `json:"source"`
	State  string `json:"state"`
}

// Result is the timeline, oldest first.
type Result struct {
	App     string    `json:"app"`
	Since   time.Time `json:"since,omitzero"`
	Until   time.Time `json:"until"`
	Basis   Basis     `json:"basis"`
	Entries []Entry   `json:"entries"`
	Notes   []Note    `json:"notes,omitempty"`
}

// Build assembles the timeline from in.
func Build(in Input) Result {
	// ref: cc85a46e4ad5
	res := Result{App: in.App, Until: in.Now, Entries: []Entry{}}
	res.Since, res.Basis = anchor(in)

	var all []Entry
	all = append(all, deployEntries(in.Deploys)...)
	all = append(all, envEntries(in.Env)...)
	all = append(all, eventEntries(in.Events, in.Env)...)
	all = append(all, restartEntries(in.Restarts)...)
	all = append(all, databaseEntries(in.Databases)...)
	all = append(all, domainEntries(in.App, in.Domains)...)

	all = slices.DeleteFunc(all, func(e Entry) bool { return e.At.Before(res.Since) || e.At.After(in.Now) })
	slices.SortStableFunc(all, func(a, b Entry) int {
		return cmp.Or(a.At.Compare(b.At), strings.Compare(a.Ref, b.Ref))
	})
	all = collapseRestarts(all)

	res.Notes = notes(in, res.Since)
	limit := in.Max
	if limit <= 0 {
		limit = DefaultMaxEntries
	}
	if len(all) > limit {
		all = all[len(all)-limit:]
		res.Notes = append(res.Notes, Note{Source: SourceEntries, State: StateTrimmed})
	}
	res.Entries = append(res.Entries, all...)
	return res
}

// anchor picks the start. A successful deploy is only a stand-in for health,
// and Basis says so.
func anchor(in Input) (time.Time, Basis) {
	if !in.LastHealthy.IsZero() {
		return in.LastHealthy.UTC(), BasisHealth
	}
	for _, a := range in.Deploys.Rows {
		if a.Status == store.DeployAttemptStatusSucceeded && a.FinishedAt != nil && !isPowerAction(a.Source) {
			return a.FinishedAt.UTC(), BasisDeploy
		}
	}
	return time.Time{}, BasisNone
}

func isPowerAction(source string) bool {
	return source == store.DeployAttemptSourceRestart || source == store.DeployAttemptSourceStart || source == store.DeployAttemptSourceStop
}

// deployEntries omits the attempt's reason and error text, which are free form.
func deployEntries(src Source[store.DeployAttempt]) []Entry {
	out := make([]Entry, 0, len(src.Rows))
	for i, a := range src.Rows {
		e := Entry{At: a.StartedAt.UTC(), Kind: KindDeploy, Actor: cmp.Or(a.Author, a.Source), Ref: "deploy:" + a.ID}
		if a.Status == store.DeployAttemptStatusSucceeded && a.FinishedAt != nil {
			e.At = a.FinishedAt.UTC()
		}
		verb := "Deploy"
		switch {
		case a.Source == store.DeployAttemptSourceRestart:
			e.Kind, verb = KindRestart, "Restart"
		case a.Source == store.DeployAttemptSourceStart:
			e.Kind, verb = KindRestart, "Start"
		case a.Source == store.DeployAttemptSourceStop:
			e.Kind, verb = KindRestart, "Stop"
		case changes.IsRollbackAttempt(a, src.Rows[i+1:]):
			e.Kind, verb = KindRollback, "Rollback"
		}
		e.Title = verb + " " + a.Status
		if a.CommitSHA != "" {
			e.Title += ", commit " + a.CommitSHA[:min(len(a.CommitSHA), 7)]
		}
		out = append(out, e)
	}
	return out
}

func envEntries(src Source[store.EnvChange]) []Entry {
	out := make([]Entry, 0, len(src.Rows))
	for _, c := range src.Rows {
		out = append(out, Entry{
			At: c.At.UTC(), Kind: KindEnv, Actor: c.Actor, Keys: []string{c.Key},
			Title: "Env key " + c.Key + " " + c.Action, Ref: fmt.Sprintf("env:%d", c.ID),
		})
	}
	return out
}

// eventEntries builds titles from the kind and key names only: event Title and
// Detail are free text and are never copied.
func eventEntries(src Source[store.AppEvent], env Source[store.EnvChange]) []Entry {
	var out []Entry
	for _, ev := range src.Rows {
		base := Entry{At: ev.CreatedAt.UTC(), Actor: ev.Actor, Ref: "event:" + ev.ID}
		add := func(kind Kind, title string, keys []string) {
			e := base
			e.Kind, e.Title, e.Keys = kind, title, keys
			out = append(out, e)
		}
		switch ev.Kind {
		case store.AppEventEnvChange:
			if keys := unlisted(ev, env.Rows); len(keys) > 0 || len(ev.Keys) == 0 {
				add(KindEnv, withNames("Env keys changed", keys), keys)
			}
		case store.AppEventSecretChange:
			add(KindSecret, withNames("Secret keys changed", ev.Keys), slices.Clone(ev.Keys))
		case store.AppEventConfigChange:
			configEntries(ev.Keys, add)
		case store.AppEventScale:
			add(KindLimits, "Scale changed", nil)
		case store.AppEventRestart:
			add(KindRestart, "Restart requested", nil)
		case store.AppEventSuspend:
			add(KindRestart, "App suspended", nil)
		case store.AppEventResume:
			add(KindRestart, "App resumed", nil)
		case store.AppEventSelfHeal:
			add(KindRestart, "Automatic repair", nil)
		}
	}
	return out
}

// configEntries splits one config change into domain, limit and other entries.
func configEntries(fields []string, add func(Kind, string, []string)) {
	var other []string
	for _, f := range fields {
		switch f {
		case "domains":
			add(KindDomain, "Domains changed", []string{f})
		case "resources":
			add(KindLimits, "Resource limits changed", []string{f})
		default:
			other = append(other, f)
		}
	}
	if len(other) > 0 || len(fields) == 0 {
		add(KindConfig, withNames("Config changed", other), other)
	}
}

// unlisted returns the event's keys that no env history row already reports.
func unlisted(ev store.AppEvent, rows []store.EnvChange) []string {
	var out []string
	for _, k := range ev.Keys {
		if !slices.ContainsFunc(rows, func(c store.EnvChange) bool {
			return c.Key == k && c.At.Sub(ev.CreatedAt).Abs() <= sameEnvWrite
		}) {
			out = append(out, k)
		}
	}
	return out
}

func withNames(title string, names []string) string {
	if len(names) == 0 {
		return title
	}
	return title + ": " + strings.Join(names, ", ")
}

func restartEntries(src Source[store.RestartEvent]) []Entry {
	out := make([]Entry, 0, len(src.Rows))
	for _, r := range src.Rows {
		title := "Container restarted"
		switch {
		case r.OOMKilled:
			title += " after running out of memory"
		case r.ExitCode != nil:
			title += fmt.Sprintf(" after exit code %d", *r.ExitCode)
		}
		out = append(out, Entry{At: r.At.UTC(), Kind: KindRestart, Title: title, Count: 1, Ref: "restart:" + r.Container})
	}
	return out
}

// collapseRestarts folds back to back identical container restarts, keeping the first time.
func collapseRestarts(all []Entry) []Entry {
	out := all[:0]
	for _, e := range all {
		if n := len(out); n > 0 && e.Count > 0 && out[n-1].Count > 0 && out[n-1].Title == e.Title && out[n-1].Ref == e.Ref {
			out[n-1].Count += e.Count
			continue
		}
		out = append(out, e)
	}
	return out
}

func databaseEntries(src Source[DatabaseChange]) []Entry {
	out := make([]Entry, 0, len(src.Rows))
	for _, c := range src.Rows {
		out = append(out, Entry{
			At: c.At.UTC(), Kind: KindDatabase, Actor: c.Actor,
			Title: "Linked database " + c.Database + " changed: " + c.What, Ref: "database:" + c.Database,
		})
	}
	return out
}

// domainEntries keeps successful writes under the app's domains routes.
func domainEntries(app string, src Source[store.AuditEntry]) []Entry {
	var out []Entry
	prefix := "/api/v1/apps/" + app + "/domains/"
	for _, a := range src.Rows {
		rest, ok := strings.CutPrefix(a.Path, prefix)
		if !ok || a.StatusCode >= 400 || strings.HasSuffix(rest, "/check") {
			continue
		}
		if a.Method != "PUT" && a.Method != "POST" && a.Method != "DELETE" {
			continue
		}
		at, err := time.Parse(time.RFC3339Nano, a.CreatedAt)
		if err != nil {
			continue
		}
		domain, _, _ := strings.Cut(rest, "/")
		out = append(out, Entry{At: at.UTC(), Kind: KindDomain, Actor: a.ActorName, Title: "Domain " + domain + " settings changed", Ref: "audit:" + a.ID})
	}
	return out
}

func notes(in Input, since time.Time) []Note {
	var out []Note
	add := func(source, state string) {
		if state != "" {
			out = append(out, Note{Source: source, State: state})
		}
	}
	add(SourceDeploys, state(in.Deploys, since, func(a store.DeployAttempt) time.Time { return a.StartedAt }))
	add(SourceEvents, state(in.Events, since, func(e store.AppEvent) time.Time { return e.CreatedAt }))
	add(SourceEnv, state(in.Env, since, func(c store.EnvChange) time.Time { return c.At }))
	add(SourceRestarts, state(in.Restarts, since, func(r store.RestartEvent) time.Time { return r.At }))
	add(SourceDatabases, state(in.Databases, since, func(c DatabaseChange) time.Time { return c.At }))
	add(SourceDomains, state(in.Domains, since, func(a store.AuditEntry) time.Time {
		at, _ := time.Parse(time.RFC3339Nano, a.CreatedAt)
		return at
	}))
	return out
}

// state reports whether src is missing or cannot be shown to cover since.
func state[T any](src Source[T], since time.Time, at func(T) time.Time) string {
	if !src.Recorded {
		return StateNotRecorded
	}
	if !src.KeptFrom.IsZero() && src.KeptFrom.After(since) {
		return StateTrimmed
	}
	if src.Limit <= 0 || len(src.Rows) < src.Limit {
		return ""
	}
	if slices.ContainsFunc(src.Rows, func(r T) bool { return !at(r).After(since) }) {
		return ""
	}
	return StateTrimmed
}
