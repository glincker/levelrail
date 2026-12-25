package search

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"time"
)

// maxQueryBytes bounds the work one query can cause; the rest is ignored.
const maxQueryBytes = 500

// capQuery cuts q at the limit without leaving half a character behind.
func capQuery(q string) string {
	// ref: 7030a897ee3e
	if len(q) <= maxQueryBytes {
		return q
	}
	return strings.ToValidUTF8(q[:maxQueryBytes], "")
}

// Interpretation is how the query was understood, in parts a client can show and remove.
type Interpretation struct {
	Verb       Verb      `json:"verb,omitempty"`
	ObjectKind Kind      `json:"object_kind,omitempty"`
	Object     string    `json:"object,omitempty"`
	State      State     `json:"state,omitempty"`
	Since      time.Time `json:"since,omitzero"`
	Until      time.Time `json:"until,omitzero"`
	// IntentRef is the ref of the leading hit when the query mapped to one action or page.
	IntentRef string `json:"intent_ref,omitempty"`
	// Context is the page hint, set only when it supplied the target.
	Context string               `json:"context,omitempty"`
	Parts   []InterpretationPart `json:"parts"`
}

// InterpretationPart is one understood piece of the query.
type InterpretationPart struct {
	// Type is verb, kind, state, time, domain, app, env, tag, node or text.
	Type  string `json:"type"`
	Value string `json:"value"`
	// Without is the query to run when this part is removed.
	Without string `json:"without"`
}

func (s *Service) parse(req Request) (Parsed, *time.Location) {
	loc, err := time.LoadLocation(req.TZ)
	if err != nil {
		// A browser may know a newer zone than this binary; search still has to work.
		loc = time.UTC
	}
	return Parse(req.Q, s.now(), loc, req.Locale), loc
}

// understood reports whether the parse found more than plain words and scopes.
func (p Parsed) understood() bool {
	return p.Verb != "" || p.ObjectKind != "" || p.State != "" || !p.Since.IsZero() || len(p.Args) > 0
}

// interpret describes p; explicit is the kind set by a kind: scope, if any.
func interpret(p Parsed, explicit Kind, now time.Time, loc *time.Location) *Interpretation {
	if !p.understood() {
		return nil
	}
	out := &Interpretation{Verb: p.Verb, ObjectKind: p.ObjectKind, Object: p.Object, State: p.State, Since: p.Since, Until: p.Until}
	var words []string
	add := func(typ, value, word string) {
		if value != "" {
			out.Parts = append(out.Parts, InterpretationPart{Type: typ, Value: value})
			words = append(words, word)
		}
	}
	add("verb", string(p.Verb), string(p.Verb))
	for _, t := range p.Terms {
		word := t
		if strings.ContainsAny(t, " \t") {
			word = `"` + t + `"`
		}
		add("text", t, word)
	}
	kindWord := string(p.ObjectKind)
	if _, noun := lexicons[baseLocale].Kinds[kindWord]; !noun || explicit != "" {
		kindWord = "kind:" + kindWord
	}
	add("kind", string(p.ObjectKind), kindWord)
	add("state", string(p.State), string(p.State))
	when := timeWord(p, now, loc)
	add("time", when, when)
	add("domain", p.Args["domain"], p.Args["domain"])
	add("app", p.Scopes.App, "app:"+p.Scopes.App)
	add("env", p.Scopes.Env, "env:"+p.Scopes.Env)
	add("tag", p.Scopes.Tag, "tag:"+p.Scopes.Tag)
	add("node", p.Scopes.Node, "node:"+p.Scopes.Node)
	// English words are part of every locale's lexicon, so the rebuilt query reads the same everywhere.
	for i := range out.Parts {
		out.Parts[i].Without = strings.Join(slices.Delete(slices.Clone(words), i, i+1), " ")
	}
	return out
}

// timeWord finds the English word that yields p's range.
func timeWord(p Parsed, now time.Time, loc *time.Location) string {
	if p.Since.IsZero() {
		return ""
	}
	for _, w := range slices.Sorted(maps.Keys(lexicons[baseLocale].Time)) {
		if r := Parse(w, now, loc, baseLocale); r.Since.Equal(p.Since) && r.Until.Equal(p.Until) {
			return w
		}
	}
	return ""
}

// exclusiveVerbs do something, so an action hit must share them: start never offers restart or stop.
var exclusiveVerbs = map[Verb]bool{
	VerbDeploy: true, VerbRestart: true, VerbStart: true, VerbStop: true, VerbRollback: true,
	VerbRemove: true, VerbBackup: true, VerbLogs: true, VerbDiagnose: true, VerbCreate: true, VerbAdd: true,
}

