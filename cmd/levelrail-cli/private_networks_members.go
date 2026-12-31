package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	pnmToAdd      = "to_add"
	pnmToRemove   = "to_remove"
	pnmAdded      = "added"
	pnmRemoved    = "removed"
	pnmNothing    = "nothing_to_do"
	pnmProtected  = "protected"
	pnmPreview    = "preview"
	pnmRefused    = "refused"
	pnmUnclear    = "unclear"
	pnmNotChecked = "not_checked"
	pnmNotTried   = "not_tried"
	pnmChanged    = "changed_since_plan"
)

// The server only lets the preview system create names of this shape.
var pnmPreviewName = regexp.MustCompile(`^.+-pr-[0-9]+(-.+)?$`)

type pnmCut struct {
	App      string `json:"app"`
	Observed string `json:"observed"`
}

type pnmApp struct {
	App           string   `json:"app"`
	Status        string   `json:"status"`
	Detail        string   `json:"detail,omitempty"`
	NetworksNow   []string `json:"networks_now,omitempty"`
	NetworksAfter []string `json:"networks_after,omitempty"`
	NewlyReaches  []string `json:"newly_reaches,omitempty"`
	Cuts          []pnmCut `json:"cuts,omitempty"`
	MeshDNS       string   `json:"mesh_dns,omitempty"`

	name      string
	named     bool
	baseReach []string
}

type pnmNetwork struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	DefaultDeny bool   `json:"default_deny"`
}

type pnmResult struct {
	DryRun        bool       `json:"dry_run"`
	Action        string     `json:"action"`
	Network       pnmNetwork `json:"network"`
	Apps          []pnmApp   `json:"apps"`
	Restarts      int        `json:"restarts"`
	AllowCommands []string   `json:"allow_commands,omitempty"`
	Enforced      *bool      `json:"enforced,omitempty"`
	Warnings      []string   `json:"warnings,omitempty"`
	Project       string     `json:"project,omitempty"`
}

const (
	pnmMeshHides    = "its name stops resolving for apps on other nodes until a rule names it"
	pnmMeshResolves = "its name resolves again for apps on other nodes"
)

// pnmService is one entry of the app list, which names services, not apps.
type pnmService struct {
	Name  string `json:"name"`
	AppID string `json:"app_id"`
}

type pnmRun struct {
	client  *Client
	stderr  io.Writer
	add     bool
	id      string
	members []string
	// services are the visible services of each app.
	services map[string][]string
}

func runPrivateNetworksMembers(prog, verb string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 0142ce7138cc
	label := "private-networks " + verb
	fs, tokenP, apiURLP, profileP, jsonP, outputP, queryP := apiFlagSet(prog, label, "print one JSON document to stdout and nothing else", stderr)
	var project string
	var dryRun, yes bool
	fs.StringVar(&project, "project", "", "every app you can see in this project (id), preview apps left out")
	fs.BoolVar(&dryRun, "dry-run", false, "print the plan and change nothing")
	fs.BoolVar(&yes, "yes", false, "do not ask for confirmation")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, privateNetworksUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, code, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiURLP, profileP, jsonP, outputP, queryP}, prog, stderr)
	if !ok {
		return code
	}
	rest := fs.Args()
	if len(rest) == 0 || (len(rest) == 1 && project == "") {
		_, _ = fmt.Fprintf(stderr, "%s: %s takes a network and at least one app or --project ID\n\n", prog, label)
		fs.Usage()
		return exitUsage
	}

	ctx := context.Background()
	m := &pnmRun{client: apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv), stderr: stderr, add: verb == "add"}
	// The client would resend a PUT on 429 or a 5xx gateway status, over a list that may have changed by then.
	apiclient.WithRetry(apiclient.RetryPolicy{})(m.client)
	res := pnmResult{DryRun: dryRun, Action: verb, Project: sanitizeServerText(project)}
	if err := m.plan(ctx, prog, rest[0], rest[1:], project, &res); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, pnmSafeError(err)))
	}

	todo := 0
	for _, a := range res.Apps {
		if a.Status == pnmToAdd || a.Status == pnmToRemove {
			todo++
		}
	}
	if todo > 0 && !dryRun {
		pnmPrint(stderr, res)
		q := fmt.Sprintf("Add %d app(s) to private network %q (%d apps restart)", todo, res.Network.Name, res.Restarts)
		if !m.add {
			q = fmt.Sprintf("Remove %d app(s) from private network %q (%d apps restart)", todo, res.Network.Name, res.Restarts)
		}
		if err := confirmAction(os.Stdin, stderr, q, yes, "--yes"); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		m.apply(ctx, &res)
	}

	if rc := writeResult(stdout, stderr, of, res, func() { pnmPrint(stdout, res) }); rc != exitOK {
		return rc
	}
	if pnmFailed(res) {
		return exitAPIError
	}
	return exitOK
}

