package provision

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"golang.org/x/oauth2"
)

func inventoryTS() fakeTokenSource {
	return fakeTokenSource{token: &oauth2.Token{AccessToken: "secret-access-token"}}
}

func TestAzureInventoryListsAndPages(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret-access-token" {
			t.Errorf("missing bearer")
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/virtualMachines"):
			_, _ = w.Write([]byte(`{"value":[{"name":"vm1","location":"westeurope","properties":{"provisioningState":"Succeeded","hardwareProfile":{"vmSize":"Standard_B2s"}}}],"nextLink":"` + srv.URL + `/next?page=2"}`))
		case r.URL.Path == "/next":
			_, _ = fmt.Fprint(w, `{"value":[{"name":"vm2","location":"westeurope","properties":{}}]}`)
		case strings.HasSuffix(r.URL.Path, "/disks"):
			_, _ = fmt.Fprint(w, `{"value":[{"name":"d1","location":"westeurope","sku":{"name":"Premium_LRS"},"properties":{"diskSizeGB":64,"diskState":"Attached"}}]}`)
		case strings.HasSuffix(r.URL.Path, "/flexibleServers"):
			_, _ = fmt.Fprint(w, `{"value":[{"name":"pg1","location":"westeurope","sku":{"name":"B1ms"},"properties":{"state":"Ready","storage":{"storageSizeGB":32}}}]}`)
		case strings.HasSuffix(r.URL.Path, "/servers"):
			_, _ = fmt.Fprint(w, `{"value":[{"name":"sql1","location":"westeurope","properties":{"state":"Ready"}}]}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	inv := newAzureInventory(azureCredential{SubscriptionID: "sub", ResourceGroup: "rg"}, inventoryTS(), srv.URL, InventoryLimits{MaxItems: 10})
	vms, err := inv.VirtualMachines(context.Background())
	if err != nil || len(vms.Items) != 2 || vms.Items[0].Type != "Standard_B2s" {
		t.Fatalf("vms: %+v %v", vms, err)
	}
	d, _ := inv.Disks(context.Background())
	if len(d.Items) != 1 || d.Items[0].SizeGB != 64 || d.Items[0].State != "Attached" {
		t.Fatalf("disks: %+v", d)
	}
	db, err := inv.Databases(context.Background())
	if err != nil || len(db.Items) != 2 {
		t.Fatalf("db: %+v %v", db, err)
	}
}

func TestAzureInventoryCapsItemsAndRefusesForeignNextLink(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, `{"value":[{"name":"a"},{"name":"b"},{"name":"c"}],"nextLink":"https://other.example/x"}`)
	}))
	defer srv.Close()
	inv := newAzureInventory(azureCredential{SubscriptionID: "s", ResourceGroup: "g"}, inventoryTS(), srv.URL, InventoryLimits{MaxItems: 2})
	l, err := inv.VirtualMachines(context.Background())
	if err != nil || len(l.Items) != 2 || !l.Truncated {
		t.Fatalf("cap: %+v %v", l, err)
	}
	inv.lim.MaxItems = 10
	if _, err := inv.VirtualMachines(context.Background()); !errors.Is(err, ErrInventoryUnavailable) {
		t.Fatalf("foreign link: %v", err)
	}
}

func TestAzureInventoryFailureHidesProviderText(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "secret-access-token for tenant 1234 denied", http.StatusForbidden)
	}))
	defer srv.Close()
	inv := newAzureInventory(azureCredential{SubscriptionID: "s", ResourceGroup: "g"}, inventoryTS(), srv.URL, InventoryLimits{MaxItems: 5})
	_, err := inv.Disks(context.Background())
	if !errors.Is(err, ErrInventoryDenied) || strings.Contains(err.Error(), "1234") || strings.Contains(err.Error(), "secret") {
		t.Fatalf("err leaks: %v", err)
	}
	// Group listing falls back to the credential's own group when the subscription list is denied.
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/resourcegroups") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = fmt.Fprint(w, `{"name":"g","location":"westeurope"}`)
	}))
	defer srv2.Close()
	inv = newAzureInventory(azureCredential{SubscriptionID: "s", ResourceGroup: "g"}, inventoryTS(), srv2.URL, InventoryLimits{MaxItems: 5})
	g, err := inv.ResourceGroups(context.Background())
	if err != nil || len(g.Items) != 1 || g.Items[0].Name != "g" {
		t.Fatalf("fallback: %+v %v", g, err)
	}
}

func TestGCPInventoryListsPagesAndHidesErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/aggregated/instances") && r.URL.Query().Get("pageToken") == "":
			_, _ = fmt.Fprint(w, `{"items":{"zones/z1":{"instances":[{"name":"i1","zone":"https://x/zones/europe-west1-b","status":"RUNNING","machineType":"https://x/machineTypes/e2-small"}]},"zones/z2":{"warning":{}}},"nextPageToken":"t2"}`)
		case strings.HasSuffix(r.URL.Path, "/aggregated/instances"):
			_, _ = fmt.Fprint(w, `{"items":{"zones/z3":{"instances":[{"name":"i2","zone":"https://x/zones/us-central1-a","status":"TERMINATED"}]}}}`)
		case strings.HasSuffix(r.URL.Path, "/aggregated/disks"):
			_, _ = fmt.Fprint(w, `{"items":{"zones/z1":{"disks":[{"name":"d1","zone":"https://x/zones/z1","status":"READY","sizeGb":"50","type":"https://x/diskTypes/pd-ssd"}]}}}`)
		case strings.HasSuffix(r.URL.Path, "/instances"):
			http.Error(w, "project my-private-project forbidden, token secret-access-token", http.StatusForbidden)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	g := newGCPInventory(inventoryTS(), srv.URL+"/c", srv.URL+"/s", InventoryLimits{MaxItems: 10})
	in, err := g.Instances(context.Background())
	if err != nil || len(in.Items) != 2 || in.Items[0].Location != "europe-west1-b" && in.Items[1].Location != "europe-west1-b" {
		t.Fatalf("instances: %+v %v", in, err)
	}
	d, err := g.Disks(context.Background())
	if err != nil || len(d.Items) != 1 || d.Items[0].SizeGB != 50 || d.Items[0].Type != "pd-ssd" {
		t.Fatalf("disks: %+v %v", d, err)
	}
	_, err = g.SQLInstances(context.Background())
	if !errors.Is(err, ErrInventoryDenied) || strings.Contains(err.Error(), "private") || strings.Contains(err.Error(), "secret") {
		t.Fatalf("sql err: %v", err)
	}
	g.lim.MaxItems = 1
	in, _ = g.Instances(context.Background())
	if len(in.Items) != 1 || !in.Truncated {
		t.Fatalf("cap: %+v", in)
	}
}

func TestInventoryRefusesRedirects(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		t.Errorf("redirect followed with auth %q", r.Header.Get("Authorization"))
	}))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusFound)
	}))
	defer srv.Close()
	g := newGCPInventory(inventoryTS(), srv.URL, srv.URL, InventoryLimits{MaxItems: 5})
	if _, err := g.Instances(context.Background()); err == nil {
		t.Fatal("expected error on redirect")
	}
}