// changesState are the verbs whose action leads only when the query names its target by a
// title word: a typo or a body match must not put a restart of the wrong thing on top.
var changesState = map[Verb]bool{
	VerbDeploy: true, VerbRestart: true, VerbStart: true, VerbStop: true, VerbRollback: true, VerbBackup: true,
}

// otherVerbActions lists the actions a query with verb v must never return: those of another
// verb, and for "show" everything that needs a confirmation.
func otherVerbActions(v Verb) []string {
	var out []string
	for _, a := range Actions {
		if exclusiveVerbs[v] && a.Scope != ScopeGlobal && a.Verb != v || v == VerbShow && a.Confirm {
			out = append(out, a.ID)
		}
	}
	return out
}

// asksDeployments is true for "failed deploys" and for "deploy failed".
func (p Parsed) asksDeployments() bool {
	switch p.Verb {
	case "", VerbShow, VerbDiagnose:
		return p.ObjectKind == KindDeployment
	case VerbDeploy:
		return deploymentStatus(p.State) != ""
	}
	return false
}

// asksWhatIsBroken is true for "why is my site down": a failure question that names nothing.
func (p Parsed) asksWhatIsBroken() bool {
	if p.Verb != VerbDiagnose || p.State != StateFailing && p.State != StateFailed {
		return false
	}
	if len(p.Terms) > 0 || p.Scopes != (Scopes{}) || p.Args["domain"] != "" {
		return false
	}
	switch p.ObjectKind {
	case "", KindAction, KindApp, KindDeployment:
		return true
	}
	return false
}

// unsettled are the statuses that say nothing about how an app is doing now.
var unsettled = map[string]bool{
	"queued": true, "building": true, "awaiting_approval": true, "held": true,
	"canceled": true, "superseded": true, "refused": true,
}

// brokenHits answers that question with a diagnosis of each app whose latest deployment failed.
// The index holds only recent deployments, so "none failed" is said only when every app has one;
// otherwise the apps it knows nothing about are offered. A lone app is always offered.
func (s *Service) brokenHits(ctx context.Context, c Caller, kind Kind) (hits []scored, intentRef string, err error) {
	deploys, err := s.fetchAllowed(ctx, Query{}, KindDeployment, matchStrict, candidateLimit, c.sees)
	if err != nil {
		return nil, "", err
	}
	apps, err := s.fetchAllowed(ctx, Query{}, KindApp, matchStrict, candidateLimit, c.sees)
	if err != nil || len(apps) == 0 {
		return nil, "", err
	}
	var names []string
	seen := map[string]bool{}
	// Newest first, so the first settled row of an app is its current state.
	for _, d := range deploys {
		status, _, _ := strings.Cut(d.doc.Body, " ")
		if app := d.doc.App; !unsettled[status] && !seen[app] {
			seen[app] = true
			if status == "failed" {
				names = append(names, app)
			}
		}
	}
	var unknown []string
	for _, a := range apps {
		if !seen[a.doc.Name] {
			unknown = append(unknown, a.doc.Name)
		}
	}
	// A full page of apps may hide more, so it never counts as every app.
	complete := len(unknown) == 0 && len(apps) < candidateLimit
	if len(names) == 0 {
		names = unknown
		if len(apps) == 1 {
			names = []string{apps[0].doc.Name}
		}
	}
	for _, n := range names {
		d, err := s.offered(ctx, c, actionByID["app.diagnose"], n)
		if err != nil {
			return nil, "", err
		}
		if d != nil && (kind == "" || kind == d.Kind) {
			hits = append(hits, scored{cd: candidate{doc: *d}, score: float64(len(names) - len(hits))})
		}
	}
	if len(hits) > 0 {
		return hits, hits[0].cd.doc.Ref, nil
	}
	if !complete || kind != "" && kind != KindDeployment {
		return nil, "", nil
	}
	calm := Doc{Ref: "page:nothing-failing", Kind: KindDeployment, Title: "No failed deployments", Href: "/deployments"}
	return []scored{{cd: candidate{doc: calm}, score: 1}}, "", nil
}

// deploymentStatus is the status value the deployments list filters by.
func deploymentStatus(s State) string {
	if s == StateFailed || s == StateFailing {
		return "failed"
	}
	return ""
}

