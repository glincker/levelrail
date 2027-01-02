package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

const cloneRollbackTimeout = 30 * time.Second

type errCloneRequest string

func (e errCloneRequest) Error() string { return string(e) }

type cloneDomainOpts struct {
	mode, suffix string
}

func cloneDomainsFor(req cloneAppRequest) (cloneDomainOpts, error) {
	switch req.Domains {
	case "", "none":
		return cloneDomainOpts{mode: "none"}, nil
	case "suffix":
		suffix := strings.ToLower(strings.Trim(strings.TrimSpace(req.DomainSuffix), "-"))
		if suffix == "" || strings.ContainsAny(suffix, ". /") {
			return cloneDomainOpts{}, errors.New("domain_suffix must be a single DNS label")
		}
		return cloneDomainOpts{mode: "suffix", suffix: suffix}, nil
	}
	return cloneDomainOpts{}, errors.New(`domains must be "none" or "suffix"`)
}

// deriveCloneDomains never returns a source domain unchanged, so a clone can
// not shadow its source's ingress.
func deriveCloneDomains(source []string, o cloneDomainOpts) []string {
	if o.mode != "suffix" {
		return nil
	}
	out := make([]string, 0, len(source))
	for _, d := range source {
		label, rest, found := strings.Cut(d, ".")
		if !found || label == "" || label == "*" {
			continue
		}
		out = append(out, label+"-"+o.suffix+"."+rest)
	}
	return out
}

// cloneWiring is which of the source's credentialed wiring a clone may carry.
type cloneWiring struct{ files, databases bool }