func pnmFailed(res pnmResult) bool {
	if len(res.Warnings) > 0 || (res.Enforced != nil && !*res.Enforced) {
		return true
	}
	return slices.ContainsFunc(res.Apps, func(a pnmApp) bool {
		switch a.Status {
		case pnmRefused, pnmUnclear, pnmNotChecked, pnmNotTried, pnmChanged:
			return true
		case pnmProtected, pnmPreview:
			return a.named
		}
		return false
	})
}

// pnmSafeError keeps the error class for the exit code and cleans server text.
func pnmSafeError(err error) error {
	var apiErr *apiError
	if errors.As(err, &apiErr) {
		return &apiError{StatusCode: apiErr.StatusCode, Message: sanitizeServerText(apiErr.Message), Code: apiErr.Code}
	}
	var valErr *validationError
	if errors.As(err, &valErr) {
		return err
	}
	return errors.New(sanitizeServerText(err.Error()))
}

func pnmStatus(err error) (int, string) {
	var apiErr *apiError
	if errors.As(err, &apiErr) {
		return apiErr.StatusCode, apiErr.Code
	}
	return 0, ""
}

// A 403 without a code on a per-app read is about that app, one with a code is about the account.
func pnmStopsRead(err error) bool {
	status, code := pnmStatus(err)
	return status == http.StatusUnauthorized || status == http.StatusTooManyRequests || (status == http.StatusForbidden && code != "")
}

// The network routes are not per app, so any 403 on them is about the account.
func pnmStopsNetwork(err error) bool {
	status, _ := pnmStatus(err)
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusTooManyRequests, http.StatusNotImplemented:
		return true
	}
	return false
}

// pnmNetworksOf names the networks app is a member of.
func pnmNetworksOf(l apiclient.PrivateNetworkList, app string) []string {
	var out []string
	for _, n := range l.Networks {
		if slices.Contains(n.Members, app) {
			out = append(out, n.Name)
		}
	}
	slices.Sort(out)
	return out
}

// pnmReach is who app reaches without the network skipID: open networks and allow rules.
func pnmReach(l apiclient.PrivateNetworkList, app, skipID string) []string {
	set := map[string]bool{}
	for _, n := range l.Networks {
		if n.ID == skipID || n.DefaultDeny || !slices.Contains(n.Members, app) {
			continue
		}
		for _, other := range n.Members {
			set[other] = true
		}
	}
	for _, r := range l.Rules {
		if r.From == app {
			set[r.To] = true
		}
		if r.To == app {
			set[r.From] = true
		}
	}
	delete(set, app)
	return slices.Sorted(maps.Keys(set))
}

func pnmFind(l apiclient.PrivateNetworkList, ref string) (apiclient.PrivateNetworkResource, bool) {
	for _, n := range l.Networks {
		if n.ID == ref {
			return n, true
		}
	}
	for _, n := range l.Networks {
		if n.Name == ref {
			return n, true
		}
	}
	return apiclient.PrivateNetworkResource{}, false
}