// intent maps the parse to the one action or page it asks for, or nil; leads is false when the
// match is too weak to go first. It only builds a link: nothing here or downstream runs the action.
func (s *Service) intent(ctx context.Context, c Caller, p Parsed, kind Kind) (d *Doc, leads bool, err error) {
	if p.ObjectKind == KindAction {
		p.ObjectKind = ""
	}
	if p.Verb == "" && !p.asksDeployments() {
		return nil, false, nil
	}
	target, match, err := s.resolveTarget(ctx, c, p)
	if err != nil {
		return nil, false, err
	}
	leads = true
	named := len(p.Terms) > 0 || p.Scopes.App != ""
	switch {
	case p.asksDeployments() && (p.Verb != VerbDiagnose || target == nil):
		// A name that did not resolve must not silently widen to every app.
		if target != nil || !named {
			d = deploymentsPage(p, target)
		}
	case target != nil:
		if d, err = s.targetIntent(ctx, c, p, *target); err != nil {
			return nil, false, err
		}
		leads = !changesState[p.Verb] || match >= tierWords
	case !named:
		if d, err = s.globalIntent(ctx, c, p); err != nil {
			return nil, false, err
		}
	}
	if d == nil || kind != "" && d.Kind != kind {
		return nil, false, nil
	}
	return d, leads, nil
}

// pageIntent applies the page hint when the query has a verb but names nothing. The resource is
// authorized like any hit, so a hidden one and a missing one both leave the query as it was.
func (s *Service) pageIntent(ctx context.Context, c Caller, p Parsed, kind Kind, hint string) (*Doc, bool, error) {
	prefix, name, _ := strings.Cut(hint, ":")
	page := Kind(prefix)
	if name == "" || page != KindApp && page != KindDatabase || !p.namesNothing(page) {
		return nil, false, nil
	}
	target := Doc{Ref: hint, Kind: page}
	err := s.db.QueryRowContext(ctx, `SELECT title, prefix, name, ability, href FROM search_docs WHERE ref = ?`, hint).
		Scan(&target.Title, &target.Prefix, &target.Name, &target.Ability, &target.Href)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("search: page context: %w", err)
	}
	if !c.sees(target) {
		return nil, false, nil
	}
	d, err := s.targetIntent(ctx, c, p, target)
	if err != nil || d == nil || kind != "" && d.Kind != kind {
		return nil, false, err
	}
	return d, true, nil
}

// namesNothing reports whether p is a verb that can only mean the resource of the page it was typed on.
func (p Parsed) namesNothing(page Kind) bool {
	if p.Verb == "" || len(p.Terms) > 0 || p.Scopes != (Scopes{}) || p.Args["domain"] != "" && p.Verb != VerbAdd {
		return false
	}
	if p.asksDeployments() && p.Verb != VerbDiagnose {
		return false
	}
	// "restart failed" and "stop apps" ask about a group, not about the open page.
	if changesState[p.Verb] && (p.State != "" || p.plural) {
		return false
	}
	switch p.ObjectKind {
	case "", KindAction, page:
		return true
	case KindDomain:
		return p.Verb == VerbAdd && page == KindApp
	case KindDeployment:
		return p.Verb == VerbDiagnose && page == KindApp
	}
	return false
}

func (s *Service) targetIntent(ctx context.Context, c Caller, p Parsed, target Doc) (*Doc, error) {
	for _, a := range Actions {
		if a.Verb == "" || a.Verb != p.Verb || a.Scope.kind() != target.Kind {
			continue
		}
		d, err := s.offered(ctx, c, a, target.Name)
		if err != nil || d == nil {
			return nil, err
		}
		if host := p.Args["domain"]; host != "" && a.Verb == VerbAdd {
			d.Href += "?domain=" + url.QueryEscape(host)
			d.arg = host
		}
		return d, nil
	}
	if target.Kind != KindDatabase {
		return nil, nil
	}
	switch p.Verb {
	case VerbLogs:
		return &Doc{Ref: "page:database-logs:" + target.Name, Kind: KindDatabase, Title: "Logs of " + target.Name, Name: target.Name, Href: target.Href + "/logs"}, nil
	case VerbDiagnose:
		return &target, nil
	}
	return nil, nil
}

func (s *Service) globalIntent(ctx context.Context, c Caller, p Parsed) (*Doc, error) {
	id := ""
	switch {
	case p.Verb == VerbCreate && p.ObjectKind == KindApp:
		id = "global.new-app"
	case (p.Verb == VerbCreate || p.Verb == VerbAdd) && p.ObjectKind == KindNode:
		id = "global.add-node"
	case p.Verb == VerbShow && p.ObjectKind == KindDomain:
		id = "global.domains"
	case p.Verb == VerbAdd && (p.ObjectKind == KindDomain || p.Args["domain"] != ""):
		// The page is useless to a caller who can change no app.
		apps, err := s.fetchAllowed(ctx, Query{}, KindApp, matchStrict, 1, func(d Doc) bool {
			return c.sees(d) && c.Authz.Allowed(d.Prefix, d.Name, abilityWrite)
		})
		if err != nil || len(apps) == 0 {
			return nil, err
		}
		return &Doc{Ref: "page:add-domain", Kind: KindDomain, Title: "Add a domain", Href: "/domains?add=1"}, nil
	default:
		return nil, nil
	}
	return s.offered(ctx, c, actionByID[id], id)
}

