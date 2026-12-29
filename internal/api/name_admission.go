package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"

	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// admitNewServiceName is the one gate every path runs before it writes a
// secret under a service name. An existing service passes (callers verify
// ownership); a new name must not be reserved, a database, a stack or parked.
func (rt *Router) admitNewServiceName(ctx context.Context, name string) error {
	return rt.admitServiceNameWith(ctx, name, rt.deployNameFree)
}

// lookupStaticSite returns the site published under name, or nil when there is none.
func (rt *Router) lookupStaticSite(ctx context.Context, name string) (*store.StaticSite, error) {
	getter, ok := rt.staticSites.(staticSiteGetter)
	if !ok {
		return nil, nil
	}
	site, err := getter.GetStaticSite(ctx, name)
	if errors.Is(err, store.ErrServiceNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("check static site %q: %w", name, err)
	}
	return site, nil
}

// staticSiteExists reports whether a site is published under name.
func (rt *Router) staticSiteExists(ctx context.Context, name string) (bool, error) {
	site, err := rt.lookupStaticSite(ctx, name)
	return site != nil, err
}

// staticSiteGroups lists the live app groups a site belongs to: its recorded owner, or for a row with
// none every group whose name can produce it ("a" and "a-b" for "a-b-c"; for a preview only its own).
func (rt *Router) staticSiteGroups(ctx context.Context, site store.StaticSite) ([]store.App, error) {
	if rt.appGroups == nil {
		return nil, errors.New("app groups are not configured")
	}
	var candidates []string
	if site.Owner != "" {
		candidates = []string{site.Owner}
	} else {
		candidates = store.StaticSiteGroupNames(site.Name)
	}
	var out []store.App
	for _, name := range candidates {
		app, err := rt.appGroups.GetAppByName(ctx, name)
		if errors.Is(err, store.ErrAppNotFound) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("look up app group %q: %w", name, err)
		}
		out = append(out, app)
	}
	return out, nil
}

// authorizeStaticSiteName refuses a deploy over a published site with no app row that the caller
// does not own. Callers have checked that name has no service.
func (rt *Router) authorizeStaticSiteName(w http.ResponseWriter, r *http.Request, name string) bool {
	site, err := rt.lookupStaticSite(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: service names: check static site", err)
		return false
	}
	if site == nil {
		return true
	}
	refs, err := rt.staticSiteOwnerRefs(r.Context(), *site)
	if err != nil {
		rt.internalError(w, "api: service names: resolve static site owner", err)
		return false
	}
	return rt.authorizeRefs(w, r, AbilityDeploy, notFoundAs(http.StatusConflict, "an app named "+name+" already exists"), refs...)
}

// staticSiteOwnerRefs is what a caller must hold to replace site. Member services prove a group's team;
// the project of a group without any counts only when the site recorded that group as its owner.
func (rt *Router) staticSiteOwnerRefs(ctx context.Context, site store.StaticSite) ([]resourceRef, error) {
	groups, err := rt.staticSiteGroups(ctx, site)
	if err != nil {
		return nil, err
	}
	// No service has this name, so only an instance level caller passes this ref.
	instanceOnly := []resourceRef{appRef(site.Name)}
	if len(groups) == 0 {
		return instanceOnly, nil
	}
	var refs []resourceRef
	for _, g := range groups {
		members, err := rt.appGroups.ListServicesByApp(ctx, g.ID)
		if err != nil {
			return nil, fmt.Errorf("list services of app group %q: %w", g.Name, err)
		}
		switch {
		case len(members) > 0:
			for _, m := range members {
				refs = append(refs, appRef(m.Name))
			}
		case site.Owner != "" && g.ProjectID != "":
			refs = append(refs, projectRef(g.ProjectID))
		default:
			return instanceOnly, nil
		}
	}
	return refs, nil
}