func cloneDatabaseNames(svc store.DesiredService) []string {
	var names []string
	for _, ref := range svc.DatabaseEnv {
		names = append(names, ref.Database)
	}
	if svc.DatabaseAttachment != nil {
		names = append(names, svc.DatabaseAttachment.DatabaseName)
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// allowedCloneWiring requires read:sensitive on the source for files, and write on every
// referenced database on top of that for database connections.
func (rt *Router) allowedCloneWiring(r *http.Request, source store.DesiredService) (cloneWiring, error) {
	denied, err := rt.firstDeniedRef(r, AbilityReadSensitive, []resourceRef{appRef(source.Name)})
	if err != nil || denied != nil {
		return cloneWiring{}, err
	}
	denied, err = rt.firstDeniedRef(r, AbilityWrite, databaseRefs(cloneDatabaseNames(source)))
	if err != nil {
		return cloneWiring{}, err
	}
	return cloneWiring{files: true, databases: denied == nil}, nil
}

func (w cloneWiring) strip(d *store.DesiredService) {
	if !w.files {
		d.Files = nil
	}
	if !w.databases {
		d.DatabaseEnv, d.DatabaseAttachment = nil, nil
	}
}

func cloneAttachment(a *store.DatabaseAttachment) *store.DatabaseAttachment {
	if a == nil {
		return nil
	}
	v := *a
	return &v
}

func cloneInitContainers(in []spec.InitContainer) []spec.InitContainer {
	out := slices.Clone(in)
	for i := range out {
		out[i].Command, out[i].Env = slices.Clone(out[i].Command), maps.Clone(out[i].Env)
	}
	return out
}

func cloneSidecars(in []spec.Sidecar) []spec.Sidecar {
	out := slices.Clone(in)
	for i := range out {
		out[i].Command, out[i].Env = slices.Clone(out[i].Command), maps.Clone(out[i].Env)
	}
	return out
}

// saveCloneAttachment writes the attachment SaveDesiredService does not persist.
func (rt *Router) saveCloneAttachment(ctx context.Context, clone store.DesiredService) error {
	if clone.DatabaseAttachment == nil {
		return nil
	}
	if err := rt.apps.UpdateServiceDatabaseAttachment(ctx, clone.Name, clone.DatabaseAttachment); err != nil {
		return fmt.Errorf("attach database: %w", err)
	}
	return nil
}

// copyFileSecrets re-encrypts the content of secret files under the clone's own slots.
func (rt *Router) copyFileSecrets(ctx context.Context, from, to string, files []store.ServiceFile) error {
	for _, f := range files {
		if !f.Secret || rt.secrets == nil {
			continue
		}
		if err := errors.Join(secrets.AppNamespace(from), secrets.AppNamespace(to)); err != nil {
			return err
		}
		key := store.FileSecretKey(f.Path)
		value, err := rt.secrets.Resolve(ctx, from, key)
		if errors.Is(err, secrets.ErrValueNotFound) {
			continue
		}
		if err != nil {
			return fmt.Errorf("resolve secret file %q: %w", f.Path, err)
		}
		if err := rt.secrets.SetValueGuarded(ctx, to, key, value, false); err != nil {
			return fmt.Errorf("copy secret file %q: %w", f.Path, err)
		}
	}
	return nil
}

// unclonedEnvironmentFields adds what this caller may not carry over to the fixed list.
func (rt *Router) unclonedEnvironmentFields(r *http.Request, sources []store.DesiredService) ([]string, error) {
	var noFiles, noDatabases, fixedNetworks bool
	for _, svc := range sources {
		fixedNetworks = fixedNetworks || hasFixedNetworks(svc)
		w, err := rt.allowedCloneWiring(r, svc)
		if err != nil {
			return nil, err
		}
		noFiles = noFiles || (!w.files && len(svc.Files) > 0)
		noDatabases = noDatabases || (!w.databases && len(cloneDatabaseNames(svc)) > 0)
	}
	out := slices.Clone(environmentCloneUnclonedFields)
	if noDatabases {
		out = append(out, "database_attachment", "database_env")
	}
	if noFiles {
		out = append(out, "files")
	}
	if fixedNetworks {
		out = append(out, "network_addresses")
	}
	return out, nil
}

// applyCloneExtras handles the options SaveDesiredService cannot: environment
// placement and re-encrypting secret values under the clone's own slots.
func (rt *Router) applyCloneExtras(ctx context.Context, source store.DesiredService, req cloneAppRequest) error {
	if msg := rt.cloneEnvRefusal(ctx, []store.DesiredService{source}); msg != "" {
		return errCloneRequest(msg)
	}
	if req.EnvironmentID != "" {
		if err := rt.environments.SetServiceEnvironment(ctx, req.NewName, req.EnvironmentID); err != nil {
			return fmt.Errorf("set environment: %w", err)
		}
	}
	if !req.CopySecrets {
		return nil
	}
	if err := errors.Join(secrets.AppNamespace(source.Name), secrets.AppNamespace(req.NewName)); err != nil {
		return err
	}
	for _, ref := range source.SecretEnv {
		value, err := rt.secrets.Resolve(ctx, source.Name, ref.Name)
		if errors.Is(err, secrets.ErrValueNotFound) {
			continue
		}
		if err != nil {
			return fmt.Errorf("resolve secret %q: %w", ref.Name, err)
		}
		if err := rt.secrets.SetValueGuarded(ctx, req.NewName, ref.Name, value, false); err != nil {
			return fmt.Errorf("copy secret %q: %w", ref.Name, err)
		}
	}
	return rt.copyFileSecrets(ctx, source.Name, req.NewName, source.Files)
}

const errCloneEnvironmentMsg = "environment_id must be an environment of the source app's project"

// validateCloneEnvironment checks envID before anything is written.
func (rt *Router) validateCloneEnvironment(ctx context.Context, source store.DesiredService, envID string) error {
	if envID == "" {
		return nil
	}
	env, err := rt.environments.GetEnvironment(ctx, envID)
	if errors.Is(err, store.ErrEnvironmentNotFound) || (err == nil && env.ProjectID != source.ProjectID) {
		return errCloneRequest(errCloneEnvironmentMsg)
	}
	if err != nil {
		return fmt.Errorf("load environment %q: %w", envID, err)
	}
	return nil
}

// cloneTarget identifies a clone just saved, for rollbackCloneOf. The caller holds its name lock.
func (rt *Router) cloneTarget(reqCtx context.Context, name string) (string, error) {
	ctx := context.WithoutCancel(reqCtx)
	saved, err := rt.apps.GetDesiredService(ctx, name)
	if err != nil {
		return "", fmt.Errorf("load clone %q: %w", name, err)
	}
	return rt.deleteTarget(ctx, *saved)
}

// rollbackCloneOf is rollbackClone for a caller that knows the group and the target the clone
// was saved with, so an app that took the name since is left alone. An empty target keeps the app.
func (rt *Router) rollbackCloneOf(reqCtx context.Context, name, appID, made string) {
	rt.rollbackCloneGuarded(reqCtx, name, func(cur store.DesiredService) error {
		target, err := rt.deleteTarget(context.WithoutCancel(reqCtx), cur)
		if err != nil {
			return err
		}
		if made == "" || target != made || cur.AppID != appID {
			return errors.New("the name now belongs to another app")
		}
		return nil
	})
}

// rollbackClone removes a partially created clone so a retry does not
// conflict with it. The delete erases its secrets under the name lock.
func (rt *Router) rollbackClone(reqCtx context.Context, name string) {
	rt.rollbackCloneGuarded(reqCtx, name, nil)
}

// rollbackCloneGuarded outlives a canceled request.
func (rt *Router) rollbackCloneGuarded(reqCtx context.Context, name string, guard func(store.DesiredService) error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(reqCtx), cloneRollbackTimeout)
	defer cancel()
	_, err := rt.deleteAppGuarded(ctx, name, guard)
	if err != nil && !errors.Is(err, store.ErrServiceNotFound) {
		rt.logger.Error("api: clone app: roll back failed", slog.String("error", err.Error()), slog.String("new_name", name))
	}
}

// hasFixedNetworks reports addresses cloneRuntime drops.
func hasFixedNetworks(svc store.DesiredService) bool {
	return svc.Runtime != nil && slices.ContainsFunc(svc.Runtime.Networks, func(n spec.ServiceNetwork) bool {
		return n.Subnet != "" || n.Gateway != "" || n.IPv4Address != ""
	})
}

type clonePreviewResource struct {
	Source      string   `json:"source"`
	WillCopy    []string `json:"will_copy"`
	WillNotCopy []string `json:"will_not_copy"`
	SecretNames []string `json:"secret_names"`
	// DataVolumes are the volumes copy_data would copy.
	DataVolumes  []string `json:"data_volumes"`
	SourceDomain []string `json:"source_domains"`
}

// handleClonePreview handles GET /api/v1/apps/{name}/clone/preview: what a
// clone copies and what it leaves behind, without writing anything.
func (rt *Router) handleClonePreview(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	source, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: clone preview: load source failed", err, slog.String("name", name))
		return
	}
	secretNames := make([]string, len(source.SecretEnv))
	for i, s := range source.SecretEnv {
		secretNames[i] = s.Name
	}
	wiring, err := rt.allowedCloneWiring(r, *source)
	if err != nil {
		rt.internalError(w, "api: clone preview: authorize app wiring failed", err, slog.String("name", name))
		return
	}
	res := clonePreviewResource{
		Source: name,
		WillCopy: []string{
			"image, port, command and entrypoint", "plain environment variables", "secret names (values only if you choose to copy secrets and can read them)",
			"vault references", "replicas, strategy, resources and health checks", "hooks and egress policy", "volume definitions (as new, empty volumes)", "bind mounts, labels and registry credential",
			"init containers and sidecars", "project",
		},
		WillNotCopy: []string{
			"domains (unless you choose to derive new ones)", "volume data (unless you choose to copy it)", "scheduled tasks", "node placement", "host port pin", "deploy history and metrics",
		},
		SecretNames:  secretNames,
		DataVolumes:  ownedVolumeNames(*source),
		SourceDomain: source.Domains,
	}
	if len(source.Files) > 0 {
		if wiring.files {
			res.WillCopy = append(res.WillCopy, "mounted files (secret file contents only if you choose to copy secrets)")
		} else {
			res.WillNotCopy = append(res.WillNotCopy, "mounted files (needs read:sensitive on the source app)")
		}
	}
	if len(cloneDatabaseNames(*source)) > 0 {
		if wiring.databases {
			res.WillCopy = append(res.WillCopy, "database connections (the same database, not a copy)")
		} else {
			res.WillNotCopy = append(res.WillNotCopy, "database connections (needs read:sensitive on the source app and write on the database)")
		}
	}
	if hasFixedNetworks(*source) {
		res.WillNotCopy = append(res.WillNotCopy, "fixed network subnets and addresses (the source holds them, set new ones on the copy)")
	}
	if len(source.DependsOn) > 0 {
		res.WillNotCopy = append(res.WillNotCopy, "depends_on (the other services stay with the source stack)")
	}
	writeJSON(w, http.StatusOK, res)
}
