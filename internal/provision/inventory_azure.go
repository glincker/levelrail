package provision

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"golang.org/x/oauth2"
)

const (
	azureAPIVersionDisks    = "2023-10-02"
	azureAPIVersionPostgres = "2022-12-01"
	azureAPIVersionSQL      = "2021-11-01"
)

// AzureInventory lists resources in the credential's resource group, read-only.
type AzureInventory struct {
	az  *Azure
	lim InventoryLimits
}

// NewAzureInventory builds a lister from the stored Azure credential JSON.
func NewAzureInventory(credentialJSON string, lim InventoryLimits) (*AzureInventory, error) {
	cred, err := parseAzureCredential(credentialJSON)
	if err != nil {
		return nil, ErrInventoryDenied
	}
	return newAzureInventory(cred, azureTokenSource(cred, azureARMScope, ""), azureManagementBaseURL, lim), nil
}

func newAzureInventory(cred azureCredential, ts oauth2.TokenSource, base string, lim InventoryLimits) *AzureInventory {
	az := newAzure(cred, ts, base)
	az.client.http.CheckRedirect = refuseRedirect
	return &AzureInventory{az: az, lim: lim}
}

type azureListResponse struct {
	Value []struct {
		ID         string `json:"id"`
		Name       string `json:"name"`
		Location   string `json:"location"`
		Properties struct {
			ProvisioningState string `json:"provisioningState"`
			State             string `json:"state"`
			DiskState         string `json:"diskState"`
			DiskSizeGB        int    `json:"diskSizeGB"`
			HardwareProfile   struct {
				VMSize string `json:"vmSize"`
			} `json:"hardwareProfile"`
			InstanceView struct {
				Statuses []struct {
					Code string `json:"code"`
				} `json:"statuses"`
			} `json:"instanceView"`
			Storage struct {
				StorageSizeGB int `json:"storageSizeGB"`
			} `json:"storage"`
		} `json:"properties"`
		SKU struct {
			Name string `json:"name"`
		} `json:"sku"`
	} `json:"value"`
	NextLink string `json:"nextLink"`
}

// azureGroupFromID reads the resource group out of a resource id; group listings have none.
func azureGroupFromID(id string) string {
	parts := strings.Split(id, "/")
	for i := 0; i+1 < len(parts); i++ {
		if strings.EqualFold(parts[i], "resourceGroups") && strings.Contains(strings.ToLower(id), "/providers/") {
			return parts[i+1]
		}
	}
	return ""
}

// azurePower turns a PowerState/ status code into running, stopped, deallocated and so on.
func azurePower(statuses []struct {
	Code string `json:"code"`
}) string {
	for _, s := range statuses {
		if w, ok := strings.CutPrefix(strings.ToLower(s.Code), "powerstate/"); ok {
			return w
		}
	}
	return ""
}

func (r azureListResponse) resources(group string) []CloudResource {
	out := make([]CloudResource, 0, len(r.Value))
	for _, v := range r.Value {
		p := v.Properties
		g := group
		if rg := azureGroupFromID(v.ID); rg != "" {
			g = rg
		}
		res := CloudResource{Name: v.Name, Group: g, Power: azurePower(p.InstanceView.Statuses), Location: v.Location, Type: v.SKU.Name, State: p.State}
		if p.HardwareProfile.VMSize != "" {
			res.Type = p.HardwareProfile.VMSize
		}
		if res.State == "" {
			res.State = p.DiskState
		}
		if res.State == "" {
			res.State = p.ProvisioningState
		}
		res.SizeGB = p.DiskSizeGB
		if res.SizeGB == 0 {
			res.SizeGB = p.Storage.StorageSizeGB
		}
		out = append(out, res)
	}
	return out
}

// listPath walks one ARM collection, following nextLink only on the management host.
func (a *AzureInventory) listPath(ctx context.Context, path, apiVersion, group string) (InventoryList, error) {
	return a.listPathQuery(ctx, path, apiVersion, group, "")
}

func (a *AzureInventory) listPathQuery(ctx context.Context, path, apiVersion, group, extra string) (InventoryList, error) {
	l, err := a.listPathQueryRaw(ctx, path, apiVersion, group, extra)
	if err != nil {
		return l, err
	}
	return a.capGroups(l).withRegions(), nil
}

// capGroups keeps items from the first MaxGroups resource groups seen when the scope is the subscription.
func (a *AzureInventory) capGroups(l InventoryList) InventoryList {
	if a.lim.MaxGroups <= 0 {
		return l
	}
	seen := map[string]bool{}
	kept := l.Items[:0:0]
	for _, it := range l.Items {
		g := strings.ToLower(it.Group)
		if !seen[g] && len(seen) >= a.lim.MaxGroups {
			l.Truncated = true
			continue
		}
		seen[g] = true
		kept = append(kept, it)
	}
	l.Items = kept
	return l
}

