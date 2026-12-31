package main

import (
	"flag"
	"io"
	"strings"
)

// refListFlags holds flags that take a comma separated list of ids or exact names.
var refListFlags = map[string]map[string]*refKind{
	"nodes apply-settings": {"to": refNode},
	"nodes certs renew":    {"node": refNode},
	"upgrade auto":         {"notify": refChannel},
}

func init() {
	add := func(flagName string, kind *refKind, labels ...string) {
		for _, label := range labels {
			if refFlags[label] == nil {
				refFlags[label] = map[string]refFlag{}
			}
			refFlags[label][flagName] = refFlag{kind: kind}
		}
	}
	add("target", refBackupTarget, "control-plane-backups standby set", "apps projects restore-point create",
		"apps settings predeploy-snapshot", "attention fix")
	add("target", refNode, "nodes retire", "nodes failure-resolve")
	add("node", refNode, "nodes failure", "compose move")
	add("project", refProject, "backups restore-as-new", "import repo apply", "channels attach", "dashboards list", "hub queue",
		"pipelines logs", "pipelines approve", "pipelines retry", "pipelines rerun", "pipelines cancel", "pipelines artifacts")
	for verb := range scopedVerbs {
		add("project", refProject, "pipelines scoped "+verb)
	}
}

func resolveAllRefFlags(prog string, fs *flag.FlagSet, jsonOut bool, stderr io.Writer) error {
	if err := resolveRefFlags(prog, fs, jsonOut, stderr); err != nil {
		return err
	}
	return resolveRefListFlags(prog, fs, stderr)
}

// resolveRefListFlags is resolveRefFlags for comma lists, with one list request per flag.
func resolveRefListFlags(prog string, fs *flag.FlagSet, stderr io.Writer) error {
	for name, kind := range refListFlags[strings.TrimPrefix(fs.Name(), prog+" ")] {
		f := fs.Lookup(name)
		if f == nil {
			continue
		}
		items := strings.Split(f.Value.String(), ",")
		named := false
		for i := range items {
			items[i] = strings.TrimSpace(items[i])
			named = named || (items[i] != "" && !kind.idShape.MatchString(items[i]))
		}
		if !named {
			continue
		}
		client, ctx, cancel, ok := pickerClient(prog, fs)
		if !ok {
			continue
		}
		refs, err := kind.list(ctx, client)
		cancel()
		if err != nil || len(refs) == 0 {
			continue
		}
		for i, item := range items {
			if item == "" || kind.idShape.MatchString(item) {
				continue
			}
			if items[i], err = matchRef(name, kind.noun, item, refs, stderr); err != nil {
				return err
			}
		}
		if err := fs.Set(name, strings.Join(items, ",")); err != nil {
			return err
		}
	}
	return nil
}
