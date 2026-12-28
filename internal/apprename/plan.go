// Package apprename plans what an app rename would carry over. It changes nothing.
package apprename

import (
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// Item actions.
const (
	ActionCopy   = "copy"
	ActionMove   = "move"
	ActionKeep   = "stays_behind"
	ActionManual = "manual"
)

// Item is one thing the rename touches.
type Item struct {
	Kind   string `json:"kind"`
	Name   string `json:"name,omitempty"`
	Action string `json:"action"`
	Detail string `json:"detail,omitempty"`
}

// Plan is the preview of renaming From to To.
type Plan struct {
	From     string   `json:"from"`
	To       string   `json:"to"`
	Possible bool     `json:"possible"`
	Problems []string `json:"problems"`
	Items    []Item   `json:"items"`
}

// Build describes the rename; taken says whether an app named to already exists.
func Build(svc store.DesiredService, to string, taken, hasGitSource bool) Plan {
	// ref: 61b82ecfdede
	p := Plan{From: svc.Name, To: to, Problems: []string{}, Items: []Item{}}
	if err := spec.ValidateNewAppName(to); err != nil {
		p.Problems = append(p.Problems, err.Error())
	}
	if taken {
		p.Problems = append(p.Problems, "an app with this name already exists")
	}
	if len(svc.BindMounts) > 0 {
		p.Problems = append(p.Problems, "the app mounts host folders, which two apps must not write at once")
	}
	add := func(kind, name, action, detail string) {
		p.Items = append(p.Items, Item{Kind: kind, Name: name, Action: action, Detail: detail})
	}
	add("settings", "", ActionCopy, "image, ports, resources, health check and hooks")
	if n := len(svc.Env) + len(svc.SecretEnv) + len(svc.DatabaseEnv) + len(svc.VaultEnv); n > 0 {
		add("env", "", ActionCopy, "environment variables and references; stored secret values must be checked")
	}
	for _, v := range svc.Volumes {
		add("volume", v.Name, ActionCopy, "data is copied while the old app is stopped, the old volume is kept")
	}
	for _, d := range svc.Domains {
		add("domain", d, ActionMove, "moves to the new app, the certificate may be issued again")
	}
	if hasGitSource {
		add("git_source", "", ActionManual, "connect the repository to the new app and update the webhook address")
	}
	add("history", "", ActionKeep, "deploy history, logs, metrics and backups stay on the old name")
	add("rules", "", ActionManual, "alerts, schedules and tokens that name the app must be updated")
	add("internal_address", svc.Name, ActionManual, "other apps reaching this one by name need the new name")
	p.Possible = len(p.Problems) == 0
	return p
}
