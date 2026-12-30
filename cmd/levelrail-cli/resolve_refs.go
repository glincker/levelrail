package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

// A flag listed in refFlags, or passed to resolveRefValues, takes an id or an exact name.

type namedRef struct{ id, name string }

type refKind struct {
	noun string
	// idShape matches values that need no lookup.
	idShape *regexp.Regexp
	list    func(context.Context, *Client) ([]namedRef, error)
}

func listRefs[T any](ctx context.Context, list func(context.Context) ([]T, error), ref func(T) namedRef) ([]namedRef, error) {
	// ref: 640dff4d8fe8
	rows, err := list(ctx)
	out := make([]namedRef, 0, len(rows))
	for _, r := range rows {
		if n := ref(r); n.id != "" {
			out = append(out, n)
		}
	}
	return out, err
}

// Id shapes come from the code that mints them; anything else costs one list request.
var (
	// internal/api/backup_targets.go mints "bkt_".
	refBackupTarget = &refKind{"backup target", regexp.MustCompile(`^bkt_`), func(ctx context.Context, c *Client) ([]namedRef, error) {
		return listRefs(ctx, c.ListBackupTargets, func(t backupTargetResource) namedRef { return namedRef{t.ID, t.Name} })
	}}
	// internal/alerting/notification_channel.go mints "chn_".
	refChannel = &refKind{"notification channel", regexp.MustCompile(`^chn_`), func(ctx context.Context, c *Client) ([]namedRef, error) {
		return listRefs(ctx, c.ListNotificationChannels, func(n notificationChannelResource) namedRef { return namedRef{n.ID, n.Name} })
	}}
	// internal/agent/server.go: a node id is 24 hex characters and no name may look like one.
	refNode = &refKind{"node", regexp.MustCompile(`^[0-9a-f]{24}$`), func(ctx context.Context, c *Client) ([]namedRef, error) {
		return listRefs(ctx, c.ListNodes, func(n nodeResource) namedRef { return namedRef{n.ID, n.Name} })
	}}
	// internal/api/storage_destinations.go mints destinations with the backup target generator, "bkt_".
	refStorage = &refKind{"storage destination", regexp.MustCompile(`^bkt_`), func(ctx context.Context, c *Client) ([]namedRef, error) {
		return listRefs(ctx, c.ListStorageDestinations, func(d apiclient.StorageDestination) namedRef { return namedRef{d.ID, d.Name} })
	}}
	// internal/api/projects.go mints "proj_".
	refProject = &refKind{"project", regexp.MustCompile(`^proj_`), func(ctx context.Context, c *Client) ([]namedRef, error) {
		return listRefs(ctx, c.ListProjects, func(p projectResource) namedRef { return namedRef{p.ID, p.Name} })
	}}
	refStatusComponent = &refKind{"status page component", nil, func(ctx context.Context, c *Client) ([]namedRef, error) {
		return listRefs(ctx, c.ListStatusComponents, func(s apiclient.StatusComponent) namedRef { return namedRef{s.ID, s.DisplayName} })
	}}
)

func (k *refKind) isID(value string) bool { return k.idShape != nil && k.idShape.MatchString(value) }

