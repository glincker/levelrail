package iac

import (
	"fmt"
	"strings"
)

// AppPolicyInput is what a deploy policy judges for one declared App.
type AppPolicyInput struct {
	Name          string
	ProjectID     string
	EnvironmentID string
	Image         string
	MemoryBytes   int64
	NanoCPUs      int64
	HasReadiness  bool
	Labels        map[string]string
	Replicas      int
}

// PolicyFinding is one rule an App breaks. Blocking findings fail the plan
// item, the rest become warnings. Messages never carry secret values.
type PolicyFinding struct {
	Code       string
	Message    string
	NextAction string
	Blocking   bool
	// AboutImage marks a rule on the image itself, which a repository build does not
	// have yet. It is reported as not checked, with Code naming the rule.
	AboutImage bool
}

// AppPolicyFunc reports the deploy policy findings for a declared App. The
// plan never applies an override: only an interactive deploy can.
type AppPolicyFunc func(AppPolicyInput) ([]PolicyFinding, error)

// policyAppliesTo reports whether the change would redeploy the image: a new
// App, or an update that changes the image or what is built into one.
func policyAppliesTo(action Action, changes []FieldChange) bool {
	if action == ActionCreate {
		return true
	}
	for _, c := range changes {
		if c.Path == "image" || topKey(c.Path) == "source" || topKey(c.Path) == "build" {
			return true
		}
	}
	return false
}

// checkAppPolicy turns deploy policy findings into plan warnings, or fails
// the item when a finding blocks.
func (p *planner) checkAppPolicy(it *item, f map[string]any, live *liveApp) {
	if p.opts.AppPolicy == nil || !policyAppliesTo(it.Action, it.Fields) {
		return
	}
	var af appFields
	if err := remarshal(f, &af); err != nil {
		return
	}
	in := AppPolicyInput{Name: it.Name, Image: af.Image, Labels: af.Labels, Replicas: af.Replicas,
		HasReadiness: af.Health != nil && af.Health.Readiness != nil}
	if r := resourcesToStore(af.Resources); r != nil {
		in.MemoryBytes, in.NanoCPUs = r.MemoryBytes, r.NanoCPUs
	}
	if live != nil {
		in.ProjectID, in.EnvironmentID = live.wire.ProjectID, live.wire.EnvironmentID
	}
	if pr, ok := p.st.projects[af.Project]; ok {
		in.ProjectID = pr.ID
	}
	if e, ok := p.st.envs[envKey(af.Project, af.Environment)]; ok {
		in.EnvironmentID = e.ID
	}
	found, err := p.opts.AppPolicy(in)
	if err != nil {
		it.Action, it.Code, it.exec = ActionError, CodeItemFailed, nil
		it.Reason = "deploy policy could not be read: " + err.Error()
		return
	}
	var blocking, unchecked []string
	for _, v := range found {
		if v.AboutImage && af.Source != nil {
			unchecked = append(unchecked, v.Code)
			continue
		}
		line := fmt.Sprintf("deploy policy %s: %s. %s", v.Code, v.Message, v.NextAction)
		if v.Blocking {
			blocking = append(blocking, line)
			continue
		}
		it.Warnings = append(it.Warnings, line)
	}
	if len(unchecked) > 0 {
		it.Warnings = append(it.Warnings, "these deploy policy rules judge the built image, so this plan does not check them for a build from a repository: "+strings.Join(unchecked, ", "))
	}
	if len(blocking) > 0 {
		it.Action, it.Code, it.exec = ActionError, CodeItemFailed, nil
		it.Reason = strings.Join(blocking, "; ")
	}
}
