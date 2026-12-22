package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/plugin"
	"github.com/glincker/levelrail/internal/provision"
	"github.com/glincker/levelrail/internal/store"
)

const registryTestDigest = "sha256:0000000000000000000000000000000000000000000000000000000000000001"

func registryManifest(name string, contract int) string {
	m := "api_version: 1\nname: " + name + "\nversion: 1.2.3\nkind: cloud_provider\npublisher: Example Org\n" +
		"image: registry.example.com/team/" + name + "@" + registryTestDigest + "\nabilities: []\n" +
		"outbound_hosts: [api.example-cloud.test]\n" +
		"summary: Example cloud servers\nlinks:\n  docs_home: https://docs.example-cloud.test/\n  console_home: https://console.example-cloud.test/\nscopes: [Read servers, Create servers]\n" +
		"credential_fields:\n  - {name: secret_key, label: Secret key, secret: true, required: true}\n  - {name: project, label: Project}\n"
	if contract > 0 {
		m += "contract_version: " + strconv.Itoa(contract) + "\n"
	}
	return m
}

type fakeCloudHost struct {
	mu      sync.Mutex
	records map[string]plugin.Record
	prov    *fakePluginProv
	srcSeen plugin.CredentialSource
}

func (h *fakeCloudHost) List(context.Context) ([]plugin.Record, error) {
	var out []plugin.Record
	for _, r := range h.records {
		out = append(out, r)
	}
	return out, nil
}

func (h *fakeCloudHost) Get(_ context.Context, name string) (plugin.Record, error) {
	r, ok := h.records[name]
	if !ok {
		return plugin.Record{}, plugin.ErrNotFound
	}
	return r, nil
}

func (h *fakeCloudHost) CloudProvisioner(_ string, src plugin.CredentialSource) cloudPluginProvisioner {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.srcSeen = src
	h.prov.src = src
	return h.prov
}

type fakePluginProv struct {
	*fakeNodeProvisioner
	src       plugin.CredentialSource
	validOK   bool
	validErr  error
	tagged    []plugin.ServerRef
	seenCreds []string
}

func (f *fakePluginProv) ValidateCredential(ctx context.Context) (bool, string, error) {
	raw, err := f.src(ctx, "scaleway")
	if err != nil {
		return false, "", err
	}
	f.seenCreds = append(f.seenCreds, string(raw))
	return f.validOK, "", f.validErr
}

func (f *fakePluginProv) ListServersByTag(context.Context, string) ([]plugin.ServerRef, error) {
	return f.tagged, nil
}

func pluginRecordFor(name, state string, contract int) plugin.Record {
	return plugin.Record{
		Name: name, Version: "1.2.3", Kind: plugin.KindCloudProvider, Digest: registryTestDigest, KeyID: "key1",
		Manifest: registryManifest(name, contract), State: state, OutboundHosts: []string{"api.example-cloud.test"},
		RequestedAbilities: []string{}, Publisher: "Example Org",
	}
}

//nolint:unparam // the host is kept for tests that grow to need it
func registryFixture(t *testing.T, recs ...plugin.Record) (*Router, *store.DB, *fakeCloudHost, *fakePluginProv, *fakeNodeProviderSecrets, *http.Cookie) {
	t.Helper()
	experimental.Set(experimental.Plugins)
	t.Cleanup(func() { experimental.Set(experimental.All()...) })
	secrets := newFakeNodeProviderSecrets()
	builtin := &fakeNodeProvisioner{createServerID: "srv-1", createIPAddr: "1.2.3.4"}
	rt, db := newTestRouterWithNodeProvisioning(t, secrets, builtin)
	prov := &fakePluginProv{fakeNodeProvisioner: &fakeNodeProvisioner{createServerID: "plug-1", createIPAddr: "5.6.7.8"}, validOK: true}
	host := &fakeCloudHost{records: map[string]plugin.Record{}, prov: prov}
	for _, r := range recs {
		host.records[r.Name] = r
	}
	rt.cloudPlugins = host
	return rt, db, host, prov, secrets, loginTestSession(t, rt, db)
}

