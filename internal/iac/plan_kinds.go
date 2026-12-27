package iac

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/loadbalancer"
)

var additiveEnv = map[string]bool{"env": true}

func envOf(r *Resource) map[string]string {
	switch t := r.Fields["env"].(type) {
	case map[string]string:
		return t
	case map[string]any:
		out := make(map[string]string, len(t))
		for k, v := range t {
			out[k] = fmt.Sprint(v)
		}
		return out
	}
	return nil
}

func (p *planner) envDiff(r *Resource, live map[string]string, extra, liveExtra map[string]any) (changes, kept []FieldChange) {
	want := map[string]any{}
	liveMap := map[string]any{}
	for k, v := range liveExtra {
		liveMap[k] = v
	}
	if e := envOf(r); len(e) > 0 {
		want["env"] = toMap(e)
	}
	if len(live) > 0 {
		liveMap["env"] = toMap(live)
	}
	for k, v := range extra {
		want[k] = v
	}
	return diffFields(want, liveMap, additiveEnv, false)
}

func mergeEnv(live, desired map[string]string) map[string]string {
	out := make(map[string]string)
	for k, v := range live {
		out[k] = v
	}
	for k, v := range desired {
		out[k] = v
	}
	return out
}

func (p *planner) planProject(r *Resource) {
	if p.ledgerGate(r) {
		return
	}
	defer p.ledgerNote(r)
	if p.deniedItem(r, "projects") || p.deniedItem(r, "projects/"+r.Name) {
		return
	}
	live, ok := p.st.projects[r.Name]
	env := envOf(r)
	if !ok {
		p.add(r, ActionCreate, addAll(r.Fields, additiveEnv), nil, func(ctx context.Context, x *executor) error {
			var out wireProject
			if err := x.do(ctx, http.MethodPost, "/api/v1/projects", map[string]string{"name": r.Name}, &out); err != nil {
				return err
			}
			x.projectIDs[r.Name] = out.ID
			return x.putEnv(ctx, "/api/v1/projects/"+esc(out.ID)+"/env", nil, env)
		})
		return
	}
	changes, kept := p.envDiff(r, p.st.projectEnv[r.Name], nil, nil)
	if len(changes) == 0 {
		p.add(r, ActionNoop, nil, kept, nil)
		return
	}
	p.add(r, ActionUpdate, changes, kept, func(ctx context.Context, x *executor) error {
		return x.putEnv(ctx, "/api/v1/projects/"+esc(live.ID)+"/env", p.st.projectEnv[r.Name], env)
	})
}

func (p *planner) planEnvironment(r *Resource) {
	if p.ledgerGate(r) {
		return
	}
	defer p.ledgerNote(r)
	if p.deniedItem(r, "environments/"+r.Scope) || p.deniedItem(r, r.Key()) {
		return
	}
	if !p.projectKnown(r.Scope) {
		p.failCode(r, CodeRefProjectMissing, "project %q does not exist and is not declared in the files", r.Scope)
		return
	}
	protected, _ := r.Fields["protected"].(bool)
	live, ok := p.st.envs[envKey(r.Scope, r.Name)]
	env := envOf(r)
	if !ok {
		p.add(r, ActionCreate, addAll(r.Fields, additiveEnv), nil, func(ctx context.Context, x *executor) error {
			pid, err := x.projectID(r.Scope)
			if err != nil {
				return err
			}
			var out wireEnvironment
			body := map[string]any{"name": r.Name, "protected": protected}
			if err := x.do(ctx, http.MethodPost, "/api/v1/projects/"+esc(pid)+"/environments", body, &out); err != nil {
				return err
			}
			x.envIDs[envKey(r.Scope, r.Name)] = out.ID
			return x.putEnv(ctx, "/api/v1/environments/"+esc(out.ID)+"/env", nil, env)
		})
		return
	}
	extra := map[string]any{}
	if protected {
		extra["protected"] = true
	}
	liveExtra := map[string]any{}
	if live.Protected {
		liveExtra["protected"] = true
	}
	changes, kept := p.envDiff(r, p.st.envEnv[envKey(r.Scope, r.Name)], extra, liveExtra)
	if len(changes) == 0 {
		p.add(r, ActionNoop, nil, kept, nil)
		return
	}
	p.add(r, ActionUpdate, changes, kept, func(ctx context.Context, x *executor) error {
		if live.Protected != protected {
			if err := x.do(ctx, http.MethodPatch, "/api/v1/environments/"+esc(live.ID), map[string]bool{"protected": protected}, nil); err != nil {
				return err
			}
		}
		return x.putEnv(ctx, "/api/v1/environments/"+esc(live.ID)+"/env", p.st.envEnv[envKey(r.Scope, r.Name)], env)
	})
}

func (p *planner) planTag(r *Resource) {
	if p.ledgerGate(r) {
		return
	}
	defer p.ledgerNote(r)
	if p.deniedItem(r, "tags") {
		return
	}
	if _, ok := p.st.tags[r.Name]; ok {
		p.add(r, ActionNoop, nil, nil, nil)
		return
	}
	p.add(r, ActionCreate, nil, nil, func(ctx context.Context, x *executor) error {
		_, err := x.ensureTag(ctx, r.Name)
		return err
	})
}

