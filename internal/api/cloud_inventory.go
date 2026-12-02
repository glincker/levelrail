package api

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/provision"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// Azure and Google Cloud read-only resource listing. Fixed phrases only: provider text can echo ids.
const (
	inventoryDeniedMsg      = "the cloud credential may not list this resource"
	inventoryUnavailableMsg = "the cloud provider could not be read"
	inventoryTimeout        = 20 * time.Second
)

type azureLister interface {
	ResourceGroups(context.Context) (provision.InventoryList, error)
	VirtualMachines(context.Context) (provision.InventoryList, error)
	Disks(context.Context) (provision.InventoryList, error)
	Databases(context.Context) (provision.InventoryList, error)
}

type gcpLister interface {
	Instances(context.Context) (provision.InventoryList, error)
	Disks(context.Context) (provision.InventoryList, error)
	SQLInstances(context.Context) (provision.InventoryList, error)
}

// Seams so tests can swap the real REST clients.
var (
	newAzureLister = func(cred string, lim provision.InventoryLimits) (azureLister, error) {
		return provision.NewAzureInventory(cred, lim)
	}
	newGCPLister = func(cred string, lim provision.InventoryLimits) (gcpLister, error) {
		return provision.NewGCPInventory(cred, lim)
	}
)

func (rt *Router) inventoryLimits(ctx context.Context) provision.InventoryLimits {
	n, groups := 500, 0
	if rt.runtimeSettings != nil {
		n = rt.runtimeSettings.Limit(ctx, runtimesettings.KeyCloudInventoryMaxItems)
		groups = rt.runtimeSettings.Limit(ctx, runtimesettings.KeyCloudInventoryAzureMaxGroups)
	}
	return provision.InventoryLimits{MaxItems: n, MaxGroups: groups}
}

// inventoryAccount loads the account, checks its provider and returns its stored credential.
func (rt *Router) inventoryAccount(w http.ResponseWriter, r *http.Request, provider string) (string, bool) {
	a, ok := rt.loadCloudAccount(w, r)
	if !ok {
		return "", false
	}
	if a.Provider != provider {
		writeError(w, http.StatusBadRequest, "this route is only available for "+provider+" accounts")
		return "", false
	}
	if a.Status == store.CloudAccountStatusDisabled {
		writeError(w, http.StatusConflict, "cloud account is disabled")
		return "", false
	}
	cred, err := rt.accountCredential(r.Context(), a)
	if err != nil || cred == "" {
		writeError(w, http.StatusBadRequest, "no usable credential is stored for this account")
		return "", false
	}
	return cred, true
}

func writeInventoryError(w http.ResponseWriter, err error) {
	if errors.Is(err, provision.ErrInventoryDenied) {
		writeError(w, http.StatusBadGateway, inventoryDeniedMsg)
		return
	}
	writeError(w, http.StatusBadGateway, inventoryUnavailableMsg)
}

func (rt *Router) azureInventoryHandler(read func(azureLister, context.Context) (provision.InventoryList, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cred, ok := rt.inventoryAccount(w, r, "azure")
		if !ok {
			return
		}
		l, err := newAzureLister(cred, rt.inventoryLimits(r.Context()))
		if err != nil {
			writeInventoryError(w, err)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), inventoryTimeout)
		defer cancel()
		out, err := read(l, ctx)
		if err != nil {
			writeInventoryError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, out)
	}
}

func (rt *Router) gcpInventoryHandler(read func(gcpLister, context.Context) (provision.InventoryList, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cred, ok := rt.inventoryAccount(w, r, "gcp")
		if !ok {
			return
		}
		l, err := newGCPLister(cred, rt.inventoryLimits(r.Context()))
		if err != nil {
			writeInventoryError(w, err)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), inventoryTimeout)
		defer cancel()
		out, err := read(l, ctx)
		if err != nil {
			writeInventoryError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, out)
	}
}