func storePluginCredential(t *testing.T, s *fakeNodeProviderSecrets, id, value string) {
	t.Helper()
	if err := s.SetValue(context.Background(), store.NodeProviderSecretsKey(id), store.NodeProviderTokenEnvKey, value); err != nil {
		t.Fatal(err)
	}
}

func TestRegistryBuiltinsResolveUnchanged(t *testing.T) {
	rt, _, _, _, secrets, _ := registryFixture(t, pluginRecordFor("scaleway", plugin.StateEnabled, 1))
	storePluginCredential(t, secrets, "hetzner", "tok")
	p, ok, _, _ := rt.resolveNodeProvisioner(context.Background(), "hetzner")
	if !ok {
		t.Fatal("hetzner must resolve")
	}
	if _, isPlugin := p.(pluginNodeProvisioner); isPlugin {
		t.Fatal("a built in provider must not resolve to a plugin")
	}
	if rt.isPluginProvider(context.Background(), "hetzner") || rt.isPluginProvider(context.Background(), nodeProviderCustom) {
		t.Fatal("built in ids are never plugin providers")
	}
}

func TestRegistryEnabledPluginResolvesWithProvenance(t *testing.T) {
	rt, _, _, _, secrets, _ := registryFixture(t, pluginRecordFor("scaleway", plugin.StateEnabled, 1))
	storePluginCredential(t, secrets, "scaleway", `{"secret_key":"s3cr3t"}`)
	p, ok, status, msg := rt.resolveNodeProvisioner(context.Background(), "scaleway")
	if !ok {
		t.Fatalf("enabled plugin must resolve: %d %s", status, msg)
	}
	v, d := pluginProvenance(p)
	if v != "1.2.3" || d != registryTestDigest {
		t.Fatalf("provenance = %q %q", v, d)
	}
}

func TestRegistryRefusals(t *testing.T) {
	tests := []struct {
		name   string
		rec    plugin.Record
		flag   bool
		cred   bool
		status int
		reason string
	}{
		{"disabled", pluginRecordFor("scaleway", plugin.StateDisabled, 1), true, true, http.StatusConflict, pluginProviderDisabled},
		{"flag off", pluginRecordFor("scaleway", plugin.StateEnabled, 1), false, true, http.StatusConflict, pluginProviderFlagOff},
		{"newer contract", pluginRecordFor("scaleway", plugin.StateEnabled, 9), true, true, http.StatusConflict, pluginProviderContract},
		{"no credential", pluginRecordFor("scaleway", plugin.StateEnabled, 1), true, false, http.StatusBadRequest, pluginProviderNoCredential},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rt, _, _, _, secrets, _ := registryFixture(t, tc.rec)
			if !tc.flag {
				experimental.Set()
			}
			if tc.cred {
				storePluginCredential(t, secrets, "scaleway", `{"secret_key":"s3cr3t"}`)
			}
			_, perr := rt.resolvePluginProvisioner(context.Background(), "scaleway", nil)
			if perr == nil || perr.Reason != tc.reason || perr.Status != tc.status {
				t.Fatalf("got %+v, want reason %s status %d", perr, tc.reason, tc.status)
			}
			if tc.reason == pluginProviderContract {
				var cv *plugin.ContractVersionError
				if !errors.As(perr, &cv) {
					t.Fatalf("contract refusal must unwrap to ContractVersionError: %v", perr)
				}
			}
			if strings.Contains(perr.Msg, "s3cr3t") {
				t.Fatal("refusal leaked the credential")
			}
		})
	}
}

func TestRegistryUnknownIDStaysNotFound(t *testing.T) {
	rt, _, _, _, _, _ := registryFixture(t)
	experimental.Set()
	_, ok, status, _ := rt.resolveNodeProvisioner(context.Background(), "nope")
	if ok || status != http.StatusNotFound {
		t.Fatalf("unknown provider = ok %v status %d, want 404", ok, status)
	}
}