// resolveRefValues is resolveRefFlags for a repeatable or comma separated flag: one list request
// covers every value, and none when all of them are ids already.
func resolveRefValues(ctx context.Context, c *Client, kind *refKind, flagName string, values []string, stderr io.Writer) ([]string, error) {
	if !slices.ContainsFunc(values, func(v string) bool { return !kind.isID(v) }) {
		return values, nil
	}
	refs, err := kind.list(ctx, c)
	if err != nil || len(refs) == 0 {
		return values, nil //nolint:nilerr // an unreadable list leaves the values for the server to judge
	}
	out := slices.Clone(values)
	for i, v := range out {
		if kind.isID(v) {
			continue
		}
		if out[i], err = matchRef(flagName, kind.noun, v, refs, stderr); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// refAlertRule looks up rules by name on the given apps, or on every app when none is given.
func refAlertRule(apps []string) *refKind {
	// internal/alerting/rules.go mints 24 hex characters.
	return &refKind{"alert rule", regexp.MustCompile(`^[0-9a-f]{24}$`), func(ctx context.Context, c *Client) ([]namedRef, error) {
		names := apps
		if len(names) == 0 {
			all, err := c.ListApps(ctx)
			if err != nil {
				return nil, err
			}
			for _, a := range all {
				names = append(names, a.Name)
			}
		}
		var out []namedRef
		for _, app := range names {
			rules, err := c.ListAlertRules(ctx, app)
			if err != nil {
				return nil, err
			}
			for _, r := range rules {
				out = append(out, namedRef{r.ID, r.Name})
			}
		}
		return out, nil
	}}
}

type refFlag struct {
	kind *refKind
	// fillMissing is set only where the command always needs the flag.
	fillMissing bool
}

// refFlags is keyed by command label. Only plain string flags belong here.
var refFlags = map[string]map[string]refFlag{
	"alerts routes create":               {"channel": {kind: refChannel}, "project": {kind: refProject}},
	"alerts routes update":               {"channel": {kind: refChannel}, "project": {kind: refProject}},
	"app-volume-backups schedule set":    {"target": {refBackupTarget, true}},
	"app-volume-backups trigger":         {"target": {refBackupTarget, true}},
	"apps alerts template":               {"channel": {kind: refChannel}},
	"apps alerts create":                 {"channel-id": {kind: refChannel}},
	"apps alerts update":                 {"channel-id": {kind: refChannel}},
	"apps deploy-notify-targets create":  {"channel-id": {refChannel, true}},
	"databases sql-report":               {"channel": {kind: refChannel}},
	"logs alert-from":                    {"channel": {kind: refChannel}},
	"alerts log-rules create":            {"channel": {kind: refChannel}},
	"oncall schedules create":            {"channel": {kind: refChannel}},
	"oncall override add":                {"channel": {kind: refChannel}},
	"apps build-cache set":               {"target": {refStorage, true}},
	"apps create":                        {"node-id": {kind: refNode}},
	"assets buckets create":              {"target": {refStorage, true}, "project": {kind: refProject}},
	"control-plane-backups schedule set": {"destination": {kind: refStorage}, "copy-destination": {kind: refStorage}},
	"databases create":                   {"node-id": {kind: refNode}, "backup-target": {kind: refBackupTarget}},
	"logs archive set":                   {"target": {refStorage, true}},
	"logs dump":                          {"target": {kind: refStorage}},
	"logs fetch":                         {"target": {kind: refStorage}},
	"logs ls":                            {"target": {kind: refStorage}},
	"storage buckets create":             {"destination": {kind: refStorage}},
	"apps backups run":                   {"target": {refBackupTarget, true}},
	"apps backups schedule set":          {"target": {refBackupTarget, true}},
	"backups protect":                    {"target": {kind: refBackupTarget}},
	"backups protect-all":                {"target": {refBackupTarget, true}},
	"backups schedule set":               {"target": {refBackupTarget, true}},
	"backups trigger":                    {"target": {kind: refBackupTarget}},
	"databases clone":                    {"target": {kind: refBackupTarget}, "project": {kind: refProject}},
	"databases export":                   {"target": {kind: refBackupTarget}},
	"databases pull":                     {"target": {kind: refBackupTarget}},
	"environments compare":               {"project": {kind: refProject}},
	"nodes drain":                        {"target": {kind: refNode}},
	"pages notify set":                   {"channel": {kind: refChannel}},
	"pitr base-backups trigger":          {"target": {refBackupTarget, true}},
	"templates install":                  {"project": {kind: refProject}, "backup-target": {kind: refBackupTarget}},
}

// matchRef picks by id first, then by exact name. An unknown value goes to the server unchanged,
// since a list can be scoped or stale; only a name two resources share is refused.
func matchRef(flagName, noun, value string, refs []namedRef, stderr io.Writer) (string, error) {
	var named []string
	for _, r := range refs {
		if r.id == value {
			return value, nil
		}
		if r.name == value {
			named = append(named, r.id)
		}
	}
	switch len(named) {
	case 1:
		return named[0], nil
	case 0:
		names := make([]string, len(refs))
		for i, r := range refs {
			names[i] = r.name
		}
		note := fmt.Sprintf("no %s named %q", noun, value)
		if near := closestMatches(names, value); len(near) > 0 {
			note += ", closest: " + strings.Join(near, ", ")
		}
		_, _ = fmt.Fprintln(stderr, note)
		return value, nil
	}
	return "", newValidationError("--%s %q matches %d %ss: %s. Pass an id", flagName, value, len(named), noun, strings.Join(named, ", "))
}

// chooseRef fills a required value that was left out: the only one, or the one picked on a terminal.
func chooseRef(flagName, noun string, refs []namedRef, ask bool, stderr io.Writer) (string, error) {
	if len(refs) == 1 {
		_, _ = fmt.Fprintf(stderr, "using %s %s, the only one\n", noun, refs[0].name)
		return refs[0].id, nil
	}
	rows := make([]string, len(refs))
	for i, r := range refs {
		rows[i] = r.name + " (" + r.id + ")"
	}
	if ask {
		if picked, ok := pickName(rows, stdinSource, stderr, "a "+noun); ok {
			return refs[slices.Index(rows, picked)].id, nil
		}
	}
	return "", newValidationError("--%s is required, choose one of: %s", flagName, strings.Join(rows, ", "))
}

// resolveRefFlags rewrites names to ids after parsing. A list that cannot be read, or is
// empty, leaves the value alone. Each unresolved value costs one request.
func resolveRefFlags(prog string, fs *flag.FlagSet, jsonOut bool, stderr io.Writer) error {
	for name, ref := range refFlags[strings.TrimPrefix(fs.Name(), prog+" ")] {
		f := fs.Lookup(name)
		if f == nil {
			continue
		}
		value := f.Value.String()
		missing := value == "" && ref.fillMissing
		if !missing && (value == "" || ref.kind.isID(value)) {
			continue
		}
		client, ctx, cancel, ok := pickerClient(prog, fs)
		if !ok {
			continue
		}
		refs, err := ref.kind.list(ctx, client)
		cancel()
		if err != nil || len(refs) == 0 {
			continue
		}
		var out string
		if missing {
			out, err = chooseRef(name, ref.kind.noun, refs, deployFixAsks(stdinSource, false, jsonOut), stderr)
		} else {
			out, err = matchRef(name, ref.kind.noun, value, refs, stderr)
		}
		if err == nil && out != value {
			err = fs.Set(name, out)
		}
		if err != nil {
			return err
		}
	}
	return nil
}
