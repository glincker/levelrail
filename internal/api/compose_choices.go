package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

const (
	defaultComposeChoicesMax = 200
	msgLANPortChoice         = "publishing on the local network is not available yet, use private or public"
)

func portChoiceKey(c compose.PortChoice) string {
	// ref: 2e180f2af5ad
	return fmt.Sprintf("%s/%d/%s", c.Service, c.ContainerPort, c.Protocol)
}

// resolveSentChoices fills the defaults of one request and refuses duplicates and the LAN bind.
func resolveSentChoices(f *compose.File, sent []compose.PortChoice) ([]compose.PortChoice, error) {
	out := make([]compose.PortChoice, 0, len(sent))
	seen := map[string]bool{}
	for _, c := range sent {
		c = f.ResolvePortChoice(c)
		key := portChoiceKey(c)
		if seen[key] {
			return nil, fmt.Errorf("%w: %s is chosen more than once", compose.ErrInvalidPortChoice, key)
		}
		seen[key] = true
		if c.Bind == compose.PortBindLAN {
			return nil, fmt.Errorf("%w: %s: %s", compose.ErrInvalidPortChoice, key, msgLANPortChoice)
		}
		out = append(out, c)
	}
	return out, nil
}

// mergePortChoices lays sent over what the stack publishes now, for the preview.
func mergePortChoices(f *compose.File, current, sent []compose.PortChoice) ([]compose.PortChoice, error) {
	resolved, err := resolveSentChoices(f, sent)
	if err != nil {
		return nil, err
	}
	byKey := make(map[string]compose.PortChoice, len(current)+len(resolved))
	for _, c := range current {
		byKey[portChoiceKey(c)] = c
	}
	for _, c := range resolved {
		if c.Mode == compose.PortModeFile {
			delete(byKey, portChoiceKey(c))
			continue
		}
		byKey[portChoiceKey(c)] = c
	}
	out := slices.Collect(maps.Values(byKey))
	sortPortChoices(out)
	return out, nil
}

func sortPortChoices(c []compose.PortChoice) {
	slices.SortFunc(c, func(a, b compose.PortChoice) int { return strings.Compare(portChoiceKey(a), portChoiceKey(b)) })
}

// rowChoices reads the port answers back from the saved rows, the only record of them.
func rowChoices(appID string, members []store.DesiredService) []compose.PortChoice {
	out := []compose.PortChoice{}
	for _, m := range members {
		key := strings.TrimPrefix(m.Name, appID+"-")
		switch {
		case m.Port > 0 && m.HostPort != nil:
			out = append(out, compose.PortChoice{Service: key, ContainerPort: m.Port, Protocol: spec.PortProtocolTCP,
				Mode: compose.PortModeKeep, HostPort: *m.HostPort, Bind: m.BindAddress})
		case m.Port > 0 && len(m.Domains) > 0:
			out = append(out, compose.PortChoice{Service: key, ContainerPort: m.Port, Protocol: spec.PortProtocolTCP,
				Mode: compose.PortModeDomain, Domain: m.Domains[0]})
		}
		for _, p := range m.PublishedPorts {
			bind := p.Bind
			if bind == "" {
				bind = m.BindAddress
			}
			out = append(out, compose.PortChoice{Service: key, ContainerPort: p.ContainerPort, Protocol: p.EffectiveProtocol(),
				Mode: compose.PortModeKeep, HostPort: p.HostPort, Bind: bind})
		}
	}
	sortPortChoices(out)
	return out
}

func openBind(bind string) bool {
	return bind != "" && bind != spec.PortBindPrivate && bind != "127.0.0.1"
}

// authorizeNewExposure refuses a sent choice that exposes a port, even one already open: it may be closed
// before the save. A replayed hold passes: its requester was checked and the approver saw the choices.
func (rt *Router) authorizeNewExposure(w http.ResponseWriter, r *http.Request, appID string, sent []compose.PortChoice, opts composeDeployOpts) bool {
	if opts.choicesApproved {
		return true
	}
	for _, c := range sent {
		if !c.Exposes() {
			continue
		}
		if opts.noCaller || rt.callerIsAgentOrLink(r) {
			writeError(w, http.StatusForbidden, "an AI agent or token link cannot open a port to the network, a person makes this choice in the dashboard or CLI")
			return false
		}
		denied, err := rt.firstDeniedRef(r, AbilityWriteSensitive, []resourceRef{appRef(appID), appRef(appID + "-" + c.Service)})
		if err != nil {
			rt.internalError(w, "api: compose: port choices: authorize failed", err, slog.String("app", appID))
			return false
		}
		if denied != nil {
			writeError(w, http.StatusForbidden, "opening a port to the network needs the "+AbilityWriteSensitive+" ability")
			return false
		}
	}
	return true
}