func TestRegistryBuiltinIDNeverShadowedByPlugin(t *testing.T) {
	rt, db, _, _, secrets, cookie := registryFixture(t, pluginRecordFor("hetzner", plugin.StateEnabled, 1))
	storePluginCredential(t, secrets, "hetzner", "tok")
	if rt.isPluginProvider(context.Background(), "hetzner") {
		t.Fatal("a plugin must not take a built in id")
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/node-providers", ""))
	var out []nodeProviderResource
	if err := json.NewDecoder(rec.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range out {
		if e.ID == "hetzner" {
			n++
			if e.Source != providerSourceBuiltin {
				t.Fatalf("hetzner source = %s", e.Source)
			}
		}
	}
	if n != 1 {
		t.Fatalf("hetzner listed %d times", n)
	}
	_ = db
}

func TestMergedProviderListingShapeAndDefaults(t *testing.T) {
	rt, _, _, _, secrets, cookie := registryFixture(t, pluginRecordFor("scaleway", plugin.StateEnabled, 1))
	storePluginCredential(t, secrets, "scaleway", `{"secret_key":"s3cr3t"}`)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/node-providers", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "s3cr3t") {
		t.Fatal("listing leaked a credential")
	}
	var out []nodeProviderResource
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out) != len(nodeProviderNames)+2 {
		t.Fatalf("got %d entries, want built ins plus custom plus the plugin", len(out))
	}
	var sc *nodeProviderResource
	for i := range out {
		e := &out[i]
		if e.Provider != e.ID || e.Name == "" || e.Source == "" || e.CredentialFields == nil || !e.ContractOK {
			t.Fatalf("entry shape: %+v", *e)
		}
		if e.Source == providerSourceBuiltin && !e.Installed {
			t.Fatalf("built in %s must be installed", e.ID)
		}
		if e.ID == "scaleway" {
			sc = e
		}
	}
	if sc == nil || sc.Source != providerSourcePlugin || !sc.Installed || !sc.HasToken || sc.Status != nodeProviderStatusConnected {
		t.Fatalf("plugin entry: %+v", sc)
	}
	if len(sc.CredentialFields) != 2 || sc.CredentialFields[0].Name != "secret_key" || !sc.CredentialFields[0].Secret {
		t.Fatalf("credential fields: %+v", sc.CredentialFields)
	}
	if sc.Summary != "Example cloud servers" || sc.Links.DocsHome != "https://docs.example-cloud.test/" || len(sc.Scopes) != 2 {
		t.Fatalf("plugin display fields: %+v", sc)
	}
	for _, e := range out {
		if e.Source == providerSourceBuiltin && (e.Summary != "" || e.Links != (plugin.ProviderLinks{}) || e.Scopes == nil || len(e.Scopes) != 0) {
			t.Fatalf("built in %s must return empty display fields: %+v", e.ID, e)
		}
	}
	if sc.TrustTier != "verified" || sc.Publisher != "Example Org" || sc.PluginState != plugin.StateEnabled {
		t.Fatalf("plugin metadata: %+v", sc)
	}
	// No marketplace source is configured, so nothing installable and no outbound call.
	for _, e := range out {
		if e.Source == providerSourceInstallable {
			t.Fatalf("unexpected installable entry %s", e.ID)
		}
	}
}

func TestPluginCredentialSourceReadsStoredEntryForPluginID(t *testing.T) {
	rt, _, _, _, secrets, _ := registryFixture(t)
	storePluginCredential(t, secrets, "scaleway", `{"secret_key":"abc"}`)
	storePluginCredential(t, secrets, "hetzner", "other")
	got, err := rt.pluginCredentialSource()(context.Background(), "scaleway")
	if err != nil || string(got) != `{"secret_key":"abc"}` {
		t.Fatalf("source = %q, %v", got, err)
	}
	got[0] = 'X'
	again, _ := rt.pluginCredentialSource()(context.Background(), "scaleway")
	if string(again) != `{"secret_key":"abc"}` {
		t.Fatal("source must return a fresh copy")
	}
	if _, err := rt.pluginCredentialSource()(context.Background(), "absent"); err == nil {
		t.Fatal("a missing entry must error")
	}
}