// protected is true when any service of app is; a server without the feature protects nothing.
func (m *pnmRun) protected(ctx context.Context, app string) (bool, error) {
	var failed error
	for _, service := range m.services[app] {
		p, err := m.client.GetAppProtection(ctx, service)
		status, _ := pnmStatus(err)
		switch {
		case status == http.StatusNotImplemented:
		case pnmStopsRead(err):
			return false, err
		case err != nil:
			failed = err
		case p.Protected:
			return true, nil
		}
	}
	return false, failed
}

// apps groups the visible services by app, taking app names and projects from the map.
func (m *pnmRun) apps(ctx context.Context, pm apiclient.PrivateNetworkMap) (map[string]string, error) {
	raw, err := m.client.Raw(ctx, http.MethodGet, "/api/v1/apps", nil)
	if err != nil {
		return nil, err
	}
	var services []pnmService
	if err := json.Unmarshal(raw, &services); err != nil {
		return nil, fmt.Errorf("decode the app list: %w", err)
	}
	byID := make(map[string]apiclient.PrivateNetworkMapApp, len(pm.Apps))
	byName := make(map[string]apiclient.PrivateNetworkMapApp, len(pm.Apps))
	for _, a := range pm.Apps {
		byID[a.ID], byName[a.Name] = a, a
	}
	m.services = map[string][]string{}
	projects := map[string]string{}
	for _, sv := range services {
		a, ok := byID[sv.AppID]
		if !ok {
			a, ok = byName[sv.Name]
		}
		if !ok {
			continue
		}
		m.services[a.Name] = append(m.services[a.Name], sv.Name)
		projects[a.Name] = a.ProjectID
	}
	return projects, nil
}

// appOf names the app a service belongs to, empty when it is none.
func (m *pnmRun) appOf(service string) string {
	for app, services := range m.services {
		if slices.Contains(services, service) {
			return app
		}
	}
	return ""
}

// plan reads the network and the chosen apps and says what would change for each.
func (m *pnmRun) plan(ctx context.Context, prog, ref string, named []string, project string, res *pnmResult) error {
	list, err := m.client.ListPrivateNetworks(ctx)
	if err != nil {
		return fmt.Errorf("list private networks: %w", err)
	}
	n, found := pnmFind(list, ref)
	if !found {
		return newValidationError("no private network %q", sanitizeServerText(ref))
	}
	m.id, m.members = n.ID, slices.Clone(n.Members)
	res.Network = pnmNetwork{ID: sanitizeServerText(n.ID), Name: sanitizeServerText(n.Name), DefaultDeny: n.DefaultDeny}

	pm, err := m.client.GetPrivateNetworkMap(ctx)
	if err != nil {
		return fmt.Errorf("read the network map: %w", err)
	}
	visible, err := m.apps(ctx, pm)
	if err != nil {
		return fmt.Errorf("list apps: %w", err)
	}
	chosen := map[string]bool{}
	for name, p := range visible {
		if project != "" && p == project {
			chosen[name] = false
		}
	}
	if project != "" && len(chosen) == 0 {
		return newValidationError("no app you can see is in project %q", sanitizeServerText(project))
	}
	for _, name := range named {
		chosen[name] = true
	}

	verb := pnmToRemove
	if m.add {
		verb = pnmToAdd
	}
	for _, name := range slices.Sorted(maps.Keys(chosen)) {
		row := pnmApp{App: sanitizeServerText(name), name: name, named: chosen[name], Status: verb}
		_, seen := visible[name]
		member := slices.Contains(n.Members, name)
		switch {
		case !seen && m.appOf(name) != "":
			row.Status, row.Detail = pnmRefused, sanitizeServerText("a service of app "+m.appOf(name)+", name the app")
		case !seen:
			row.Status, row.Detail = pnmRefused, "not an app you can see"
		case pnmPreviewName.MatchString(name):
			row.Status, row.Detail = pnmPreview, "preview app, left alone"
		case m.add && member:
			row.Status, row.Detail = pnmNothing, "already a member"
		case !m.add && !member:
			row.Status, row.Detail = pnmNothing, "not a member"
		default:
			locked, err := m.protected(ctx, name)
			switch {
			case err != nil && pnmStopsRead(err):
				return fmt.Errorf("read app protection: %w", err)
			case err != nil:
				row.Status, row.Detail = pnmNotChecked, sanitizeServerText("could not read its protection: "+err.Error())
			case locked:
				row.Status, row.Detail = pnmProtected, "protected app, left alone"
			}
		}
		res.Apps = append(res.Apps, row)
	}
	m.describe(prog, list, n, pm, res)
	return nil
}