// prepareComposeChoices validates, authorizes and applies the sent port answers to file. It writes nothing.
func (rt *Router) prepareComposeChoices(w http.ResponseWriter, r *http.Request, appID string, file *compose.File, opts composeDeployOpts) ([]compose.PortChoice, bool) {
	limit := envPositiveInt("APP_COMPOSE_CHOICES_MAX", defaultComposeChoicesMax)
	if len(opts.choices) > limit {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("a request holds at most %d port choices", limit))
		return nil, false
	}
	sent, err := resolveSentChoices(file, opts.choices)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return nil, false
	}
	if !rt.authorizeNewExposure(w, r, appID, sent, opts) {
		return nil, false
	}
	if err := compose.ApplyChoices(file, sent, compose.ChoiceOptions{}); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return nil, false
	}
	return sent, true
}

// composeExposure is one member's merge inputs that do not come from its row.
type composeExposure struct {
	file store.FileExposure
	sent []compose.PortChoice
}

// composeExposures reads what the file alone asks for, by service key.
func composeExposures(file *compose.File) map[string]composeExposure {
	out := map[string]composeExposure{}
	for key := range file.Services {
		answer := file.FileExposure(key)
		answer.Domain = canonicalDomain(answer.Domain)
		out[key] = composeExposure{file: answer}
	}
	return out
}

// canonicalDomain is the stored spelling of d. A domain that does not normalize stays for later checks.
func canonicalDomain(d string) string {
	if norm := normalizeDomainList([]string{d}); len(norm) > 0 {
		return norm[0]
	}
	return d
}

// apply sets s's exposure from the file, the row prev (nil for a new member) and the sent choices.
func (c composeExposure) apply(s, prev *store.DesiredService) {
	var base *store.FileExposure
	if prev != nil {
		base = prev.FileExposure
	}
	e := mergeExposure(base, c.file, prev, c.sent)
	s.Port, s.HostPort, s.BindAddress, s.PublishedPorts, s.Domains = e.port, e.hostPort, e.bind, e.published, e.domains
	s.FileExposure = &c.file
}

// portExposure is the part of a service row that says how it is reached.
type portExposure struct {
	port      int
	hostPort  *int
	bind      string
	published []spec.PublishedPort
	domains   []string
}

func exposureOf(s store.DesiredService) portExposure {
	return portExposure{s.Port, s.HostPort, s.BindAddress, slices.Clone(s.PublishedPorts), slices.Clone(s.Domains)}
}

// portsDiffer compares everything but domains; an unset bind means private.
func (e portExposure) portsDiffer(o portExposure) bool {
	host := func(p *int) int {
		if p == nil {
			return 0
		}
		return *p
	}
	return e.port != o.port || host(e.hostPort) != host(o.hostPort) || cmp.Or(e.bind, spec.PortBindPrivate) != cmp.Or(o.bind, spec.PortBindPrivate) ||
		!slices.EqualFunc(e.published, o.published, func(a, b spec.PublishedPort) bool {
			a.Protocol, b.Protocol = a.EffectiveProtocol(), b.EffectiveProtocol()
			return a == b
		})
}

// mergeExposure keeps the row wherever the file says what it said at the last save (base), applies only what
// the file changed, then lays the sent choices on top. row is nil for a new member, base for an older row.
func mergeExposure(base *store.FileExposure, file store.FileExposure, row *store.DesiredService, sent []compose.PortChoice) portExposure {
	var e portExposure
	if row == nil {
		e = portExposure{port: file.Port, published: slices.Clone(file.PublishedPorts)}
		e.swapDomain("", file.Domain)
	} else {
		e = exposureOf(*row)
		e.applyFile(base, file)
	}
	e.applySent(file, sent)
	return e
}

