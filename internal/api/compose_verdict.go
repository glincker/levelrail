package api

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/compose"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

const (
	verdictOK      = "ok"
	verdictChoice  = "choice"
	verdictBlocked = "blocked"

	defaultPreviewPortChecksMax = 100
)

type composePreviewPort struct {
	Suggestion compose.PortChoice `json:"suggestion"`
	// Choice is the sent or saved answer a deploy would apply, absent when the port has none.
	Choice *compose.PortChoice `json:"choice,omitempty"`
}

type composeFixOption struct {
	Label  string             `json:"label"`
	Choice compose.PortChoice `json:"choice"`
}

type composeFix struct {
	Summary string             `json:"summary"`
	Options []composeFixOption `json:"options,omitempty"`
}

type composeVerdictItem struct {
	ID      string      `json:"id"`
	Code    string      `json:"code"`
	Status  string      `json:"status"`
	Service string      `json:"service,omitempty"`
	Key     string      `json:"key,omitempty"`
	Message string      `json:"message"`
	Fix     *composeFix `json:"fix,omitempty"`
}

type composeNextStep struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Command string `json:"command,omitempty"`
}

// composePreviewTarget is the stack a preview is judged against; members is empty for a new one.
type composePreviewTarget struct {
	app     string
	members []store.DesiredService
	sent    []compose.PortChoice
}

// judgeComposePreview adds the ports, verdict items and next steps. It saves nothing.
func (rt *Router) judgeComposePreview(r *http.Request, body []byte, target composePreviewTarget, out *composePreviewResponse) error {
	// ref: 6655623f5f75
	for _, msg := range out.Errors {
		out.Items = append(out.Items, composeVerdictItem{ID: fmt.Sprintf("file:%d", len(out.Items)), Code: "invalid_compose", Status: verdictBlocked, Message: msg})
	}
	f, err := compose.Parse(body)
	if err != nil {
		out.Verdict = worstVerdict(out.Items)
		return nil
	}
	stored := rowChoices(target.app, target.members)
	suggestions := f.PortSuggestions()
	merged, err := mergePortChoices(f, stored, target.sent)
	if err != nil {
		out.Items = append(out.Items, invalidChoiceItem(err))
	}
	if err := rt.judgePorts(r, target, suggestions, stored, merged, out); err != nil {
		return err
	}
	for _, s := range suggestions {
		for _, key := range s.UncarriedRules {
			out.Items = append(out.Items, composeVerdictItem{ID: "rule:" + s.Service + ":" + key, Code: "rule_not_carried", Status: verdictChoice,
				Service: s.Service, Key: key, Message: "this rule is not carried over"})
		}
		if len(s.AccessControls) > 0 {
			out.Items = append(out.Items, composeVerdictItem{ID: "login:" + s.Service, Code: "login_not_carried", Status: verdictChoice,
				Service: s.Service, Key: "labels", Message: "this app was behind a login that will not carry over (" + strings.Join(s.AccessControls, ", ") + ")"})
		}
	}
	// Only the sent answers change the file; an open port read from a row is not re-validated here.
	sent, _ := resolveSentChoices(f, target.sent)
	present, _ := f.PartitionPortChoices(sent)
	if err := compose.ApplyChoices(f, present, compose.ChoiceOptions{}); err != nil {
		out.Items = append(out.Items, invalidChoiceItem(err))
	}
	out.NextSteps = composeNextSteps(out.Services, suggestions)
	out.Verdict = worstVerdict(out.Items)
	return nil
}

func invalidChoiceItem(err error) composeVerdictItem {
	return composeVerdictItem{ID: "choices", Code: "invalid_port_choice", Status: verdictBlocked, Key: "ports", Message: err.Error()}
}