// siteGroupRefs is what a caller must hold to join name when it is an app group with no service that
// still holds static sites: joining it would hand those sites over. It is empty for any other name.
func (rt *Router) siteGroupRefs(ctx context.Context, name string) ([]resourceRef, error) {
	if rt.appGroups == nil || rt.staticSites == nil {
		return nil, nil
	}
	app, err := rt.appGroups.GetAppByName(ctx, name)
	if errors.Is(err, store.ErrAppNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("look up app group %q: %w", name, err)
	}
	members, err := rt.appGroups.ListServicesByApp(ctx, app.ID)
	if err != nil {
		return nil, fmt.Errorf("list services of app group %q: %w", name, err)
	}
	if len(members) > 0 {
		return nil, nil
	}
	sites, err := rt.staticSites.ListStaticSites(ctx)
	if err != nil {
		return nil, fmt.Errorf("list static sites of app group %q: %w", name, err)
	}
	var refs []resourceRef
	for _, site := range sites {
		if site.Owner != app.ID {
			if site.Owner != "" || !slices.Contains(store.StaticSiteGroupNames(site.Name), app.ID) {
				continue
			}
			// A site named like a service belongs to that service.
			if _, err := rt.apps.GetDesiredService(ctx, site.Name); err == nil {
				continue
			} else if !errors.Is(err, store.ErrServiceNotFound) {
				return nil, fmt.Errorf("check app %q: %w", site.Name, err)
			}
		}
		siteRefs, err := rt.staticSiteOwnerRefs(ctx, site)
		if err != nil {
			return nil, err
		}
		refs = append(refs, siteRefs...)
	}
	return refs, nil
}

type siteGroupCheckedKey struct{}

// withSiteGroupChecked marks name as a static site group this caller may join.
func withSiteGroupChecked(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, siteGroupCheckedKey{}, name)
}

// siteGroupTaken reports whether name is a group siteGroupRefs protects, unless ctx was marked for it.
func (rt *Router) siteGroupTaken(ctx context.Context, name string) (bool, error) {
	if checked, _ := ctx.Value(siteGroupCheckedKey{}).(string); checked == name {
		return false, nil
	}
	refs, err := rt.siteGroupRefs(ctx, name)
	return len(refs) > 0, err
}

// siteGroupContext is r's context, marked when the caller owns the static sites of group name, so
// the owner can add a service to it while anyone else finds the name taken.
func (rt *Router) siteGroupContext(r *http.Request, name string) (context.Context, error) {
	ctx := r.Context()
	refs, err := rt.siteGroupRefs(ctx, name)
	if err != nil || len(refs) == 0 {
		return ctx, err
	}
	denied, err := rt.firstDeniedRef(r, AbilityDeploy, refs)
	if err != nil || denied != nil {
		return ctx, err
	}
	return withSiteGroupChecked(ctx, name), nil
}

// staticSiteOwners resolves name, a published site with no app row, to the owners of the app group it
// records. A site with no recorded owner gives none, which leaves it to instance members.
func (rt *Router) staticSiteOwners(ctx context.Context, name string) ([]resourceOwnerRef, error) {
	site, err := rt.lookupStaticSite(ctx, name)
	if err != nil || site == nil || site.Owner == "" {
		return nil, err
	}
	refs, err := rt.staticSiteOwnerRefs(ctx, *site)
	if err != nil {
		return nil, err
	}
	out := make([]resourceOwnerRef, 0, len(refs))
	for _, ref := range refs {
		o := resourceOwnerRef{name: ref.id, policyResource: string(ref.kind) + ":" + ref.id}
		if ref.kind == refKindProject {
			owner, err := rt.ownerOfObject(ctx, "project", ref.id)
			if errors.Is(err, store.ErrProjectNotFound) {
				return nil, nil
			}
			if err != nil {
				return nil, err
			}
			o.owner, o.name = &owner, name
		} else if o.owner, err = rt.ownerForResource(ctx, resourcePrefixApp, ref.id); err != nil {
			return nil, err
		}
		if o.owner == nil {
			return nil, nil
		}
		out = append(out, o)
	}
	return out, nil
}

