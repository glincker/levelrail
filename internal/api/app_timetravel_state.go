package api

import (
	"errors"
	"slices"
	"sort"
	"time"

	"github.com/glincker/levelrail/internal/configrev"
	"github.com/glincker/levelrail/internal/store"
)

// errNoHistory means T is earlier than the first recorded revision.
var errNoHistory = errors.New("no recorded state at or before that time")

// ttRevision names the config revision in force at T.
type ttRevision struct {
	N     int       `json:"n"`
	At    time.Time `json:"at"`
	Actor string    `json:"actor"`
}

// ttDeploy is the nearest successful deploy at or before T.
type ttDeploy struct {
	ID          string    `json:"id"`
	Image       string    `json:"image"`
	ImageDigest string    `json:"image_digest,omitempty"`
	CommitSHA   string    `json:"commit_sha,omitempty"`
	Source      string    `json:"source,omitempty"`
	StartedAt   time.Time `json:"started_at"`
}

// ttState is the app as it was at T. Env carries key names only, never values.
type ttState struct {
	App        string                  `json:"app"`
	At         time.Time               `json:"at"`
	Revision   ttRevision              `json:"revision"`
	Deploy     *ttDeploy               `json:"deploy,omitempty"`
	EnvKeys    []string                `json:"env_keys"`
	SecretRefs []string                `json:"secret_refs"`
	Domains    []string                `json:"domains"`
	Replicas   int                     `json:"replicas"`
	Strategy   string                  `json:"strategy,omitempty"`
	Resources  *store.ServiceResources `json:"resources,omitempty"`
	Health     *store.ServiceHealth    `json:"health,omitempty"`
	snapshot   configrev.Snapshot
}

// ttDiff is the typed difference between two states.
type ttDiff struct {
	App          string                  `json:"app"`
	From         time.Time               `json:"from"`
	To           time.Time               `json:"to"`
	FromRevision int                     `json:"from_revision"`
	ToRevision   int                     `json:"to_revision"`
	Changes      []configrev.FieldChange `json:"changes"`
}

// At returns the state at t. revs may be in any order.
func ttAt(app string, revs []store.AppConfigRevision, attempts []store.DeployAttempt, t time.Time) (ttState, error) {
	// ref: 3074b6e62cc3
	var pick *store.AppConfigRevision
	for i := range revs {
		r := &revs[i]
		if r.At.After(t) {
			continue
		}
		if pick == nil || r.N > pick.N {
			pick = r
		}
	}
	if pick == nil {
		return ttState{}, errNoHistory
	}
	snap, err := configrev.Unmarshal(pick.Snapshot)
	if err != nil {
		return ttState{}, err
	}
	st := ttState{
		App:        app,
		At:         t,
		Revision:   ttRevision{N: pick.N, At: pick.At, Actor: pick.Actor},
		EnvKeys:    envKeys(snap),
		SecretRefs: secretNames(snap),
		Domains:    slices.Clone(snap.Domains),
		Replicas:   snap.Replicas,
		Strategy:   snap.Strategy,
		Resources:  snap.Resources,
		Health:     snap.Health,
		snapshot:   snap,
	}
	if st.Domains == nil {
		st.Domains = []string{}
	}
	if d := nearestDeploy(attempts, t); d != nil {
		st.Deploy = d
	}
	return st, nil
}

func envKeys(s configrev.Snapshot) []string {
	keys := make([]string, 0, len(s.Env)+len(s.EnvMasked))
	for k := range s.Env {
		keys = append(keys, k)
	}
	keys = append(keys, s.EnvMasked...)
	sort.Strings(keys)
	return slices.Compact(keys)
}

func secretNames(s configrev.Snapshot) []string {
	out := make([]string, 0, len(s.SecretEnv))
	for _, r := range s.SecretEnv {
		out = append(out, r.Name)
	}
	sort.Strings(out)
	return out
}

func nearestDeploy(attempts []store.DeployAttempt, t time.Time) *ttDeploy {
	var best *store.DeployAttempt
	for i := range attempts {
		a := &attempts[i]
		if a.Status != store.DeployAttemptStatusSucceeded || a.StartedAt.After(t) {
			continue
		}
		if best == nil || a.StartedAt.After(best.StartedAt) {
			best = a
		}
	}
	if best == nil {
		return nil
	}
	return &ttDeploy{ID: best.ID, Image: best.Image, ImageDigest: best.ImageDigest, CommitSHA: best.CommitSHA, Source: best.Source, StartedAt: best.StartedAt}
}

// ttCompare diffs two states: config fields plus the deployed image and commit.
func ttCompare(from, to ttState) ttDiff {
	changes := configrev.Diff(from.snapshot, to.snapshot)
	if changes == nil {
		changes = []configrev.FieldChange{}
	}
	fd, td := from.Deploy, to.Deploy
	changes = appendDeployChange(changes, "image", deployField(fd, func(d *ttDeploy) string { return d.Image }), deployField(td, func(d *ttDeploy) string { return d.Image }))
	changes = appendDeployChange(changes, "digest", deployField(fd, func(d *ttDeploy) string { return d.ImageDigest }), deployField(td, func(d *ttDeploy) string { return d.ImageDigest }))
	changes = appendDeployChange(changes, "commit", deployField(fd, func(d *ttDeploy) string { return d.CommitSHA }), deployField(td, func(d *ttDeploy) string { return d.CommitSHA }))
	return ttDiff{App: to.App, From: from.At, To: to.At, FromRevision: from.Revision.N, ToRevision: to.Revision.N, Changes: changes}
}

func deployField(d *ttDeploy, f func(*ttDeploy) string) string {
	if d == nil {
		return ""
	}
	return f(d)
}

func appendDeployChange(c []configrev.FieldChange, field, from, to string) []configrev.FieldChange {
	if from == to {
		return c
	}
	return append(c, configrev.FieldChange{Kind: "deploy", Field: field, From: from, To: to})
}