// scopePath is the ARM prefix for a listing: the whole subscription or the credential's group.
func (a *AzureInventory) scopePath(suffix string) string {
	if a.lim.MaxGroups > 0 {
		return "/subscriptions/" + a.az.subscriptionID + suffix
	}
	return a.az.rgPath(suffix)
}

func (a *AzureInventory) listPathQueryRaw(ctx context.Context, path, apiVersion, group, extra string) (InventoryList, error) {
	return pageWalkRaw(ctx, a.lim, func(ctx context.Context, next string) ([]CloudResource, string, error) {
		p := path + "?api-version=" + url.QueryEscape(apiVersion) + extra
		if next != "" {
			p = a.az.client.relativePath(next)
			if !strings.HasPrefix(p, "/") {
				return nil, "", errForeignNextLink
			}
		}
		var resp azureListResponse
		if err := a.az.client.do(ctx, "GET", p, nil, &resp); err != nil {
			return nil, "", err
		}
		return resp.resources(group), resp.NextLink, nil
	})
}

// ResourceGroups lists the subscription's groups, or just the credential's own group when it may not list them.
func (a *AzureInventory) ResourceGroups(ctx context.Context) (InventoryList, error) {
	l, err := a.listPath(ctx, "/subscriptions/"+a.az.subscriptionID+"/resourcegroups", azureAPIVersionResources, "")
	if !errors.Is(err, ErrInventoryDenied) || a.az.resourceGroup == "" {
		return l, err
	}
	var one struct {
		Name     string `json:"name"`
		Location string `json:"location"`
	}
	if gerr := a.az.client.do(ctx, "GET", a.az.rgPath("?api-version="+azureAPIVersionResources), nil, &one); gerr != nil {
		return InventoryList{}, classifyInventoryErr(gerr)
	}
	return InventoryList{Items: []CloudResource{{Name: one.Name, Location: one.Location}}}, nil
}

// VirtualMachines lists VMs with their power state, in the credential's group or the whole subscription.
func (a *AzureInventory) VirtualMachines(ctx context.Context) (InventoryList, error) {
	l, err := a.listPath(ctx, a.scopePath("/providers/Microsoft.Compute/virtualMachines"), azureAPIVersionCompute, a.az.resourceGroup)
	if err != nil {
		return l, err
	}
	// Power state needs its own call; when that is denied the list stays, without power words.
	st, serr := a.listPathQueryRaw(ctx, a.scopePath("/providers/Microsoft.Compute/virtualMachines"), azureAPIVersionCompute, a.az.resourceGroup, "&statusOnly=true")
	if serr != nil {
		return l, nil
	}
	power := map[string]string{}
	for _, it := range st.Items {
		power[strings.ToLower(it.Group+"/"+it.Name)] = it.Power
	}
	for i := range l.Items {
		l.Items[i].Power = power[strings.ToLower(l.Items[i].Group+"/"+l.Items[i].Name)]
	}
	return l, nil
}

// Disks lists managed disks in the credential's resource group.
func (a *AzureInventory) Disks(ctx context.Context) (InventoryList, error) {
	return a.listPath(ctx, a.scopePath("/providers/Microsoft.Compute/disks"), azureAPIVersionDisks, a.az.resourceGroup)
}

// Databases lists PostgreSQL flexible servers and SQL servers; one failing family fails the call.
func (a *AzureInventory) Databases(ctx context.Context) (InventoryList, error) {
	pg, err := a.listPath(ctx, a.scopePath("/providers/Microsoft.DBforPostgreSQL/flexibleServers"), azureAPIVersionPostgres, a.az.resourceGroup)
	if err != nil {
		return InventoryList{}, err
	}
	for i := range pg.Items {
		pg.Items[i].Type = "postgres " + pg.Items[i].Type
	}
	sq, err := a.listPath(ctx, a.scopePath("/providers/Microsoft.Sql/servers"), azureAPIVersionSQL, a.az.resourceGroup)
	if err != nil {
		return InventoryList{}, err
	}
	for i := range sq.Items {
		sq.Items[i].Type = "sql"
	}
	out := a.capGroups(InventoryList{Items: append(pg.Items, sq.Items...), Truncated: pg.Truncated || sq.Truncated})
	if len(out.Items) > a.lim.MaxItems {
		out.Items, out.Truncated = out.Items[:a.lim.MaxItems], true
	}
	return out.withRegions(), nil
}