// staticSiteForeign is authorizeStaticSiteName for a deploy with no caller, which acts for appName:
// the site must be recorded as that app's, or have it as its only possible group, with services.
func (rt *Router) staticSiteForeign(ctx context.Context, appName, name string) (bool, error) {
	site, err := rt.lookupStaticSite(ctx, name)
	if err != nil || site == nil {
		return false, err
	}
	groups, err := rt.staticSiteGroups(ctx, *site)
	if err != nil {
		return false, err
	}
	if len(groups) != 1 || groups[0].Name != appName {
		return true, nil
	}
	if site.Owner != "" {
		return false, nil
	}
	members, err := rt.appGroups.ListServicesByApp(ctx, groups[0].ID)
	if err != nil {
		return false, fmt.Errorf("list services of app group %q: %w", appName, err)
	}
	return len(members) == 0, nil
}

// clearStaleDeployHistory drops deploy rows left under a name nothing holds, such as a first deploy
// that failed, so the next owner never reads them. A queued or running deploy keeps the rows it is
// still writing. The caller holds the name lock.
func (rt *Router) clearStaleDeployHistory(ctx context.Context, name string) error {
	d, ok := rt.deployAttempts.(interface {
		DeleteDeployAttemptsForService(ctx context.Context, name string) error
	})
	if !ok {
		return nil
	}
	if _, err := rt.apps.GetDesiredService(ctx, name); err == nil {
		return nil
	} else if !errors.Is(err, store.ErrServiceNotFound) {
		return fmt.Errorf("check app %q: %w", name, err)
	}
	if exists, err := rt.staticSiteExists(ctx, name); err != nil || exists {
		return err
	}
	pending, err := rt.pendingDeployServices(ctx)
	if err != nil {
		return fmt.Errorf("check deploys of %q: %w", name, err)
	}
	if pending[name] {
		return nil
	}
	if err := d.DeleteDeployAttemptsForService(ctx, name); err != nil {
		return fmt.Errorf("clear deploy history of %q: %w", name, err)
	}
	return nil
}

// checkNewServiceName is admitNewServiceName without the secret wipe, for hooks that run after values were written.
func (rt *Router) checkNewServiceName(ctx context.Context, name string) error {
	// The deploy checked the group it joins with its own app name, see authorizeServiceNames.
	return rt.admitServiceNameWith(withSiteGroupChecked(ctx, name), name, rt.appNameCheck)
}

func (rt *Router) admitServiceNameWith(ctx context.Context, name string, free func(context.Context, string) error) error {
	if err := spec.AppNamespace(name); err != nil {
		return err
	}
	if _, err := rt.apps.GetDesiredService(ctx, name); err == nil {
		return nil
	} else if !errors.Is(err, store.ErrServiceNotFound) {
		return fmt.Errorf("check app %q: %w", name, err)
	}
	return free(ctx, name)
}

// AdmitNewServiceName is the deploy pipeline's gate. A name the API admitted in this request was
// already cleared under its lock, so only check; any other path clears a leftover namespace itself.
func (rt *Router) AdmitNewServiceName(ctx context.Context, name string) error {
	if admittedInRequest(ctx, name) {
		return rt.checkNewServiceName(ctx, name)
	}
	if held, _ := ctx.Value(heldNameKey{}).(string); held == name {
		return rt.admitNewServiceName(ctx, name)
	}
	// Not reentrant: the API path releases its locks before DeploySpec, so this cannot self-deadlock.
	unlock := lockAppName(name)
	defer unlock()
	return rt.admitNewServiceName(ctx, name)
}

type admittedNamesKey struct{}

// heldNameKey carries the one name whose lock HoldMountedApp already holds.
type heldNameKey struct{}

// withAdmittedNames marks ctx with names the API already admitted and wiped under the name lock.
func withAdmittedNames(ctx context.Context, names []string) context.Context {
	set := make(map[string]bool, len(names))
	for _, n := range names {
		set[n] = true
	}
	return context.WithValue(ctx, admittedNamesKey{}, set)
}

func admittedInRequest(ctx context.Context, name string) bool {
	set, _ := ctx.Value(admittedNamesKey{}).(map[string]bool)
	return set[name]
}

// admittedNames is the set of names a request admitted and still holds locked.
type admittedNames struct {
	release func()
	fresh   []string
}