func (e *portExposure) applyFile(base *store.FileExposure, file store.FileExposure) {
	if (base == nil || base.Port != file.Port) && e.port != file.Port {
		open := openBind(e.bind)
		e.port = file.Port
		if file.Port == 0 {
			e.hostPort = nil
		}
		if file.Port == 0 || open {
			e.setBind(spec.PortBindPrivate)
		}
	}
	// Without a base the row is the only record of what the file said before.
	before := e.published
	if base != nil {
		before = base.PublishedPorts
	}
	for _, p := range slices.Clone(before) {
		if publishedIndex(file.PublishedPorts, p.ContainerPort, p.EffectiveProtocol()) < 0 {
			e.unpublish(p.ContainerPort, p.EffectiveProtocol())
		}
	}
	for _, p := range file.PublishedPorts {
		if base != nil && slices.Contains(base.PublishedPorts, p) {
			continue
		}
		if i := publishedIndex(e.published, p.ContainerPort, p.EffectiveProtocol()); base == nil && i >= 0 && e.published[i].HostPort == p.HostPort {
			continue
		}
		e.publishFromFile(p)
	}
	// A port the file stopped declaring goes too, including one a choice had published or routed.
	if base != nil {
		for _, p := range base.Declared {
			if publishedIndex(file.Declared, p.ContainerPort, p.Protocol) >= 0 {
				continue
			}
			e.unpublish(p.ContainerPort, p.Protocol)
			if p.Protocol == spec.PortProtocolTCP && p.ContainerPort == e.port {
				e.route(0)
			}
		}
	}
	switch {
	case base == nil:
		// A respelled domain would lose its claim, so the row's spelling wins.
		if file.Domain != "" {
			e.domains = canonicalSubmittedDomains([]string{file.Domain}, e.domains)
		}
	case !strings.EqualFold(base.Domain, file.Domain):
		e.swapDomain(base.Domain, file.Domain)
	}
}

func (e *portExposure) applySent(file store.FileExposure, sent []compose.PortChoice) {
	// The routed port moves first, so a keep for it lands on the routed binding.
	ordered := slices.Clone(sent)
	slices.SortStableFunc(ordered, func(a, b compose.PortChoice) int {
		rank := func(c compose.PortChoice) int {
			if c.Mode == compose.PortModeDomain {
				return 0
			}
			return 1
		}
		return rank(a) - rank(b)
	})
	for _, c := range ordered {
		tcp := c.Protocol != spec.PortProtocolUDP
		routed := tcp && c.ContainerPort == e.port
		switch c.Mode {
		case compose.PortModeDomain:
			if !routed {
				e.route(c.ContainerPort)
			}
			e.unpublish(c.ContainerPort, c.Protocol)
			if c.Domain != "" {
				spelled := canonicalSubmittedDomains([]string{c.Domain}, e.domains)
				e.swapDomain(file.Domain, "")
				e.swapDomain(c.Domain, "")
				e.domains = append(spelled, e.domains...)
			}
		case compose.PortModeKeep:
			if !routed {
				e.publish(spec.PublishedPort{ContainerPort: c.ContainerPort, HostPort: c.HostPort, Protocol: c.Protocol, Bind: c.Bind})
				continue
			}
			host := c.HostPort
			e.hostPort = &host
			e.setBind(c.Bind)
			e.unpublish(c.ContainerPort, c.Protocol)
		case compose.PortModeSkip:
			if routed {
				e.route(0)
			}
			e.unpublish(c.ContainerPort, c.Protocol)
		case compose.PortModeFile:
			if tcp && (routed || c.ContainerPort == file.Port) {
				e.route(file.Port)
				if c.ContainerPort == file.Port && !slices.ContainsFunc(e.domains, func(d string) bool { return strings.EqualFold(d, file.Domain) }) {
					e.swapDomain("", file.Domain)
				}
			}
			e.unpublish(c.ContainerPort, c.Protocol)
			if i := publishedIndex(file.PublishedPorts, c.ContainerPort, c.Protocol); i >= 0 {
				e.publishFromFile(file.PublishedPorts[i])
			}
		}
	}
}

// route moves the routed port, which starts private with no pinned host port.
func (e *portExposure) route(port int) {
	e.port, e.hostPort = port, nil
	e.setBind(spec.PortBindPrivate)
}

// setBind changes the routed port's address and pins published ports to the one they were on.
func (e *portExposure) setBind(bind string) {
	old := cmp.Or(e.bind, spec.PortBindPrivate)
	if old == bind {
		return
	}
	for i := range e.published {
		e.published[i].Bind = cmp.Or(e.published[i].Bind, old)
	}
	e.bind = bind
}