func (p *planner) planDatabase(r *Resource) {
	if p.ledgerGate(r) {
		return
	}
	defer p.ledgerNote(r)
	if p.deniedItem(r, "databases") {
		return
	}
	project := stringField(r.Fields, "project")
	if project != "" && !p.projectKnown(project) {
		p.failCode(r, CodeRefProjectMissing, "project %q does not exist and is not declared in the files", project)
		return
	}
	wantPooler, poolerDeclared := r.Fields["pooler"].(bool)
	wantPool, wantMax := intField(r.Fields, "pooler_pool_size"), intField(r.Fields, "pooler_max_client_conn")
	live, ok := p.st.databases[r.Name]
	var liveRef *wireDatabase
	if ok {
		liveRef = &live
	}
	backupCh, backupOK := p.planBackup(r, liveRef)
	if !backupOK {
		return
	}
	wantBackup := backupField(r.Fields)
	node := databaseNode(r.Fields)
	nodeID, nodeOK := p.databaseNodeID(r, node)
	if !nodeOK {
		return
	}
	if !ok {
		p.add(r, ActionCreate, addAll(r.Fields, nil), nil, func(ctx context.Context, x *executor) error {
			body := map[string]string{"name": r.Name, "engine": stringField(r.Fields, "engine"), "version": stringField(r.Fields, "version")}
			if nodeID != "" {
				body["node_id"] = nodeID
			}
			if err := x.do(ctx, http.MethodPost, "/api/v1/databases", body, nil); err != nil {
				return err
			}
			if err := x.setDatabaseProject(ctx, r.Name, project); err != nil {
				return err
			}
			if wantPooler {
				if err := x.setDatabasePooler(ctx, r.Name, true, wantPool, wantMax); err != nil {
					return err
				}
			}
			if wantBackup != nil {
				return x.setDatabaseBackup(ctx, r.Name, wantBackup, nil)
			}
			return nil
		})
		return
	}
	if e := stringField(r.Fields, "engine"); e != live.Engine {
		p.failCode(r, CodeImmutableField, "engine cannot change (live %s, declared %s); databases hold data, recreate it deliberately", live.Engine, e)
		return
	}
	if v := stringField(r.Fields, "version"); v != "" && v != "latest" && v != live.Version {
		p.failCode(r, CodeImmutableField, "version cannot change through apply (live %s, declared %s)", live.Version, v)
		return
	}
	if node != "" && nodeID != live.NodeID {
		p.failCode(r, CodeImmutableField, "database %s does not run on node %s and apply never moves its data; move it from the database page or the CLI, or fix the node name", r.Name, node)
		return
	}
	var ch []FieldChange
	projectChanged := project != "" && p.st.projectsByID[live.ProjectID].Name != project
	if projectChanged {
		ch = append(ch, FieldChange{Path: "project", Op: OpChange, Old: p.st.projectsByID[live.ProjectID].Name, New: project})
	}
	poolerChanged := poolerDeclared && wantPooler != live.Pooler
	if poolerChanged {
		ch = append(ch, FieldChange{Path: "pooler.enabled", Op: OpChange, Old: strconv.FormatBool(live.Pooler), New: strconv.FormatBool(wantPooler)})
	}
	if poolerDeclared && wantPooler && wantPool != live.PoolSize {
		poolerChanged = true
		ch = append(ch, FieldChange{Path: "pooler.pool_size", Op: OpChange, Old: strconv.Itoa(live.PoolSize), New: strconv.Itoa(wantPool)})
	}
	if poolerDeclared && wantPooler && wantMax != live.MaxConn {
		poolerChanged = true
		ch = append(ch, FieldChange{Path: "pooler.max_client_conn", Op: OpChange, Old: strconv.Itoa(live.MaxConn), New: strconv.Itoa(wantMax)})
	}
	ch = append(ch, backupCh...)
	if len(ch) == 0 {
		p.add(r, ActionNoop, nil, nil, nil)
		return
	}
	p.add(r, ActionUpdate, ch, nil, func(ctx context.Context, x *executor) error {
		if len(backupCh) > 0 {
			if err := x.setDatabaseBackup(ctx, r.Name, wantBackup, &live); err != nil {
				return err
			}
		}
		if projectChanged {
			if err := x.setDatabaseProject(ctx, r.Name, project); err != nil {
				return err
			}
		}
		if poolerChanged {
			return x.setDatabasePooler(ctx, r.Name, wantPooler, wantPool, wantMax)
		}
		return nil
	})
}