// Routes sit under /api/v1/cloud-accounts/{id}/azure and /gcp. Every route is a view read, like the AWS listings.
func (rt *Router) registerCloudInventoryRoutes(mux *http.ServeMux) {
	db := cloudAuthzRef{rt: rt}
	acct := cloudAccountFromPath
	const base = "GET /api/v1/cloud-accounts/{id}/"
	mux.HandleFunc(base+"azure/resource-groups", rt.requireCloudAccess(db, "view", acct, rt.azureInventoryHandler(azureLister.ResourceGroups)))
	mux.HandleFunc(base+"azure/virtual-machines", rt.requireCloudAccess(db, "view", acct, rt.azureInventoryHandler(azureLister.VirtualMachines)))
	mux.HandleFunc(base+"azure/disks", rt.requireCloudAccess(db, "view", acct, rt.azureInventoryHandler(azureLister.Disks)))
	mux.HandleFunc(base+"azure/databases", rt.requireCloudAccess(db, "view", acct, rt.azureInventoryHandler(azureLister.Databases)))
	mux.HandleFunc(base+"gcp/instances", rt.requireCloudAccess(db, "view", acct, rt.gcpInventoryHandler(gcpLister.Instances)))
	mux.HandleFunc(base+"gcp/disks", rt.requireCloudAccess(db, "view", acct, rt.gcpInventoryHandler(gcpLister.Disks)))
	mux.HandleFunc(base+"gcp/sql-instances", rt.requireCloudAccess(db, "view", acct, rt.gcpInventoryHandler(gcpLister.SQLInstances)))
}

// fillInventoryCounts counts one Azure or Google Cloud account; a failed type stays null and the
// row carries a fixed error only when every type failed, so no provider text reaches the feed.
func (rt *Router) fillInventoryCounts(ctx context.Context, a store.CloudAccount, row *cloudResourcesAccount, timeout time.Duration) {
	counts := &cloudResourceCounts{}
	row.Resources = counts
	cred, err := rt.accountCredential(ctx, a)
	if err != nil || cred == "" || a.Status == store.CloudAccountStatusDisabled {
		row.Error = cloudResourcesUnreachable
		return
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	lim := rt.inventoryLimits(ctx)
	ok := false
	byRegion := map[string]*cloudResourceCounts{}
	region := func(name string) *cloudResourceCounts {
		if byRegion[name] == nil {
			byRegion[name] = &cloudResourceCounts{}
		}
		return byRegion[name]
	}
	count := func(l provision.InventoryList, err error, field func(*cloudResourceCounts) **int) *int {
		if err != nil {
			return nil
		}
		ok = true
		for _, rc := range l.Regions {
			addCount(field(region(rc.Region)), countPtr(rc.Count))
		}
		return countPtr(len(l.Items))
	}
	machines := func(c *cloudResourceCounts) **int { return &c.Machines }
	disks := func(c *cloudResourceCounts) **int { return &c.Disks }
	dbs := func(c *cloudResourceCounts) **int { return &c.Databases }
	groups := func(c *cloudResourceCounts) **int { return &c.ResourceGroups }
	running := func(l provision.InventoryList, err error) {
		if err != nil {
			return
		}
		n := 0
		for _, it := range l.Items {
			if it.Power == "running" {
				n++
				addCount(&region(strings.ToLower(it.Location)).Running, countPtr(1))
			}
		}
		counts.Running = countPtr(n)
	}
	switch a.Provider {
	case "azure":
		l, lerr := newAzureLister(cred, lim)
		if lerr == nil {
			rg, err := l.ResourceGroups(ctx)
			counts.ResourceGroups = count(rg, err, groups)
			vms, verr := l.VirtualMachines(ctx)
			counts.Machines = count(vms, verr, machines)
			running(vms, verr)
			dk, err := l.Disks(ctx)
			counts.Disks = count(dk, err, disks)
			db, err := l.Databases(ctx)
			counts.Databases = count(db, err, dbs)
		}
	case "gcp":
		l, lerr := newGCPLister(cred, lim)
		if lerr == nil {
			vms, verr := l.Instances(ctx)
			counts.Machines = count(vms, verr, machines)
			running(vms, verr)
			dk, err := l.Disks(ctx)
			counts.Disks = count(dk, err, disks)
			db, err := l.SQLInstances(ctx)
			counts.Databases = count(db, err, dbs)
		}
	}
	names := make([]string, 0, len(byRegion))
	for n := range byRegion {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		row.Regions = append(row.Regions, cloudResourcesRegion{Region: n, Resources: byRegion[n]})
	}
	if !ok {
		row.Error = cloudResourcesUnreachable
	}
}
