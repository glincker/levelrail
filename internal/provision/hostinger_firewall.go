package provision

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
)

type hostingerRuleDoc struct {
	ID           int64  `json:"id"`
	Action       string `json:"action"`
	Protocol     string `json:"protocol"`
	Port         string `json:"port"`
	Source       string `json:"source"`
	SourceDetail string `json:"source_detail"`
}

func (r hostingerRuleDoc) rule() FirewallRule {
	// ref: 45c2c8ea16f3
	src := r.SourceDetail
	if r.Source == "any" || src == "" {
		src = "any"
	}
	return FirewallRule{ID: strconv.FormatInt(r.ID, 10), Protocol: r.Protocol, Port: r.Port, Source: src}
}

func ruleKey(r FirewallRule) string {
	return strings.ToLower(r.Protocol) + "|" + r.Port + "|" + strings.ToLower(r.Source)
}

func hostingerFirewallPath(id string) string { return "/api/vps/v1/firewall/" + id }

// FirewallState reads one firewall group.
func (h *Hostinger) FirewallState(ctx context.Context, firewallID string) (FirewallState, error) {
	if err := validNumericInstanceID(firewallID); err != nil {
		return FirewallState{}, err
	}
	var d struct {
		ID       int64              `json:"id"`
		Name     string             `json:"name"`
		IsSynced bool               `json:"is_synced"`
		Rules    []hostingerRuleDoc `json:"rules"`
	}
	if err := h.do(ctx, http.MethodGet, hostingerFirewallPath(firewallID), nil, &d); err != nil {
		return FirewallState{}, err
	}
	st := FirewallState{ID: strconv.FormatInt(d.ID, 10), Name: d.Name, Synced: d.IsSynced}
	for _, r := range d.Rules {
		st.Rules = append(st.Rules, r.rule())
	}
	return st, nil
}

// SyncFirewall adds missing desired rules, deletes owned rules no longer
// desired, and applies the group. Rules the product does not own are never
// changed, and no group is created or activated.
func (h *Hostinger) SyncFirewall(ctx context.Context, firewallID string, owned, desired []FirewallRule) ([]FirewallRule, error) {
	st, err := h.FirewallState(ctx, firewallID)
	if err != nil {
		return nil, err
	}
	existing := map[string]FirewallRule{}
	for _, r := range st.Rules {
		existing[ruleKey(r)] = r
	}
	want := map[string]bool{}
	for _, r := range desired {
		if r.Protocol == "" || r.Port == "" || r.Source == "" {
			return nil, classify(ErrInstanceInvalid, "rule", errors.New("provision: firewall rule is incomplete"))
		}
		want[ruleKey(r)] = true
	}
	// A rule counts as ours only while the provider still holds it under the id we stored.
	ownedKeys := map[string]bool{}
	for _, r := range owned {
		if cur, ok := existing[ruleKey(r)]; ok && r.ID != "" && cur.ID == r.ID {
			ownedKeys[ruleKey(r)] = true
		}
	}
	changed := false
	for k := range ownedKeys {
		cur := existing[k]
		if want[k] {
			continue
		}
		path := hostingerFirewallPath(firewallID) + "/rules/" + cur.ID
		if err := h.do(ctx, http.MethodDelete, path, nil, nil); err != nil {
			return nil, err
		}
		changed = true
	}
	var now []FirewallRule
	for _, r := range desired {
		k := ruleKey(r)
		if cur, ok := existing[k]; ok {
			// An identical rule someone else made stays theirs.
			if ownedKeys[k] {
				now = append(now, cur)
			}
			continue
		}
		body := map[string]string{"protocol": r.Protocol, "port": r.Port, "source": "any", "source_detail": "any"}
		if !strings.EqualFold(r.Source, "any") {
			body["source"], body["source_detail"] = "custom", r.Source
		}
		if err := h.do(ctx, http.MethodPost, hostingerFirewallPath(firewallID)+"/rules", body, nil); err != nil {
			return nil, err
		}
		changed = true
		now = append(now, r)
	}
	if changed {
		if err := h.do(ctx, http.MethodPost, hostingerFirewallPath(firewallID)+"/sync", nil, nil); err != nil {
			return nil, err
		}
	}
	return h.resolveOwned(ctx, firewallID, now, changed)
}

// resolveOwned re-reads the group so newly created rules carry their ids.
func (h *Hostinger) resolveOwned(ctx context.Context, firewallID string, now []FirewallRule, reread bool) ([]FirewallRule, error) {
	if !reread {
		return now, nil
	}
	st, err := h.FirewallState(ctx, firewallID)
	if err != nil {
		return nil, err
	}
	byKey := map[string]FirewallRule{}
	for _, r := range st.Rules {
		byKey[ruleKey(r)] = r
	}
	out := make([]FirewallRule, 0, len(now))
	for _, r := range now {
		if cur, ok := byKey[ruleKey(r)]; ok {
			out = append(out, cur)
		}
	}
	return out, nil
}