// offered returns the action's doc when the caller may run it and the index lists it.
func (s *Service) offered(ctx context.Context, c Caller, a ActionDef, name string) (*Doc, error) {
	d := a.doc(name)
	if !c.sees(d) {
		return nil, nil
	}
	var one int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM search_docs WHERE ref = ?`, d.Ref).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("search: intent: %w", err)
	}
	return &d, nil
}

func deploymentsPage(p Parsed, target *Doc) *Doc {
	v := url.Values{}
	status := deploymentStatus(p.State)
	title := "Deployments"
	if status != "" {
		v.Set("status", status)
		title = "Failed deployments"
	}
	if target != nil {
		v.Set("app", target.Name)
		title += " of " + target.Name
	}
	if p.Scopes.Env != "" {
		v.Set("environment", p.Scopes.Env)
	}
	// A bare "deployments" or kind:deployment is a plain listing, not a request for the page.
	if len(v) == 0 && p.Since.IsZero() && p.Verb != VerbShow {
		return nil
	}
	// Added after the bare-listing check: a time word alone already opens the page.
	if !p.Since.IsZero() {
		v.Set("since", p.Since.Format(time.RFC3339))
	}
	if !p.Until.IsZero() {
		v.Set("until", p.Until.Format(time.RFC3339))
	}
	href := "/deployments"
	if len(v) > 0 {
		href += "?" + v.Encode()
	}
	return &Doc{Ref: "page:deployments", Kind: KindDeployment, Title: title, Href: href}
}

// resolveTarget finds the one app or database the query names, among docs the caller may see.
// Several equally good matches resolve to nothing; the ranked hits then list them all. The tier
// says how well the name matched.
func (s *Service) resolveTarget(ctx context.Context, c Caller, p Parsed) (*Doc, tier, error) {
	q := Query{App: p.Scopes.App, Env: p.Scopes.Env, Tag: p.Scopes.Tag, Node: p.Scopes.Node}
	switch {
	case len(p.Terms) > 0:
		q.Text = p.Terms
	case p.Scopes.App != "":
		q.Text, q.App = []string{strings.ToLower(p.Scopes.App)}, ""
	case p.Verb != VerbAdd && p.Args["domain"] != "":
		q.Text = []string{p.Args["domain"]}
	}
	// "why is my site down" names nothing, which is still clear to a caller with one app.
	if len(q.Text) == 0 && p.Verb != VerbDiagnose {
		return nil, tierNone, nil
	}
	var kinds []Kind
	switch {
	case p.ObjectKind == "" && len(q.Text) == 0:
		kinds = []Kind{KindApp}
	case p.ObjectKind == KindDatabase:
		kinds = []Kind{KindDatabase}
	case p.ObjectKind == KindApp, p.ObjectKind == KindDeployment, p.ObjectKind == KindDomain && p.Verb == VerbAdd:
		kinds = []Kind{KindApp}
	case p.ObjectKind == "":
		kinds = []Kind{KindApp, KindDatabase}
	}

	best := tierNone
	var found []Doc
	for _, k := range kinds {
		cands, err := s.fetchAllowed(ctx, q, k, matchStrict, candidateLimit, c.sees)
		if err != nil {
			return nil, tierNone, err
		}
		for _, cd := range cands {
			t := titleTier(cd.doc.Title, q.Text)
			if t < best {
				continue
			}
			if t > best {
				best, found = t, nil
			}
			found = append(found, cd.doc)
			if len(q.Text) == 0 && len(found) > 1 {
				return nil, tierNone, nil
			}
		}
	}
	if len(found) == 0 && len(q.Text) == 1 && typoable(q.Text[0]) {
		typo := q.Text[0]
		// A swap in a short name shares no trigram with it, so compare against the plain listing.
		q.Text = nil
		for _, k := range kinds {
			cands, err := s.fetchAllowed(ctx, q, k, matchStrict, candidateLimit, c.sees)
			if err != nil {
				return nil, tierNone, err
			}
			for _, cd := range cands {
				if oneEdit(strings.ToLower(cd.doc.Title), typo) {
					best, found = tierTypo, append(found, cd.doc)
				}
			}
		}
	}
	// An app and a database may share an exact name; apps come first.
	if len(found) == 1 || len(found) > 1 && best == tierExact {
		return &found[0], best, nil
	}
	return nil, tierNone, nil
}