// describe fills in networks, reach, cut paths and allow commands for the apps that would change.
func (m *pnmRun) describe(prog string, list apiclient.PrivateNetworkList, n apiclient.PrivateNetworkResource, pm apiclient.PrivateNetworkMap, res *pnmResult) {
	final := slices.Clone(n.Members)
	if m.add {
		for _, a := range res.Apps {
			if a.Status == pnmToAdd {
				final = append(final, a.name)
			}
		}
	}
	observed := pnmObserved(pm)
	pairs := map[string]bool{}
	for i := range res.Apps {
		row := &res.Apps[i]
		if row.Status != pnmToAdd && row.Status != pnmToRemove {
			continue
		}
		now := pnmNetworksOf(list, row.name)
		after := slices.DeleteFunc(slices.Clone(now), func(s string) bool { return s == n.Name })
		if m.add {
			after = append(after, n.Name)
			slices.Sort(after)
		}
		row.NetworksNow, row.NetworksAfter = pnmClean(now), pnmClean(after)
		row.baseReach = pnmReach(list, row.name, n.ID)
		if n.DefaultDeny && !pnmHiddenElsewhere(list, row.name, n.ID) {
			row.MeshDNS = pnmMeshResolves
			if m.add {
				row.MeshDNS = pnmMeshHides
			}
		}
		for _, other := range final {
			if other == row.name || slices.Contains(row.baseReach, other) {
				continue
			}
			switch {
			case n.DefaultDeny && m.add:
				pair := []string{row.name, other}
				slices.Sort(pair)
				if key := pair[0] + " " + pair[1]; !pairs[key] {
					pairs[key] = true
					res.AllowCommands = append(res.AllowCommands, sanitizeServerText(prog+" private-networks allow "+key))
				}
			case n.DefaultDeny:
			case m.add:
				row.NewlyReaches = append(row.NewlyReaches, sanitizeServerText(other))
			default:
				state, ok := observed[[2]string{row.name, other}]
				if !ok {
					state = "unknown"
				}
				row.Cuts = append(row.Cuts, pnmCut{App: sanitizeServerText(other), Observed: sanitizeServerText(state)})
			}
		}
		slices.Sort(row.NewlyReaches)
		slices.SortFunc(row.Cuts, func(a, b pnmCut) int { return strings.Compare(a.App, b.App) })
	}
}

// pnmObserved maps each app pair, both ways round, to what the server sees on Docker.
func pnmObserved(pm apiclient.PrivateNetworkMap) map[[2]string]string {
	names := make(map[string]string, len(pm.Apps))
	for _, a := range pm.Apps {
		names[a.ID] = a.Name
	}
	out := map[[2]string]string{}
	for _, e := range pm.Edges {
		a, b := names[e.A], names[e.B]
		out[[2]string{a, b}], out[[2]string{b, a}] = e.Observed, e.Observed
	}
	return out
}

// pnmHiddenElsewhere is true when membership of skipID makes no difference to mesh DNS:
// a rule names app, or another default-deny network hides it anyway.
func pnmHiddenElsewhere(l apiclient.PrivateNetworkList, app, skipID string) bool {
	if slices.ContainsFunc(l.Rules, func(r apiclient.PrivateNetworkRuleResource) bool { return r.From == app || r.To == app }) {
		return true
	}
	return slices.ContainsFunc(l.Networks, func(n apiclient.PrivateNetworkResource) bool {
		return n.ID != skipID && n.DefaultDeny && slices.Contains(n.Members, app)
	})
}

