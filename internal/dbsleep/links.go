package dbsleep

import (
	"context"
	"fmt"
	"slices"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// SecretReader reads stored secret values so they can be checked; they are never logged or returned.
type SecretReader interface {
	Exists(ctx context.Context, serviceName, envKey string) (bool, error)
	Resolve(ctx context.Context, serviceName, envKey string) (string, error)
}

type verdict int

// Ordered so that the strongest finding wins.
const (
	safe verdict = iota
	unverified
	linked
)

// scan checks running apps for any way they reach one database.
type scan struct {
	svc    *Service
	hosts  []string
	shared map[string]verdict
}

// runningLinks splits the apps that are not stopped into those that name the database and
// those that cannot be shown not to.
func (s *Service) runningLinks(ctx context.Context, name string, svcs []store.DesiredService) (links, unknown []string, err error) {
	// ref: 013044bc606a
	sc := &scan{svc: s, hosts: databaseHosts(s.Runtime.Hosts(name), name, s.MeshZone), shared: map[string]verdict{}}
	for _, app := range svcs {
		if app.Suspended || s.Assume[app.Name] {
			continue
		}
		v := linked
		if !linksTo(app, name, sc.hosts) {
			if v, err = sc.indirect(ctx, app); err != nil {
				return nil, nil, fmt.Errorf("check app %q: %w", app.Name, err)
			}
		}
		switch v {
		case linked:
			links = append(links, app.Name)
		case unverified:
			unknown = append(unknown, app.Name)
		}
	}
	slices.Sort(links)
	slices.Sort(unknown)
	return links, unknown, nil
}

// indirect checks the values an app only receives when its container is created.
func (sc *scan) indirect(ctx context.Context, app store.DesiredService) (verdict, error) {
	out := safe
	// External references are not read here, so they can never be cleared.
	if len(app.VaultEnv) > 0 {
		out = unverified
	}
	// A reserved name would read a control plane namespace, so it stays unverified.
	if spec.AppNamespace(app.Name) != nil {
		out = unverified
	} else {
		for _, ref := range app.SecretEnv {
			out = max(out, sc.secret(ctx, app.Name, ref.Name))
		}
	}
	st := sc.svc.Store
	if id := app.ProjectID; id != "" {
		v, err := sc.tier("project:"+id, func() (verdict, error) {
			vars, err := st.ListProjectEnvVars(ctx, id)
			if err != nil {
				return safe, err
			}
			keys, err := st.ListProjectSecretEnvKeys(ctx, id)
			return sc.values(ctx, vars, store.ProjectEnvSecretsKey(id), keys), err
		})
		if err != nil {
			return out, fmt.Errorf("project env: %w", err)
		}
		out = max(out, v)
		v, err = sc.tier("organization:"+id, func() (verdict, error) {
			vars, err := st.ListOrganizationEnvVarsForProject(ctx, id)
			if err != nil {
				return safe, err
			}
			org, err := st.GetProjectOrganizationID(ctx, id)
			if err != nil || org == "" {
				return sc.values(ctx, vars, "", nil), err
			}
			keys, err := st.ListOrganizationSecretEnvKeys(ctx, org)
			return sc.values(ctx, vars, store.OrganizationEnvSecretsKey(org), keys), err
		})
		if err != nil {
			return out, fmt.Errorf("organization env: %w", err)
		}
		out = max(out, v)
	}
	if id := app.EnvironmentID; id != "" {
		v, err := sc.tier("environment:"+id, func() (verdict, error) {
			vars, err := st.ListEnvironmentEnvVars(ctx, id)
			if err != nil {
				return safe, err
			}
			keys, err := st.ListEnvironmentSecretEnvKeys(ctx, id)
			return sc.values(ctx, vars, store.EnvironmentEnvSecretsKey(id), keys), err
		})
		if err != nil {
			return out, fmt.Errorf("environment env: %w", err)
		}
		out = max(out, v)
	}
	return out, nil
}

// tier reads each shared env layer once per scan.
func (sc *scan) tier(key string, read func() (verdict, error)) (verdict, error) {
	if v, ok := sc.shared[key]; ok {
		return v, nil
	}
	v, err := read()
	if err == nil {
		sc.shared[key] = v
	}
	return v, err
}

func (sc *scan) values(ctx context.Context, plain map[string]string, namespace string, secretKeys []string) verdict {
	out := safe
	for _, v := range plain {
		if namesAnyHost(v, sc.hosts) {
			return linked
		}
	}
	for _, k := range secretKeys {
		out = max(out, sc.secret(ctx, namespace, k))
	}
	return out
}

// secret judges one stored secret. Read errors are dropped on purpose: they could quote the value.
func (sc *scan) secret(ctx context.Context, namespace, key string) verdict {
	r := sc.svc.Secrets
	if r == nil {
		return unverified
	}
	exists, err := r.Exists(ctx, namespace, key)
	if err != nil {
		return unverified
	}
	if !exists {
		return safe
	}
	value, err := r.Resolve(ctx, namespace, key)
	if err != nil {
		return unverified
	}
	if namesAnyHost(value, sc.hosts) {
		return linked
	}
	// A provider reference resolves elsewhere at container create.
	if sc.svc.Runtime.ProviderRef(value) {
		return unverified
	}
	return safe
}

// Dependents names every app, running or not, known to reach the database. The names are
// unfiltered, so callers apply their own visibility before showing them.
func (s *Service) Dependents(ctx context.Context, name string) ([]string, error) {
	svcs, err := s.Store.ListDesiredServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("dbsleep: list apps for %q: %w", name, err)
	}
	all := *s
	all.Assume = nil
	for i := range svcs {
		svcs[i].Suspended = false
	}
	links, _, err := all.runningLinks(ctx, name, svcs)
	if err != nil {
		return nil, fmt.Errorf("dbsleep: dependents of %q: %w", name, err)
	}
	return links, nil
}

// LinksAmong splits apps, running or not, into those that reach the database and those
// that cannot be shown not to.
func (s *Service) LinksAmong(ctx context.Context, name string, apps []store.DesiredService) (linkedApps, unknownApps []string, err error) {
	all := *s
	all.Assume = nil
	apps = slices.Clone(apps)
	for i := range apps {
		apps[i].Suspended = false
	}
	linkedApps, unknownApps, err = all.runningLinks(ctx, name, apps)
	if err != nil {
		return nil, nil, fmt.Errorf("dbsleep: links of %q: %w", name, err)
	}
	return linkedApps, unknownApps, nil
}

// Mentions reports whether text holds a host name that reaches the database.
func (s *Service) Mentions(name, text string) bool {
	return namesAnyHost(text, databaseHosts(s.Runtime.Hosts(name), name, s.MeshZone))
}