func (p *planner) planDomain(r *Resource) {
	if p.ledgerGate(r) {
		return
	}
	defer p.ledgerNote(r)
	app := stringField(r.Fields, "app")
	if p.deniedItem(r, resourceKey(KindApp, "", app)) {
		return
	}
	if !p.appKnown(app) {
		p.failCode(r, CodeRefAppMissing, "app %q does not exist and is not declared in the files", app)
		return
	}
	if p.deniedItem(r, r.Key()) {
		return
	}
	attached := p.st.hostAttached(app, r.Name)
	secret := func(name string) (string, bool) { return p.secretValue(app, name) }
	diff, err := domainSectionChanges(r, p.st.domains[r.Name], secret)
	if err != nil {
		var missing *missingSecretError
		if errors.As(err, &missing) {
			p.failCode(r, CodeRefSecretMissing, "%v", err)
		} else {
			p.failCode(r, CodeReadFailed, "compare domain settings: %v", err)
		}
		return
	}
	if !p.domainAllowed(r, app, diff) {
		return
	}
	changes := diff.changes
	action := ActionUpdate
	if !attached {
		action = ActionCreate
		changes = append([]FieldChange{{Path: "app", Op: OpAdd, New: app}}, changes...)
	} else if len(diff.writes) == 0 {
		p.add(r, ActionNoop, nil, nil, nil)
		return
	}
	it := p.add(r, action, changes, nil, func(ctx context.Context, x *executor) error {
		if x.appsFailed[app] {
			return fmt.Errorf("app %s was not applied", app)
		}
		return x.syncDomain(ctx, app, r, diff.loosened, attached, secret)
	})
	if len(diff.loosened) > 0 {
		it.Reason = DomainWeakenReason + ": " + reasonsOf(diff.loosened)
	}
}

func (p *planner) planLB(r *Resource) {
	if p.ledgerGate(r) {
		return
	}
	defer p.ledgerNote(r)
	if p.deniedItem(r, r.Key()) || p.deniedItem(r, resourceKey(KindApp, "", r.Name)) {
		return
	}
	if !p.appKnown(r.Name) {
		p.failCode(r, CodeRefAppMissing, "app %q does not exist and is not declared in the files", r.Name)
		return
	}
	put := func(ctx context.Context, x *executor) error {
		return x.do(ctx, http.MethodPut, "/api/v1/apps/"+esc(r.Name)+"/loadbalancer", r.Fields, nil)
	}
	lb := p.st.lbs[r.Name]
	if !lb.Configured {
		p.add(r, ActionCreate, addAll(r.Fields, nil), nil, put)
		return
	}
	var cfg loadbalancer.Config
	if err := remarshal(lb.Config, &cfg); err != nil {
		p.failCode(r, CodeReadFailed, "read live load balancer: %v", err)
		return
	}
	changes, _ := diffFields(r.Fields, toMap(cfg.Defaults()), nil, false)
	if len(changes) == 0 {
		p.add(r, ActionNoop, nil, nil, nil)
		return
	}
	p.add(r, ActionUpdate, changes, nil, put)
}

func (p *planner) planPipeline(r *Resource) {
	if p.ledgerGate(r) {
		return
	}
	defer p.ledgerNote(r)
	if p.deniedItem(r, "pipelines/"+r.Scope) {
		return
	}
	if !p.appKnown(r.Scope) {
		p.failCode(r, CodeRefAppMissing, "app %q does not exist and is not declared in the files", r.Scope)
		return
	}
	base := "/api/v1/apps/" + esc(r.Scope) + "/pipelines"
	body := map[string]any{"name": r.Name, "yaml": r.Fields["yaml"], "enabled": r.Fields["enabled"]}
	live, ok := p.st.pipelines[r.Scope][r.Name]
	if !ok {
		p.add(r, ActionCreate, []FieldChange{{Path: "yaml", Op: OpAdd, New: firstLine(r), newSum: yamlSum(r.Fields["yaml"].(string))}, {Path: "enabled", Op: OpAdd, New: fmt.Sprint(r.Fields["enabled"])}}, nil, func(ctx context.Context, x *executor) error {
			return x.do(ctx, http.MethodPost, base, body, nil)
		})
		return
	}
	if live.Source == "repo" {
		p.failCode(r, CodeSyncedExternally, "this pipeline is synced from the repository; change it there")
		return
	}
	var changes []FieldChange
	if strings.TrimSpace(live.YAML) != strings.TrimSpace(r.Fields["yaml"].(string)) {
		changes = append(changes, FieldChange{Path: "yaml", Op: OpChange, Old: "(current definition)", New: firstLine(r),
			oldSum: yamlSum(live.YAML), newSum: yamlSum(r.Fields["yaml"].(string))})
	}
	if live.Enabled != r.Fields["enabled"].(bool) {
		changes = append(changes, FieldChange{Path: "enabled", Op: OpChange, Old: fmt.Sprint(live.Enabled), New: fmt.Sprint(r.Fields["enabled"])})
	}
	if len(changes) == 0 {
		p.add(r, ActionNoop, nil, nil, nil)
		return
	}
	p.add(r, ActionUpdate, changes, nil, func(ctx context.Context, x *executor) error {
		return x.do(ctx, http.MethodPut, base+"/"+esc(r.Name), body, nil)
	})
}

// yamlSum covers the whole definition, of which a plan shows one line.
func yamlSum(y string) string { return valueSum(strings.TrimSpace(y)) }

func firstLine(r *Resource) string {
	y, _ := r.Fields["yaml"].(string)
	line, _, _ := strings.Cut(strings.TrimSpace(y), "\n")
	return line + " ..."
}