func pnmClean(in []string) []string {
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = sanitizeServerText(s)
	}
	return out
}

func pnmSameSet(a, b []string) bool {
	x, y := slices.Clone(a), slices.Clone(b)
	slices.Sort(x)
	slices.Sort(y)
	return slices.Equal(slices.Compact(x), slices.Compact(y))
}

// apply changes one app at a time and stops at a failure that would repeat.
func (m *pnmRun) apply(ctx context.Context, res *pnmResult) {
	stopped := ""
	for i := range res.Apps {
		row := &res.Apps[i]
		if row.Status != pnmToAdd && row.Status != pnmToRemove {
			continue
		}
		if stopped != "" {
			row.Status, row.Detail = pnmNotTried, "stopped after "+stopped
			continue
		}
		if m.change(ctx, row, res) {
			stopped = row.App
		}
		_, _ = fmt.Fprintln(m.stderr, pnmLine(*row))
	}
}

// change reads right before the write and reports whether the run must stop.
func (m *pnmRun) change(ctx context.Context, row *pnmApp, res *pnmResult) bool {
	locked, err := m.protected(ctx, row.name)
	if err != nil {
		row.Status, row.Detail = pnmNotChecked, sanitizeServerText("could not read its protection: "+err.Error())
		return pnmStopsRead(err)
	}
	list, err := m.client.ListPrivateNetworks(ctx)
	if err != nil {
		row.Status, row.Detail = pnmNotChecked, sanitizeServerText("could not read the network: "+err.Error())
		return pnmStopsNetwork(err)
	}
	n, found := pnmFind(list, m.id)
	if !found {
		row.Status, row.Detail = pnmChanged, "the network is gone"
		return false
	}
	if slices.Contains(n.Members, row.name) == m.add {
		row.Status, row.Detail = pnmNothing, "changed by someone else already"
		return false
	}
	now := pnmClean(pnmNetworksOf(list, row.name))
	switch {
	case locked:
		row.Status, row.Detail = pnmProtected, "protected since the plan, left alone"
		return false
	case n.DefaultDeny != res.Network.DefaultDeny || !pnmSameSet(n.Members, m.members) ||
		!slices.Equal(now, row.NetworksNow) || !slices.Equal(pnmReach(list, row.name, m.id), row.baseReach):
		row.Status, row.Detail = pnmChanged, "left alone, run again to see the new plan"
		return false
	}

	members := slices.DeleteFunc(slices.Clone(n.Members), func(s string) bool { return s == row.name })
	done := pnmRemoved
	if m.add {
		members, done = append(members, row.name), pnmAdded
	}
	ch, err := m.client.UpdatePrivateNetwork(ctx, m.id, apiclient.PrivateNetworkRequest{DefaultDeny: n.DefaultDeny, Members: members})
	if err != nil {
		return m.failedWrite(ctx, row, res, done, members, err)
	}
	if res.Enforced == nil || !ch.Enforced {
		res.Enforced = &ch.Enforced
	}
	row.Status, m.members = done, members

	after, err := m.client.ListPrivateNetworks(ctx)
	if err != nil {
		res.Warnings = append(res.Warnings, sanitizeServerText("saved "+row.name+", but the network could not be read back: "+err.Error()))
		return pnmStopsNetwork(err)
	}
	m.compare(after, row, res, members)
	return false
}

// compare checks a saved change against a read of the network made after it.
func (m *pnmRun) compare(after apiclient.PrivateNetworkList, row *pnmApp, res *pnmResult, members []string) {
	got, found := pnmFind(after, m.id)
	switch {
	case !found || slices.Contains(got.Members, row.name) != m.add:
		row.Status, row.Detail = pnmUnclear, "saved, but a read shows otherwise"
	case got.DefaultDeny != res.Network.DefaultDeny || !pnmSameSet(got.Members, members):
		res.Warnings = append(res.Warnings, sanitizeServerText("someone else changed the network while "+row.name+" was saved, check: private-networks list"))
	}
}