func TestPluginConnectTestAndDisconnect(t *testing.T) {
	rt, _, _, prov, secrets, cookie := registryFixture(t, pluginRecordFor("scaleway", plugin.StateEnabled, 1))

	bad := httptest.NewRecorder()
	rt.Handler().ServeHTTP(bad, authedRequest(t, cookie, http.MethodPost, "/api/v1/node-providers", `{"provider":"scaleway","method":"plugin","credentials":{"nope":"x"}}`))
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("unknown field status = %d", bad.Code)
	}
	missing := httptest.NewRecorder()
	rt.Handler().ServeHTTP(missing, authedRequest(t, cookie, http.MethodPost, "/api/v1/node-providers", `{"provider":"scaleway","method":"plugin","credentials":{"project":"p"}}`))
	if missing.Code != http.StatusBadRequest || !strings.Contains(missing.Body.String(), "secret_key") {
		t.Fatalf("required field status = %d body %s", missing.Code, missing.Body.String())
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/node-providers", `{"provider":"scaleway","method":"plugin","verify":true,"credentials":{"secret_key":"s3cr3t","project":"p1"}}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("connect status = %d body %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "s3cr3t") {
		t.Fatal("connect response leaked the credential")
	}
	stored, err := secrets.Resolve(context.Background(), store.NodeProviderSecretsKey("scaleway"), store.NodeProviderTokenEnvKey)
	if err != nil || !strings.Contains(stored, "s3cr3t") {
		t.Fatalf("credential not sealed under the plugin id: %v", err)
	}
	if len(prov.seenCreds) != 1 || !strings.Contains(prov.seenCreds[0], "s3cr3t") {
		t.Fatalf("verify must send the candidate to the plugin once: %v", prov.seenCreds)
	}

	test := httptest.NewRecorder()
	rt.Handler().ServeHTTP(test, authedRequest(t, cookie, http.MethodPost, "/api/v1/node-providers/scaleway/test", ""))
	var res nodeProviderTestResult
	if err := json.Unmarshal(test.Body.Bytes(), &res); err != nil || !res.OK || strings.Contains(test.Body.String(), "s3cr3t") {
		t.Fatalf("test result: %s", test.Body.String())
	}

	prov.validOK = false
	refused := httptest.NewRecorder()
	rt.Handler().ServeHTTP(refused, authedRequest(t, cookie, http.MethodPost, "/api/v1/node-providers/scaleway/test", ""))
	if err := json.Unmarshal(refused.Body.Bytes(), &res); err != nil || res.OK {
		t.Fatalf("a refused credential must report not ok: %s", refused.Body.String())
	}

	del := httptest.NewRecorder()
	rt.Handler().ServeHTTP(del, authedRequest(t, cookie, http.MethodDelete, "/api/v1/node-providers/scaleway", ""))
	if del.Code != http.StatusNoContent {
		t.Fatalf("disconnect status = %d", del.Code)
	}
	if ok, _ := secrets.Exists(context.Background(), store.NodeProviderSecretsKey("scaleway"), store.NodeProviderTokenEnvKey); ok {
		t.Fatal("disconnect must remove the stored credential")
	}
}

const pluginProvisionBody = `{"provider":"scaleway","region":"fr-par-1","size":"s","name":"edge-1","control_plane_addr":"cp.example.com:9443"}`

func TestPluginProvisionRequiresBudgetThenRecordsProvenance(t *testing.T) {
	rt, db, _, prov, secrets, cookie := registryFixture(t, pluginRecordFor("scaleway", plugin.StateEnabled, 1))
	storePluginCredential(t, secrets, "scaleway", `{"secret_key":"s3cr3t"}`)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/nodes/provision", pluginProvisionBody))
	if rec.Code == http.StatusCreated || !strings.Contains(rec.Body.String(), spendCodeRequired) {
		t.Fatalf("a plugin provider with no budget must be refused: %d %s", rec.Code, rec.Body.String())
	}
	if prov.createCalls != 0 {
		t.Fatal("no server may be created without a budget")
	}

	putBudget(t, db, store.SpendBudget{ScopeType: "instance", AmountMicros: 10 * spendMicros})
	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/nodes/provision", pluginProvisionBody))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d body %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "s3cr3t") {
		t.Fatal("provision response leaked the credential")
	}
	var out nodeProvisionResource
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	row, err := db.GetNodeProvision(context.Background(), out.ID)
	if err != nil {
		t.Fatal(err)
	}
	if row.Provider != "scaleway" || row.PluginVersion != "1.2.3" || row.PluginDigest != registryTestDigest || row.ProviderServerID != "plug-1" {
		t.Fatalf("row = %+v", row)
	}
	opts := prov.lastCreateOpts
	if opts.ProvisionID != out.ID || !strings.Contains(opts.UserData, "cp.example.com:9443") || opts.UserData == "" {
		t.Fatalf("create opts must carry the provision id and cloud-init user data: %+v", opts.ProvisionID)
	}
}