// admitServiceNames locks the names (sorted, so two requests cannot deadlock) and admits each;
// fresh lists the names with no service yet, whose secrets must be dropped if the save never happens.
func (rt *Router) admitServiceNames(w http.ResponseWriter, r *http.Request, names []string) (*admittedNames, bool) {
	sorted := append([]string(nil), names...)
	sort.Strings(sorted)
	var unlocks []func()
	release := func() {
		for i := len(unlocks) - 1; i >= 0; i-- {
			unlocks[i]()
		}
	}
	adm := &admittedNames{release: release}
	prev := ""
	for _, n := range sorted {
		if n == prev {
			continue
		}
		prev = n
		unlocks = append(unlocks, lockAppName(n))
		if err := rt.admitNewServiceName(r.Context(), n); err != nil {
			release()
			switch {
			case errors.Is(err, spec.ErrReservedNamespace):
				writeError(w, http.StatusBadRequest, "service name "+n+" is reserved")
			case errors.Is(err, errAppNameTaken):
				rt.writeNameTaken(r.Context(), w, n, "an app named "+n+" already exists")
			default:
				rt.internalError(w, "api: admit service name failed", err)
			}
			return nil, false
		}
		if _, err := rt.apps.GetDesiredService(r.Context(), n); errors.Is(err, store.ErrServiceNotFound) {
			adm.fresh = append(adm.fresh, n)
		}
	}
	return adm, true
}

type writtenSecret struct{ service, key string }

// dropUnsavedSecrets removes secrets this call wrote for names that still have no service row.
func (rt *Router) dropUnsavedSecrets(ctx context.Context, fresh []string, written []writtenSecret) {
	isFresh := make(map[string]bool, len(fresh))
	for _, n := range fresh {
		isFresh[n] = true
	}
	deleter, ok := rt.secrets.(interface {
		DeleteValue(ctx context.Context, serviceName, envKey string) error
	})
	if !ok {
		return
	}
	ctx = context.WithoutCancel(ctx)
	for _, s := range written {
		if !isFresh[s.service] {
			continue
		}
		if _, err := rt.apps.GetDesiredService(ctx, s.service); !errors.Is(err, store.ErrServiceNotFound) {
			continue
		}
		if err := deleter.DeleteValue(ctx, s.service, s.key); err != nil {
			rt.logger.Warn("api: drop unsaved secret failed", "service", s.service, "key", s.key, "error", err.Error())
		}
	}
}

// previewShapedName matches "<x>-pr-<n>" and "<x>-pr-<n>-<key>", the names only the preview system may create.
var previewShapedName = lazyre.New(`^.+-pr-[0-9]+(-.+)?$`)

type previewSystemKey struct{}

// withPreviewSystem marks a context so appNameFree accepts preview-shaped names.
func withPreviewSystem(ctx context.Context) context.Context {
	return context.WithValue(ctx, previewSystemKey{}, true)
}

func previewShapedNameRefused(ctx context.Context, name string) bool {
	if v, _ := ctx.Value(previewSystemKey{}).(bool); v {
		return false
	}
	return previewShapedName.MatchString(name)
}

// lockAdmitPreviewServices locks and admits every service name a multi-service preview will deploy.
// A name that is already a member of the preview app passes; any other existing name belongs to someone else.
func (rt *Router) lockAdmitPreviewServices(ctx context.Context, previewName string, keys []string) (func(), error) {
	names := make([]string, 0, len(keys))
	for _, k := range keys {
		names = append(names, previewName+"-"+k)
	}
	sort.Strings(names)
	members := map[string]bool{}
	if existing, err := rt.appGroups.ListServicesByApp(ctx, previewName); err == nil {
		for _, m := range existing {
			members[m.Name] = true
		}
	}
	var unlocks []func()
	release := func() {
		for i := len(unlocks) - 1; i >= 0; i-- {
			unlocks[i]()
		}
	}
	for _, n := range names {
		unlocks = append(unlocks, lockAppName(n))
		if members[n] {
			continue
		}
		err := rt.deployNameFree(withPreviewSystem(ctx), n)
		if err == nil {
			err = rt.clearStaleDeployHistory(ctx, n)
		}
		if err != nil {
			release()
			return nil, fmt.Errorf("preview service name %q: %w", n, err)
		}
	}
	return release, nil
}