// judgePorts fills each service's ports and reports taken host ports and choices the caller may not make.
func (rt *Router) judgePorts(r *http.Request, target composePreviewTarget, suggestions []compose.ServicePortSuggestion, stored, merged []compose.PortChoice, out *composePreviewResponse) error {
	app := target.app
	if app == "" {
		app = "compose-preview"
	}
	// Every member counts as this stack's own, so its current ports are not reported as taken.
	own := slices.Clone(target.members)
	for i := range own {
		own[i].HostPort, own[i].PublishedPorts = nil, nil
	}
	checks := envPositiveInt("APP_COMPOSE_PREVIEW_PORT_CHECKS_MAX", defaultPreviewPortChecksMax)
	visible := rt.portHolderVisible(r)
	for _, s := range suggestions {
		for _, suggested := range s.Ports {
			port := composePreviewPort{Suggestion: suggested}
			effective, answered := suggested, false
			if i := slices.IndexFunc(merged, func(c compose.PortChoice) bool { return portChoiceKey(c) == portChoiceKey(suggested) }); i >= 0 {
				effective, answered = merged[i], true
				port.Choice = &effective
			}
			if j := slices.IndexFunc(out.Services, func(v composePreviewService) bool { return v.Key == s.Service }); j >= 0 {
				out.Services[j].Ports = append(out.Services[j].Ports, port)
			}
			id := "port:" + portChoiceKey(effective)
			if effective.Exposes() && !slices.Contains(stored, effective) {
				denied, err := rt.firstDeniedRef(r, AbilityWriteSensitive, []resourceRef{appRef(app), appRef(app + "-" + s.Service)})
				if err != nil {
					return fmt.Errorf("authorize port choice: %w", err)
				}
				if denied != nil || rt.callerIsAgentOrLink(r) {
					out.Items = append(out.Items, composeVerdictItem{ID: id, Code: "exposure_not_allowed", Status: verdictBlocked, Service: s.Service, Key: "ports",
						Message: "you cannot open this port to the network, a person with " + AbilityWriteSensitive + " makes this choice"})
					continue
				}
			}
			if effective.Mode != compose.PortModeKeep || effective.HostPort == 0 || checks <= 0 {
				continue
			}
			checks--
			item, err := rt.judgeHostPort(r, app, target.members, own, s.Service, effective, visible)
			if err != nil {
				return err
			}
			if item == nil {
				continue
			}
			item.ID = id
			// A deploy only refuses a port it was told to publish.
			if !answered {
				item.Status = verdictChoice
			}
			out.Items = append(out.Items, *item)
		}
	}
	return nil
}

func (rt *Router) judgeHostPort(r *http.Request, app string, members, own []store.DesiredService, service string, c compose.PortChoice, visible func(portHolder) bool) (*composeVerdictItem, error) {
	next := store.DesiredService{Name: app + "-" + service}
	if i := slices.IndexFunc(members, func(m store.DesiredService) bool { return m.Name == next.Name }); i >= 0 {
		next.NodeID = members[i].NodeID
	}
	next.PublishedPorts = []spec.PublishedPort{{ContainerPort: c.ContainerPort, HostPort: c.HostPort, Protocol: c.Protocol, Bind: c.Bind}}
	all := append(slices.DeleteFunc(slices.Clone(own), func(m store.DesiredService) bool { return m.Name == next.Name }), next)
	err := rt.checkPublishedPorts(r.Context(), app, members, all)
	if err == nil {
		return nil, nil
	}
	var refusal *portRefusal
	if !errors.As(err, &refusal) {
		return nil, fmt.Errorf("check host port: %w", err)
	}
	item := &composeVerdictItem{Code: refusal.code, Status: verdictBlocked, Service: service, Key: "ports", Message: refusal.msg}
	if refusal.holder != nil {
		item.Message = refusal.unnamed
		if visible(*refusal.holder) {
			item.Message = refusal.named
		}
	}
	if refusal.port == 0 {
		return item, nil
	}
	free, err := rt.suggestHostPort(r.Context(), c.HostPort)
	if err != nil {
		return nil, fmt.Errorf("suggest host port: %w", err)
	}
	item.Code = "host_port_in_use"
	skip := c
	skip.Mode, skip.HostPort, skip.Bind, skip.Domain = compose.PortModeSkip, 0, "", ""
	item.Fix = &composeFix{Summary: "publish on another port or leave this one out", Options: []composeFixOption{{Label: "do not publish", Choice: skip}}}
	if free > 0 {
		other := c
		other.HostPort = free
		item.Fix.Options = append([]composeFixOption{{Label: fmt.Sprintf("use port %d", free), Choice: other}}, item.Fix.Options...)
	}
	return item, nil
}

func composeNextSteps(services []composePreviewService, suggestions []compose.ServicePortSuggestion) []composeNextStep {
	var out []composeNextStep
	if slices.ContainsFunc(services, func(s composePreviewService) bool { return len(s.Volumes) > 0 }) {
		out = append(out, composeNextStep{Code: "data_starts_empty", Message: "This starts with empty data. To bring existing data, move the running project over instead.",
			Command: "levelrail-cli import adopt move <path> <project> --yes"})
	}
	if slices.ContainsFunc(services, func(s composePreviewService) bool { return len(s.BindMounts) > 0 }) {
		out = append(out, composeNextStep{Code: "host_folders", Message: "Host folders in this file must already exist on the server with their content."})
	}
	proxy := slices.ContainsFunc(suggestions, func(s compose.ServicePortSuggestion) bool {
		return slices.ContainsFunc(s.Ports, func(c compose.PortChoice) bool { return c.HostPort == 80 || c.HostPort == 443 })
	})
	if proxy {
		out = append(out, composeNextStep{Code: "old_proxy", Message: "This file uses port 80 or 443. If an old proxy holds them, plan a takeover.",
			Command: "levelrail-cli import takeover plan"})
	}
	return out
}

func worstVerdict(items []composeVerdictItem) string {
	out := verdictOK
	for _, it := range items {
		if it.Status == verdictBlocked {
			return verdictBlocked
		}
		out = verdictChoice
	}
	return out
}