func publishedIndex(ports []spec.PublishedPort, port int, proto string) int {
	return slices.IndexFunc(ports, func(p spec.PublishedPort) bool { return p.ContainerPort == port && p.EffectiveProtocol() == proto })
}

func (e *portExposure) unpublish(port int, proto string) {
	if i := publishedIndex(e.published, port, proto); i >= 0 {
		e.published = slices.Delete(e.published, i, i+1)
	}
}

func (e *portExposure) publish(p spec.PublishedPort) {
	if i := publishedIndex(e.published, p.ContainerPort, p.EffectiveProtocol()); i >= 0 {
		e.published[i] = p
		return
	}
	e.published = append(e.published, p)
}

// publishFromFile adds a port the file asks for, which never follows an open routed address.
func (e *portExposure) publishFromFile(p spec.PublishedPort) {
	if p.Bind == "" && openBind(e.bind) {
		p.Bind = spec.PortBindPrivate
	}
	e.publish(p)
}

// swapDomain replaces old with next, leaving every other domain alone.
func (e *portExposure) swapDomain(old, next string) {
	at := len(e.domains)
	if i := slices.IndexFunc(e.domains, func(d string) bool { return old != "" && strings.EqualFold(d, old) }); i >= 0 {
		e.domains, at = slices.Delete(e.domains, i, i+1), i
	}
	if next != "" && !slices.ContainsFunc(e.domains, func(d string) bool { return strings.EqualFold(d, next) }) {
		e.domains = slices.Insert(e.domains, min(at, len(e.domains)), next)
	}
}

// mergeComposeDomains points the file at each member's merged domain, so SERVICE_URL matches what will run.
func mergeComposeDomains(appID string, file *compose.File, previous []store.DesiredService, exposures map[string]composeExposure) {
	for key, c := range exposures {
		var prev *store.DesiredService
		var base *store.FileExposure
		if i := slices.IndexFunc(previous, func(p store.DesiredService) bool { return p.Name == appID+"-"+key }); i >= 0 {
			prev, base = &previous[i], previous[i].FileExposure
		}
		domains := mergeExposure(base, c.file, prev, c.sent).domains
		if len(domains) == 0 {
			delete(file.Domains, key)
			continue
		}
		if file.Domains == nil {
			file.Domains = map[string]string{}
		}
		if file.RuntimeDomains == nil {
			file.RuntimeDomains = map[string]string{}
		}
		file.Domains[key], file.RuntimeDomains[key] = domains[0], domains[0]
	}
}

// remoteChoiceHostPort names a new routed host port on a member placed on another node.
func (rt *Router) remoteChoiceHostPort(_ string, previous, services []store.DesiredService) string {
	for _, s := range services {
		if s.HostPort == nil {
			continue
		}
		node := s.NodeID
		if j := slices.IndexFunc(previous, func(p store.DesiredService) bool { return p.Name == s.Name }); j >= 0 {
			if old := previous[j].HostPort; old != nil && *old == *s.HostPort {
				continue
			}
			node = previous[j].NodeID
		}
		if node != "" && node != rt.localNodeID {
			return fmt.Sprintf("host port %d/tcp can only be kept on the control plane's own node, service %q is placed on node %q", *s.HostPort, s.Name, node)
		}
	}
	return ""
}

// lockedChoiceMembers lists protected members whose ports the sent choices would change.
func lockedChoiceMembers(appID string, untouched map[string]bool, sent []compose.PortChoice, previous, services []store.DesiredService) []lockedMember {
	var hit []lockedMember
	for _, s := range services {
		key := strings.TrimPrefix(s.Name, appID+"-")
		if !untouched[s.Name] || !slices.ContainsFunc(sent, func(c compose.PortChoice) bool { return c.Service == key }) {
			continue
		}
		if i := slices.IndexFunc(previous, func(p store.DesiredService) bool { return p.Name == s.Name }); i >= 0 && exposureOf(previous[i]).portsDiffer(exposureOf(s)) {
			hit = append(hit, lockedMember{s.Name, "protected", "would get different port choices"})
		}
	}
	slices.SortFunc(hit, func(a, b lockedMember) int { return strings.Compare(a.name, b.name) })
	return hit
}

