package iac

import (
	"context"
	"net/http"

	"github.com/glincker/levelrail/internal/connprofile"
)

// wireProfile is one profile as the API lists it.
type wireProfile struct {
	ID             string            `json:"id"`
	Name           string            `json:"name"`
	Host           string            `json:"host"`
	Port           int               `json:"port"`
	User           string            `json:"user"`
	HostKey        string            `json:"hostKeyFingerprint"`
	Labels         map[string]string `json:"labels"`
	Provider       string            `json:"provider"`
	AccountID      string            `json:"accountId"`
	MachineID      string            `json:"machineId"`
	CredentialName string            `json:"credentialName"`
}

type connectionProfileSpec struct {
	Host           string            `yaml:"host"`
	Port           int               `yaml:"port"`
	User           string            `yaml:"user"`
	HostKey        string            `yaml:"hostKeyFingerprint"`
	Labels         map[string]string `yaml:"labels"`
	Provider       string            `yaml:"provider"`
	AccountID      string            `yaml:"accountId"`
	MachineID      string            `yaml:"machineId"`
	CredentialName string            `yaml:"credentialName"`
}

// buildConnectionProfile validates the document with the same rules as the API,
// so a secret shaped value is rejected before any plan is made.
func buildConnectionProfile(d *Document, s *issueSink) map[string]any {
	// ref: a9a3fce4c41f
	var sp connectionProfileSpec
	decodeSpec(d, &sp, s)
	p := connprofile.Profile{Name: d.Name, Host: sp.Host, Port: sp.Port, User: sp.User, HostKey: sp.HostKey, Labels: sp.Labels,
		Provider: sp.Provider, AccountID: sp.AccountID, MachineID: sp.MachineID, CredentialName: sp.CredentialName}
	if err := p.Validate(); err != nil {
		s.at("spec", "%v", err)
		return map[string]any{}
	}
	return profileFields(p)
}

// profileFields lists every field, so apply sets the whole profile and a plan shows real drift.
func profileFields(p connprofile.Profile) map[string]any {
	f := map[string]any{"provider": p.Provider, "port": p.Port, "labels": labelMap(p.Labels)}
	putIf(f, "host", p.Host)
	putIf(f, "user", p.User)
	putIf(f, "hostKeyFingerprint", p.HostKey)
	putIf(f, "accountId", p.AccountID)
	putIf(f, "machineId", p.MachineID)
	putIf(f, "credentialName", p.CredentialName)
	return f
}

func (l loader) connectionProfiles(ctx context.Context, res []*Resource) error {
	declared := false
	for _, r := range res {
		declared = declared || r.Kind == KindConnectionProfile
	}
	if !declared {
		return nil
	}
	var all []wireProfile
	if err := l.fetch(ctx, "connection-profiles", "list connection profiles", "/api/v1/connection-profiles", &all); err != nil {
		return err
	}
	for _, p := range all {
		l.st.profiles[p.Name] = p
	}
	return nil
}

// planConnectionProfile creates or updates only. It never deletes a profile and
// never adopts a machine; secrets cannot appear in a document.
func (p *planner) planConnectionProfile(r *Resource) {
	if p.deniedItem(r, "connection-profiles") {
		return
	}
	live, ok := p.st.profiles[r.Name]
	if !ok {
		body := map[string]any{"name": r.Name}
		for k, v := range r.Fields {
			body[k] = v
		}
		p.add(r, ActionCreate, addAll(r.Fields, nil), nil, func(ctx context.Context, x *executor) error {
			return x.do(ctx, http.MethodPost, "/api/v1/connection-profiles", body, nil)
		})
		return
	}
	liveFields := profileFields(connprofile.Profile{Host: live.Host, Port: live.Port, User: live.User, HostKey: live.HostKey, Labels: live.Labels,
		Provider: live.Provider, AccountID: live.AccountID, MachineID: live.MachineID, CredentialName: live.CredentialName})
	changes, _ := diffFields(r.Fields, liveFields, nil, false)
	if len(changes) == 0 {
		p.add(r, ActionNoop, nil, nil, nil)
		return
	}
	body := map[string]any{}
	for k, v := range r.Fields {
		body[k] = v
	}
	// PATCH treats a missing field as unchanged, so a field the file dropped is sent empty.
	for k := range liveFields {
		if _, kept := body[k]; !kept {
			body[k] = ""
		}
	}
	p.add(r, ActionUpdate, changes, nil, func(ctx context.Context, x *executor) error {
		return x.do(ctx, http.MethodPatch, "/api/v1/connection-profiles/"+esc(live.ID), body, nil)
	})
}