// failedWrite tells a refusal from a write that may have landed, which is read and never resent.
func (m *pnmRun) failedWrite(ctx context.Context, row *pnmApp, res *pnmResult, done string, members []string, err error) bool {
	status, _ := pnmStatus(err)
	if status != 0 && (status < http.StatusInternalServerError || status == http.StatusNotImplemented) {
		row.Status, row.Detail = pnmRefused, sanitizeServerText(err.Error())
		if strings.Contains(row.Detail, "unknown app in members") {
			row.Detail += " (the server needs your write access to every member, also the ones already there)"
		}
		return pnmStopsNetwork(err)
	}
	list, readErr := m.client.ListPrivateNetworks(ctx)
	if readErr == nil {
		if n, found := pnmFind(list, m.id); found && slices.Contains(n.Members, row.name) == m.add {
			row.Status, row.Detail = done, "confirmed by reading again"
			m.members = members
			res.Warnings = append(res.Warnings, sanitizeServerText("the answer for "+row.name+" was lost, so whether it is enforced is unknown. Try: private-networks apply"))
			m.compare(list, row, res, members)
			return false
		}
	}
	row.Status, row.Detail = pnmUnclear, sanitizeServerText("not sent again: "+err.Error())
	return pnmStopsNetwork(readErr)
}

func pnmLine(a pnmApp) string {
	line := a.App + ": " + a.Status
	if a.Detail != "" {
		line += ": " + a.Detail
	}
	return line
}

func pnmPrint(w io.Writer, res pnmResult) {
	mode := "open"
	if res.Network.DefaultDeny {
		mode = "default deny"
	}
	_, _ = fmt.Fprintf(w, "private network %q (%s), apps you can see:\n", res.Network.Name, mode)
	changes := false
	for _, a := range res.Apps {
		_, _ = fmt.Fprintln(w, pnmLine(a))
		if a.NetworksNow == nil && a.NetworksAfter == nil {
			continue
		}
		changes = true
		_, _ = fmt.Fprintf(w, "  networks: %s -> %s\n", pnmJoin(a.NetworksNow), pnmJoin(a.NetworksAfter))
		if a.MeshDNS != "" {
			_, _ = fmt.Fprintln(w, "  mesh DNS: "+a.MeshDNS)
		}
		if res.Action == "add" {
			_, _ = fmt.Fprintf(w, "  newly reaches, and is reached by: %s\n", pnmJoin(a.NewlyReaches))
			continue
		}
		cuts := make([]string, len(a.Cuts))
		for i, c := range a.Cuts {
			cuts[i] = c.App + " (observed: " + c.Observed + ")"
		}
		_, _ = fmt.Fprintf(w, "  connections cut: %s\n", pnmJoin(cuts))
	}
	if len(res.Apps) == 0 {
		_, _ = fmt.Fprintln(w, "no apps selected")
	}
	if changes {
		_, _ = fmt.Fprintf(w, "%d apps restart. Managed database links do not use private networks and are not cut.\n", res.Restarts)
	}
	if res.Network.DefaultDeny && res.Action == "add" && changes {
		_, _ = fmt.Fprintln(w, "Default deny: joining reaches nobody until a rule exists.")
		for _, c := range res.AllowCommands {
			_, _ = fmt.Fprintln(w, "  "+c)
		}
	}
	if res.Project != "" && res.Action == "add" {
		_, _ = fmt.Fprintln(w, "apps created in the project later are not added, run again")
	}
	if res.Enforced != nil && !*res.Enforced {
		_, _ = fmt.Fprintln(w, "enforced: false, the change is saved but NOT active. Try: private-networks apply")
	}
	for _, warning := range res.Warnings {
		_, _ = fmt.Fprintln(w, "warning: "+warning)
	}
}

func pnmJoin(s []string) string {
	if len(s) == 0 {
		return "none"
	}
	return strings.Join(s, ", ")
}
