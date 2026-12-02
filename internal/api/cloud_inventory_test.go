package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/provision"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

type fakeAzureLister struct{ err error }

func (f fakeAzureLister) list(n string) (provision.InventoryList, error) {
	if f.err != nil {
		return provision.InventoryList{}, f.err
	}
	return provision.InventoryList{Items: []provision.CloudResource{{Name: n, Location: "westeurope", Power: "running"}}, Regions: []provision.RegionCount{{Region: "westeurope", Count: 1}}}, nil
}
func (f fakeAzureLister) ResourceGroups(context.Context) (provision.InventoryList, error) {
	return f.list("rg")
}
func (f fakeAzureLister) VirtualMachines(context.Context) (provision.InventoryList, error) {
	return f.list("vm")
}
func (f fakeAzureLister) Disks(context.Context) (provision.InventoryList, error) {
	return f.list("disk")
}
func (f fakeAzureLister) Databases(context.Context) (provision.InventoryList, error) {
	return f.list("db")
}

type fakeGCPLister struct{ fakeAzureLister }

func (f fakeGCPLister) Instances(ctx context.Context) (provision.InventoryList, error) {
	return f.VirtualMachines(ctx)
}
func (f fakeGCPLister) SQLInstances(ctx context.Context) (provision.InventoryList, error) {
	return f.Databases(ctx)
}

func inventoryRouter(t *testing.T) (*Router, *http.Cookie) {
	t.Helper()
	secrets := newFakeNodeProviderSecrets()
	for _, p := range []string{"azure", "gcp"} {
		_ = secrets.SetValue(context.Background(), store.NodeProviderSecretsKey(p), store.NodeProviderTokenEnvKey, `{"client_secret":"super-secret-value"}`)
	}
	db := openTestDB(t)
	rt := NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), db, WithNodeProviderSecrets(secrets))
	rt.runtimeSettings = runtimesettings.New(db, func(string) (string, bool) { return "", false })
	for _, a := range []store.CloudAccount{
		{ID: "azure-one", Provider: "azure", AuthMethod: "static"},
		{ID: "gcp-one", Provider: "gcp", AuthMethod: "static"},
	} {
		if err := db.CreateCloudAccount(context.Background(), a); err != nil {
			t.Fatal(err)
		}
	}
	return rt, loginTestSession(t, rt, db)
}

func swapListers(t *testing.T, err error) {
	t.Helper()
	pa, pg := newAzureLister, newGCPLister
	newAzureLister = func(string, provision.InventoryLimits) (azureLister, error) { return fakeAzureLister{err}, nil }
	newGCPLister = func(string, provision.InventoryLimits) (gcpLister, error) {
		return fakeGCPLister{fakeAzureLister{err}}, nil
	}
	t.Cleanup(func() { newAzureLister, newGCPLister = pa, pg })
}

func TestCloudInventoryRoutes(t *testing.T) {
	rt, root := inventoryRouter(t)
	swapListers(t, nil)
	for _, p := range []string{
		"azure-one/azure/resource-groups", "azure-one/azure/virtual-machines", "azure-one/azure/disks", "azure-one/azure/databases",
		"gcp-one/gcp/instances", "gcp-one/gcp/disks", "gcp-one/gcp/sql-instances",
	} {
		code, body := teamDo(t, rt, http.MethodGet, "/api/v1/cloud-accounts/"+p, "", withCookie(root))
		if code != http.StatusOK || !strings.Contains(body, `"items"`) {
			t.Errorf("GET %s = %d %s", p, code, body)
		}
	}
	if code, _ := teamDo(t, rt, http.MethodGet, "/api/v1/cloud-accounts/gcp-one/azure/disks", "", withCookie(root)); code != http.StatusBadRequest {
		t.Errorf("wrong provider = %d", code)
	}
}

func TestCloudInventoryErrorsAreFixedPhrases(t *testing.T) {
	rt, root := inventoryRouter(t)
	swapListers(t, errors.New("raw provider text super-secret-value tenant 42"))
	code, body := teamDo(t, rt, http.MethodGet, "/api/v1/cloud-accounts/azure-one/azure/disks", "", withCookie(root))
	if code != http.StatusBadGateway || !strings.Contains(body, inventoryUnavailableMsg) || strings.Contains(body, "super-secret") || strings.Contains(body, "tenant") {
		t.Fatalf("got %d %s", code, body)
	}
	swapListers(t, provision.ErrInventoryDenied)
	code, body = teamDo(t, rt, http.MethodGet, "/api/v1/cloud-accounts/gcp-one/gcp/instances", "", withCookie(root))
	if code != http.StatusBadGateway || !strings.Contains(body, inventoryDeniedMsg) {
		t.Fatalf("denied got %d %s", code, body)
	}
}

func TestCloudResourcesFeedAzureGCPFailureIsFixedPhrase(t *testing.T) {
	rt, root := inventoryRouter(t)
	swapListers(t, errors.New("raw provider text super-secret-value tenant 42"))
	code, body := teamDo(t, rt, http.MethodGet, "/api/v1/cloud/resources", "", withCookie(root))
	if code != http.StatusOK || !strings.Contains(body, cloudResourcesUnreachable) || strings.Contains(body, "super-secret") || strings.Contains(body, "tenant") {
		t.Fatalf("got %d %s", code, body)
	}
	swapListers(t, nil)
	_, body = teamDo(t, rt, http.MethodGet, "/api/v1/cloud/resources", "", withCookie(root))
	if !strings.Contains(body, `"machines":1`) || !strings.Contains(body, `"resource_groups":1`) || !strings.Contains(body, `"running":1`) || !strings.Contains(body, `"region":"westeurope"`) {
		t.Fatalf("counts missing: %s", body)
	}
}