func TestPluginProvisionTypedRefusals(t *testing.T) {
	for _, tc := range []struct {
		name  string
		state string
		cv    int
		flag  bool
		want  string
	}{
		{"disabled", plugin.StateDisabled, 1, true, "disabled"},
		{"contract", plugin.StateEnabled, 9, true, "newer than this host"},
		{"flag off", plugin.StateEnabled, 1, false, "experimental plugins"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, _, prov, secrets, cookie := registryFixture(t, pluginRecordFor("scaleway", tc.state, tc.cv))
			storePluginCredential(t, secrets, "scaleway", `{"secret_key":"s3cr3t"}`)
			putBudget(t, db, store.SpendBudget{ScopeType: "instance", AmountMicros: 10 * spendMicros})
			if !tc.flag {
				experimental.Set()
			}
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/nodes/provision", pluginProvisionBody))
			if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), tc.want) {
				t.Fatalf("status = %d body %s", rec.Code, rec.Body.String())
			}
			if prov.createCalls != 0 {
				t.Fatal("a refused provision must not call the plugin")
			}
		})
	}
}

func TestPluginProvisionMissingCredential(t *testing.T) {
	rt, db, _, prov, _, cookie := registryFixture(t, pluginRecordFor("scaleway", plugin.StateEnabled, 1))
	putBudget(t, db, store.SpendBudget{ScopeType: "instance", AmountMicros: 10 * spendMicros})
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/nodes/provision", pluginProvisionBody))
	if rec.Code != http.StatusBadRequest || prov.createCalls != 0 {
		t.Fatalf("status = %d create calls %d", rec.Code, prov.createCalls)
	}
}

func TestFindTaggedServerUsesPluginTagListing(t *testing.T) {
	rt, _, _, prov, _, _ := registryFixture(t)
	prov.tagged = []plugin.ServerRef{{ID: "left-behind", Status: provision.ServerStatusRunning}}
	id, failure := rt.findTaggedServer(context.Background(), pluginNodeProvisioner{cloudPluginProvisioner: prov}, "fr-par-1", "npv_x", "could not create")
	if id != "left-behind" || failure != "could not create" {
		t.Fatalf("id %q failure %q", id, failure)
	}
	prov.tagged = nil
	if id, _ := rt.findTaggedServer(context.Background(), pluginNodeProvisioner{cloudPluginProvisioner: prov}, "fr-par-1", "npv_x", "f"); id != "" {
		t.Fatalf("no server must stay empty, got %q", id)
	}
}

func TestPluginProvidersHaveNoCloudAccounts(t *testing.T) {
	rt, _, _, _, secrets, _ := registryFixture(t, pluginRecordFor("scaleway", plugin.StateEnabled, 1))
	storePluginCredential(t, secrets, "scaleway", `{"secret_key":"s3cr3t"}`)
	_, ok, status, _ := rt.resolveNodeProvisionerForAccount(context.Background(), "scaleway", "acct_1")
	if ok || status != http.StatusBadRequest {
		t.Fatalf("account on a plugin provider = ok %v status %d", ok, status)
	}
}

func TestProviderDisplayIsSanitizedOnTheWire(t *testing.T) {
	sum, _, scopes := providerDisplay("hi\u202e there\x1b", plugin.ProviderLinks{}, []string{"a\u200bb", "\u202e"})
	if sum != "hi there" || len(scopes) != 1 || scopes[0] != "ab" {
		t.Fatalf("got %q %q", sum, scopes)
	}
}
