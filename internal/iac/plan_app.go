package iac

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/docker"
)

func anyList(in []string) []any {
	out := make([]any, len(in))
	for i, s := range in {
		out[i] = s
	}
	return out
}

func copyFields(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

// desiredDomains folds Domain documents that target the app into its own
// domain list, so the two declaration styles never fight over ownership. A new
// host with declared protections is held: its Domain item attaches it.
func (p *planner) desiredDomains(r *Resource) (hosts []string, held bool) {
	hosts = slices.Clone(stringList(r.Fields["domains"]))
	if p.domainsByApp == nil {
		p.domainsByApp = map[string][]*Resource{}
		for _, o := range p.res {
			if o.Kind == KindDomain {
				app := stringField(o.Fields, "app")
				p.domainsByApp[app] = append(p.domainsByApp[app], o)
			}
		}
	}
	for _, d := range p.domainsByApp[r.Name] {
		if p.st.hostAttached(r.Name, d.Name) || !declaresProtection(d) {
			hosts = append(hosts, d.Name)
			continue
		}
		held = true
		hosts = slices.DeleteFunc(hosts, func(h string) bool { return strings.EqualFold(h, d.Name) })
	}
	return sortedUnique(hosts), held
}

func (p *planner) secretValue(app, name string) (string, bool) {
	if v, ok := p.opts.Secrets[app+"/"+name]; ok {
		return v, true
	}
	v, ok := p.opts.Secrets[name]
	return v, ok
}

func (p *planner) planApp(r *Resource) {
	if p.ledgerGate(r) {
		return
	}
	defer p.ledgerNote(r)
	if p.deniedItem(r, r.Key()) {
		return
	}
	if r.compose != nil {
		p.planComposeApp(r)
		return
	}
	f := copyFields(r.Fields)
	hosts, held := p.desiredDomains(r)
	if len(hosts) > 0 {
		f["domains"] = anyList(hosts)
	} else if held {
		delete(f, "domains")
	}
	if !p.checkAppDNS(r, f) {
		return
	}
	if !p.checkAppRefs(r, f) {
		return
	}
	deps, ok := p.checkConnRefs(r, f)
	if !ok {
		return
	}
	jobs := desiredJobs(f)
	delete(f, "jobs")
	conns := desiredConns(f)
	live, exists := p.st.apps[r.Name]
	if _, denied := p.st.denied["jobs/"+r.Name]; denied && jobs != nil {
		p.failCode(r, CodeReadFailed, "the jobs of app %s cannot be read: %v", r.Name, p.st.denied["jobs/"+r.Name])
		return
	}
	var setSecrets []string
	for _, n := range r.SecretRefs {
		if slices.Contains(r.ExistingSecrets, n) {
			if !exists || !live.secrets[n] {
				p.failCode(r, CodeRefSecretMissing, "secretRef %s is marked existing, but app %s has no secret named %s in the store", n, r.Name, n)
				return
			}
			continue
		}
		_, supplied := p.secretValue(r.Name, n)
		switch {
		case supplied:
			setSecrets = append(setSecrets, n)
		case !exists || !live.secrets[n]:
			r.Warnings = append(r.Warnings, fmt.Sprintf("secret %s has no value yet; the app cannot use it until one is set", n))
		}
	}
	managed := p.st.managed[r.Name]
	prune := p.opts.Prune && managed
	var liveRef *liveApp
	liveMap := map[string]any{}
	if exists {
		liveRef = live
		liveMap = toMap(appFromWire(live.wire, idNames{p.st}))
	}
	src, ok := p.planSource(r, f, liveRef)
	if !ok {
		return
	}
	snapshot, snapshotMark, ok := p.planSnapshot(r, f, liveMap, liveRef)
	if !ok {
		return
	}
	jobChanges, jobKept, jobOps := p.planJobs(r, jobs, liveRef, prune)
	if len(jobOps) > 0 && p.jobTierGate(r) {
		return
	}
	r.Warnings = append(r.Warnings, connWarnings(conns, liveRef)...)
	if !exists {
		if e, _ := f["egress"].(map[string]any); e != nil && e["mode"] == egressModeOpen {
			delete(f, "egress")
		}
		fields := append(addAll(f, additiveApp), jobChanges...)
		sort.SliceStable(fields, func(i, j int) bool { return fields[i].Path < fields[j].Path })
		it := p.add(r, ActionCreate, fields, nil, nil)
		it.DependsOn = deps
		it.exec = func(ctx context.Context, x *executor) error {
			create := ctx
			if held {
				create = context.WithValue(ctx, noAutoDomainKey{}, true)
			}
			if err := x.createApp(create, r, f, setSecrets); err != nil {
				return err
			}
			if err := x.syncSnapshot(ctx, r.Name, snapshot, snapshotMark); err != nil {
				return err
			}
			if err := x.syncSource(ctx, r.Name, src); err != nil {
				return src.unbuilt(r.Name, x.opts.NoDeploy, err)
			}
			if err := x.syncJobs(ctx, r.Name, jobOps); err != nil {
				return src.unbuilt(r.Name, x.opts.NoDeploy, err)
			}
			return x.startBuild(ctx, r.Name, src)
		}
		p.checkAppPolicy(it, f, nil)
		return
	}
	if src != nil {
		delete(liveMap, "image")
		delete(liveMap, "registryCredential")
		for k, v := range src.live {
			liveMap[k] = v
		}
	}
	keptVault := keepLiveVaultRefs(liveMap, f)
	for _, k := range []string{"project", "environment", "volumes", "publishedPorts", "restart", "entrypoint"} {
		if _, want := f[k]; !want {
			delete(liveMap, k)
		}
	}
	if _, want := f["dns"]; !want {
		delete(liveMap, "dns")
	} else if liveMap["dns"] == nil {
		liveMap["dns"] = map[string]any{}
	}
	if want, _ := f["egress"].(map[string]any); want == nil {
		delete(liveMap, "egress")
	} else if liveMap["egress"] == nil && want["mode"] == egressModeOpen {
		liveMap["egress"] = map[string]any{"mode": egressModeOpen}
	}
	liveMap["placement"] = livePlacement(liveMap["placement"], f["placement"])
	if liveMap["placement"] == nil {
		delete(liveMap, "placement")
	}
	if _, want := f["files"]; want && len(live.files) > 0 {
		liveMap["files"] = toMap(struct {
			Files []fileFields `json:"files"`
		}{live.files})["files"]
	}
	if _, want := f["rollout"]; want && live.rollout != nil {
		liveMap["rollout"] = toMap(live.rollout)
	}
	if _, want := f["publishedPorts"]; want && liveMap["publishedPorts"] == nil {
		liveMap["publishedPorts"] = []any{}
	}
	if want, _ := f["image"].(string); want != "" {
		if have, _ := liveMap["image"].(string); sameDeclaredImage(want, have) {
			liveMap["image"] = want
		}
	}
	changes, kept := diffFields(f, liveMap, additiveApp, prune)
	changes = append(changes, jobChanges...)
	kept = append(kept, jobKept...)
	u := unsupportedApp(live.wire)
	if keptVault {
		u = append(u, "vault env")
	}
	if len(u) > 0 {
		r.Warnings = append(r.Warnings, "live settings apply does not manage are kept: "+strings.Join(u, ", "))
	}
	for _, n := range setSecrets {
		changes = append(changes, FieldChange{Path: "secrets." + n, Op: OpChange, New: hiddenValue})
	}
	if len(changes) == 0 {
		p.add(r, ActionNoop, nil, kept, nil).DependsOn = deps
		return
	}
	var want appFields
	if err := remarshal(f, &want); err != nil {
		p.fail(r, "encode app %s: %v", r.Name, err)
		return
	}
	weak := egressWidening(egressFromWire(live.wire.Egress), want.Egress)
	if weak != "" && !p.st.allowWeaken {
		p.fail(r, "app %s: the egress change weakens the policy (%s); apply with allow_weaken from a human root session, or change it from the dashboard or the CLI", r.Name, weak)
		return
	}
	sort.SliceStable(changes, func(i, j int) bool { return changes[i].Path < changes[j].Path })
	it := p.add(r, ActionUpdate, changes, kept, nil)
	var marks []string
	if weak != "" {
		marks = append(marks, EgressWeakenReason+": "+weak)
	}
	var loosened []string
	if src != nil {
		loosened = src.weakens()
	}
	if snapshotMark != "" {
		loosened = append(loosened, snapshotMark)
	}
	if len(loosened) > 0 {
		marks = append(marks, DeployWeakenReason+": "+strings.Join(loosened, "; "))
	}
	it.Reason = strings.Join(marks, "; ")
	it.DependsOn = deps
	it.exec = func(ctx context.Context, x *executor) error {
		// The policy and repository are saved first, so no deploy runs ahead of them.
		if err := x.syncSnapshot(ctx, r.Name, snapshot, snapshotMark); err != nil {
			return err
		}
		if err := x.syncSource(ctx, r.Name, src); err != nil {
			return src.unbuilt(r.Name, x.opts.NoDeploy, err)
		}
		if err := x.updateApp(src.withoutRestart(ctx), r, f, live, prune, setSecrets); err != nil {
			return src.unbuilt(r.Name, x.opts.NoDeploy, err)
		}
		if err := x.syncJobs(ctx, r.Name, jobOps); err != nil {
			return src.unbuilt(r.Name, x.opts.NoDeploy, err)
		}
		return x.startBuild(ctx, r.Name, src)
	}
	p.checkAppPolicy(it, f, live)
}

// livePlacement keeps only the members the document declares, and spells a
// declared-but-unset list as [] so clearing it shows up as a change.
func livePlacement(live, want any) any {
	w, _ := want.(map[string]any)
	if w == nil {
		return nil
	}
	l, _ := live.(map[string]any)
	if l == nil {
		l = map[string]any{}
	}
	if _, ok := w["tolerations"]; !ok {
		delete(l, "tolerations")
	} else if l["tolerations"] == nil {
		l["tolerations"] = []any{}
	}
	if _, ok := w["affinity"]; !ok {
		delete(l, "affinity")
	}
	return l
}

func (p *planner) checkAppRefs(r *Resource, f map[string]any) bool {
	if !p.checkRegistryCredential(r, f) {
		return false
	}
	if proj := stringField(f, "project"); proj != "" && !p.projectKnown(proj) {
		p.failCode(r, CodeRefProjectMissing, "project %q does not exist and is not declared in the files", proj)
		return false
	}
	env := stringField(f, "environment")
	if env == "" {
		return true
	}
	proj := stringField(f, "project")
	_, live := p.st.envs[envKey(proj, env)]
	_, declared := p.byKey[resourceKey(KindEnvironment, proj, env)]
	if !live && !declared {
		p.failCode(r, CodeRefEnvironmentMissing, "environment %q does not exist in project %q and is not declared in the files", env, proj)
		return false
	}
	return !p.refuseProtectedEnvBind(r, proj, env)
}

// refuseProtectedEnvBind fails the plan when an App would be bound into a protected
// environment, because the bind endpoint demands a confirm flag plan and apply cannot carry.
func (p *planner) refuseProtectedEnvBind(r *Resource, proj, env string) bool {
	live, liveOK := p.st.envs[envKey(proj, env)]
	protected := liveOK && live.Protected
	if d, ok := p.byKey[resourceKey(KindEnvironment, proj, env)]; ok {
		protected, _ = d.Fields["protected"].(bool)
	}
	if !protected {
		return false
	}
	if app, ok := p.st.apps[r.Name]; ok && liveOK && app.wire.EnvironmentID == live.ID {
		return false
	}
	p.failCode(r, CodeEnvironmentProtected, "IaC binding into a protected environment is unsupported: environment %q is protected; unprotect it or deploy through the normal approval path", env)
	return true
}

func (p *planner) planPrune() {
	if p.st.ledger != nil {
		p.planLedgerPrune()
		return
	}
	if p.opts.Source == "" {
		return
	}
	for _, name := range p.st.ManagedApps() {
		if _, kept := p.byKey[resourceKey(KindApp, "", name)]; kept {
			p.pruneLB(name)
			continue
		}
		if p.opts.Project != "" {
			live, ok := p.st.apps[name]
			if !ok || p.st.projectsByID[live.wire.ProjectID].Name != p.opts.Project {
				continue
			}
		}
		r := &Resource{Kind: KindApp, Name: name}
		if p.refuseProtectedPrune(r) {
			continue
		}
		p.add(r, ActionDelete, nil, nil, func(ctx context.Context, x *executor) error {
			return x.d.Do(ctx, "DELETE", "/api/v1/apps/"+esc(name), nil, nil)
		}).Reason = "carries the managed-by tag for source " + p.opts.Source + " and is absent from the files"
	}
}

// refuseProtectedPrune fails a prune delete of a protected app before anything
// is applied, matching the refusal the delete endpoint would give midway.
func (p *planner) refuseProtectedPrune(r *Resource) bool {
	if r.Kind != KindApp || !p.st.protected[r.Name] {
		return false
	}
	p.failCode(r, CodeProtectedResource, "app %s is protected and cannot be pruned; unprotect it or declare it in the files", r.Name)
	return true
}

func (p *planner) pruneLB(app string) {
	if _, declared := p.byKey[resourceKey(KindLoadBalancer, "", app)]; declared {
		return
	}
	if lb, ok := p.st.lbs[app]; !ok || !lb.Configured {
		return
	}
	r := &Resource{Kind: KindLoadBalancer, Name: app}
	p.add(r, ActionDelete, nil, nil, func(ctx context.Context, x *executor) error {
		return x.d.Do(ctx, "DELETE", "/api/v1/apps/"+esc(app)+"/loadbalancer", nil, nil)
	}).Reason = "app is managed by source " + p.opts.Source + " and the load balancer is absent from the files"
}

// sameDeclaredImage reports whether the live image is the declared one. The
// runtime pins a fresh app to repo:tag@digest, so a digest on the live side
// only counts when the declaration pins one too.
func sameDeclaredImage(declared, live string) bool {
	if !strings.Contains(declared, "@") {
		live, _, _ = strings.Cut(live, "@")
	}
	return docker.SameImageRef(withDefaultTag(declared), withDefaultTag(live))
}

func withDefaultTag(ref string) string {
	if strings.Contains(ref, "@") {
		return ref
	}
	if i := strings.LastIndex(ref, "/"); !strings.Contains(ref[i+1:], ":") {
		return ref + ":latest"
	}
	return ref
}

// checkRegistryCredential fails the plan for a credential name the control plane does not list.
func (p *planner) checkRegistryCredential(r *Resource, f map[string]any) bool {
	name := stringField(f, "registryCredential")
	if name == "" {
		return true
	}
	if err, denied := p.st.denied[keyRegistryList]; denied {
		p.failCode(r, CodeReadFailed, "registry credentials cannot be read to check %q: %v", name, err)
		return false
	}
	if !p.st.credentials[name] {
		p.failCode(r, CodeRegistryCredentialNotFound, "registry credential %q does not exist; create it with registry-credentials create first", name)
		return false
	}
	return true
}
