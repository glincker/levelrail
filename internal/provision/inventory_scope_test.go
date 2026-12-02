package provision

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// These tests run against httptest servers shaped like the ARM and Compute APIs; no live account was used.
func TestAzureVMPowerStateAndRegions(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/virtualMachines") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.URL.Query().Get("statusOnly") == "true" {
			_, _ = fmt.Fprint(w, `{"value":[{"name":"vm1","id":"/subscriptions/s/resourceGroups/g/providers/Microsoft.Compute/virtualMachines/vm1","properties":{"instanceView":{"statuses":[{"code":"ProvisioningState/succeeded"},{"code":"PowerState/running"}]}}},{"name":"vm2","id":"/subscriptions/s/resourceGroups/g/providers/Microsoft.Compute/virtualMachines/vm2","properties":{"instanceView":{"statuses":[{"code":"PowerState/deallocated"}]}}}]}`)
			return
		}
		_, _ = fmt.Fprint(w, `{"value":[{"name":"vm1","location":"westeurope","id":"/subscriptions/s/resourceGroups/g/providers/Microsoft.Compute/virtualMachines/vm1","properties":{"provisioningState":"Succeeded"}},{"name":"vm2","location":"WestEurope","id":"/subscriptions/s/resourceGroups/g/providers/Microsoft.Compute/virtualMachines/vm2","properties":{}},{"name":"vm3","location":"eastus","id":"/subscriptions/s/resourceGroups/g/providers/Microsoft.Compute/virtualMachines/vm3","properties":{}}]}`)
	}))
	defer srv.Close()
	inv := newAzureInventory(azureCredential{SubscriptionID: "s", ResourceGroup: "g"}, inventoryTS(), srv.URL, InventoryLimits{MaxItems: 10})
	l, err := inv.VirtualMachines(context.Background())
	if err != nil || len(l.Items) != 3 {
		t.Fatalf("vms: %+v %v", l, err)
	}
	if l.Items[0].Power != "running" || l.Items[1].Power != "deallocated" || l.Items[2].Power != "" {
		t.Fatalf("power: %+v", l.Items)
	}
	if len(l.Regions) != 2 || l.Regions[0].Region != "westeurope" || l.Regions[0].Count != 2 {
		t.Fatalf("regions: %+v", l.Regions)
	}
}

func TestAzureSubscriptionWideCapsGroups(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if r.URL.Query().Get("statusOnly") == "true" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		item := func(n, g string) string {
			return `{"name":"` + n + `","location":"westeurope","id":"/subscriptions/s/resourceGroups/` + g + `/providers/Microsoft.Compute/disks/` + n + `","properties":{}}`
		}
		_, _ = fmt.Fprint(w, `{"value":[`+item("a", "g1")+","+item("b", "g2")+","+item("c", "g3")+","+item("d", "g1")+`]}`)
	}))
	defer srv.Close()
	inv := newAzureInventory(azureCredential{SubscriptionID: "s", ResourceGroup: "g1"}, inventoryTS(), srv.URL, InventoryLimits{MaxItems: 10, MaxGroups: 2})
	l, err := inv.Disks(context.Background())
	if err != nil || len(l.Items) != 3 || !l.Truncated {
		t.Fatalf("cap groups: %+v %v", l, err)
	}
	if strings.Contains(paths[0], "resourceGroups") || !strings.HasPrefix(paths[0], "/subscriptions/s/providers/") {
		t.Fatalf("not subscription wide: %v", paths)
	}
	vms, err := inv.VirtualMachines(context.Background())
	if err != nil || len(vms.Items) != 3 || vms.Items[0].Power != "" {
		t.Fatalf("vms without power: %+v %v", vms, err)
	}
}

func TestGCPPowerAndRegions(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, `{"items":{"zones/a":{"instances":[{"name":"i1","zone":"https://x/zones/europe-west1-b","status":"RUNNING"},{"name":"i2","zone":"https://x/zones/europe-west1-b","status":"TERMINATED"},{"name":"i3","zone":"https://x/zones/us-east1-c","status":"RUNNING"}]}}}`)
	}))
	defer srv.Close()
	g := newGCPInventory(inventoryTS(), srv.URL, srv.URL, InventoryLimits{MaxItems: 10})
	l, err := g.Instances(context.Background())
	if err != nil || len(l.Items) != 3 || len(l.Regions) != 2 || l.Regions[0].Count != 2 {
		t.Fatalf("gcp: %+v %v", l, err)
	}
	run, stop := 0, 0
	for _, it := range l.Items {
		switch it.Power {
		case "running":
			run++
		case "stopped":
			stop++
		}
	}
	if run != 2 || stop != 1 {
		t.Fatalf("power: %+v", l.Items)
	}
}