// keptPortReplicaConflict names a member whose size override cannot share the host port it was given.
func keptPortReplicaConflict(services []store.DesiredService) error {
	for _, s := range services {
		if s.HostPort != nil && s.Replicas > 1 {
			return errors.New("service " + s.Name + " runs more than one replica and cannot keep a host port")
		}
	}
	return nil
}

// syncComposeChoiceRules opens and closes firewall ports for members whose saved ports changed. The rows are
// saved by now, so a failure is reported as a warning rather than failing the deploy.
func (rt *Router) syncComposeChoiceRules(ctx context.Context, appID string, previous, saved []store.DesiredService) []composeNoticeResult {
	ctx = context.WithoutCancel(ctx)
	var out []composeNoticeResult
	for _, s := range saved {
		var before portExposure
		if i := slices.IndexFunc(previous, func(p store.DesiredService) bool { return p.Name == s.Name }); i >= 0 {
			before = exposureOf(previous[i])
		} else {
			before.port = s.Port
		}
		if !before.portsDiffer(exposureOf(s)) {
			continue
		}
		plan := exposurePlan{Mode: exposureModeProxied}
		if isDirectExposure(&s) {
			plan = exposurePlan{Mode: exposureModeDirect, HostPort: *s.HostPort, BindAddress: s.BindAddress}
		}
		err := rt.syncPublishedPortRules(ctx, s)
		if err == nil {
			err = rt.applyExposureRule(ctx, s.Name, plan)
		}
		if err != nil {
			key := strings.TrimPrefix(s.Name, appID+"-")
			rt.logger.Error("api: compose: port choices: sync firewall rules failed", slog.String("service", s.Name), slog.String("error", err.Error()))
			out = append(out, composeNoticeResult{Level: "warning", Service: key, Message: fmt.Sprintf(
				"service %q: its firewall rules could not be updated, check the firewall and deploy again", key)})
		}
	}
	return out
}

type composeChoicesResource struct {
	Choices []compose.PortChoice `json:"choices"`
}

// handleGetComposeChoices returns the saved port choices of a compose stack.
func (rt *Router) handleGetComposeChoices(w http.ResponseWriter, r *http.Request) {
	appID := r.PathValue("name")
	members, err := rt.appGroups.ListServicesByApp(r.Context(), appID)
	if err != nil {
		rt.internalError(w, "api: compose: load port choices failed", err, slog.String("app", appID))
		return
	}
	writeJSON(w, http.StatusOK, composeChoicesResource{Choices: rowChoices(appID, members)})
}

// handleSetComposeChoices redeploys the latest file with new choices, so every deploy gate applies.
func (rt *Router) handleSetComposeChoices(w http.ResponseWriter, r *http.Request) {
	var req composeChoicesResource
	if err := decodeJSONBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	if len(req.Choices) == 0 {
		writeError(w, http.StatusBadRequest, "choices is required")
		return
	}
	appID := r.PathValue("name")
	if _, ok := rt.freezeGate(w, r, appID, freezeOverride{}); !ok {
		return
	}
	mu := composeGitLock(appID)
	mu.Lock()
	defer mu.Unlock()
	rev, members, ok := rt.latestComposeRevision(w, r, appID)
	if !ok {
		return
	}
	grants, ok := rt.rollbackCapGrants(w, r, appID, rev.TemplateID)
	if !ok {
		return
	}
	var variables map[string]string
	var err error
	// With no service left the name may have a new owner, who must not get the old values.
	if len(members) > 0 {
		variables, err = rt.loadComposeVariables(r.Context(), appID, rev.Revision)
	}
	if err != nil {
		rt.internalError(w, "api: compose: port choices: load variables failed", err, slog.String("app", appID))
		return
	}
	var added []string
	resp, ok := rt.deployComposeBody(w, r, appID, []byte(rev.Compose), composeDeployOpts{
		profiles: rev.Profiles, source: store.ComposeRevisionSourceAPI, templateID: rev.TemplateID, repoPath: rev.RepoPath,
		variables: variables, choices: req.Choices, capGrants: grants, dropUngrantedCaps: rev.TemplateID != "", addedCaps: &added,
	})
	if !ok {
		return
	}
	rt.auditAddedCapabilities(r, appID, rev.TemplateID, "compose_choices", added)
	writeJSON(w, http.StatusOK, resp)
}
