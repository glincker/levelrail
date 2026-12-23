package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/plugin"
	"github.com/glincker/levelrail/internal/store"
)

// providerSummaryMax matches the manifest limit on the dialog summary.
const providerSummaryMax = 160

// Provider sources in GET /api/v1/node-providers.
const (
	providerSourceBuiltin     = "builtin"
	providerSourcePlugin      = "plugin"
	providerSourceInstallable = "installable"

	// methodPlugin is the connection method of every cloud provider plugin.
	methodPlugin = "plugin"
	// installableCategory marks a marketplace entry as a cloud provider.
	installableCategory = "cloud_provider"
	// pluginCredentialMaxValueLen bounds one credential field value at connect.
	pluginCredentialMaxValueLen = 8192
)

// builtinProviderNames are display names of the providers compiled in.
var builtinProviderNames = map[string]string{
	"hetzner": "Hetzner", "digitalocean": "DigitalOcean", "vultr": "Vultr", "linode": "Linode",
	"hostinger": "Hostinger", "aws": "Amazon Web Services", "azure": "Microsoft Azure",
	"gcp": "Google Cloud", "oracle": "Oracle Cloud", nodeProviderCustom: "Manual data center",
}

// builtinProviderIDs lists the ids a provider plugin may never take.
func builtinProviderIDs() []string {
	// ref: 265bd46d4a73
	return append(append([]string{}, nodeProviderNames...), nodeProviderCustom)
}

// cloudPluginProvisioner is what the registry needs from a plugin adapter.
type cloudPluginProvisioner interface {
	NodeProvisioner
	ValidateCredential(ctx context.Context) (bool, string, error)
	ListServersByTag(ctx context.Context, tag string) ([]plugin.ServerRef, error)
}

// cloudPluginHost is the plugin runtime surface the registry reads.
// *plugin.Manager satisfies it through managerCloudHost.
type cloudPluginHost interface {
	List(ctx context.Context) ([]plugin.Record, error)
	Get(ctx context.Context, name string) (plugin.Record, error)
	CloudProvisioner(id string, src plugin.CredentialSource) cloudPluginProvisioner
}

type managerCloudHost struct{ m *plugin.Manager }

func (h managerCloudHost) List(ctx context.Context) ([]plugin.Record, error) { return h.m.List(ctx) }

func (h managerCloudHost) Get(ctx context.Context, name string) (plugin.Record, error) {
	return h.m.Get(ctx, name)
}

func (h managerCloudHost) CloudProvisioner(id string, src plugin.CredentialSource) cloudPluginProvisioner {
	return h.m.CloudProvisioner(id, src)
}

func (rt *Router) cloudHost() cloudPluginHost {
	if rt.cloudPlugins != nil {
		return rt.cloudPlugins
	}
	if rt.plugins != nil {
		return managerCloudHost{m: rt.plugins}
	}
	return nil
}

// Reasons a provider plugin cannot take a call.
const (
	pluginProviderFlagOff      = "flag_off"
	pluginProviderDisabled     = "disabled"
	pluginProviderContract     = "contract"
	pluginProviderNoCredential = "no_credential" //nolint:gosec // a reason code, not a credential
	pluginProviderUnavailable  = "unavailable"
)

// pluginProviderError is the typed refusal for a provider plugin that cannot be used right now.
type pluginProviderError struct {
	Reason string
	Status int
	Msg    string
	cause  error
}

func (e *pluginProviderError) Error() string { return e.Msg }
func (e *pluginProviderError) Unwrap() error { return e.cause }

// isKnownProviderID is true for a built in or an installed cloud provider plugin.
func (rt *Router) isKnownProviderID(ctx context.Context, id string) bool {
	if isKnownNodeProvider(id) {
		return true
	}
	_, err := rt.pluginRecord(ctx, id)
	return err == nil
}

// isPluginProvider is true for an installed provider plugin that is not a built in id.
func (rt *Router) isPluginProvider(ctx context.Context, id string) bool {
	return !isKnownNodeProvider(id) && id != nodeProviderCustom && rt.isKnownProviderID(ctx, id)
}

func (rt *Router) pluginRecord(ctx context.Context, id string) (plugin.Record, error) {
	host := rt.cloudHost()
	if host == nil || id == "" {
		return plugin.Record{}, plugin.ErrNotFound
	}
	rec, err := host.Get(ctx, id)
	if err != nil {
		return plugin.Record{}, err
	}
	if rec.Kind != plugin.KindCloudProvider {
		return plugin.Record{}, plugin.ErrNotFound
	}
	return rec, nil
}

// pluginCredentialSource reads the same envelope encrypted entry the built in providers use, keyed by plugin id.
func (rt *Router) pluginCredentialSource() plugin.CredentialSource {
	return func(ctx context.Context, id string) ([]byte, error) {
		if rt.nodeProviderSecrets == nil {
			return nil, errors.New("no secret store")
		}
		v, err := rt.nodeProviderSecrets.Resolve(ctx, store.NodeProviderSecretsKey(id), store.NodeProviderTokenEnvKey)
		if err != nil {
			return nil, err
		}
		return []byte(v), nil
	}
}

// candidateCredentialSource hands out a fresh copy of a not yet stored credential per call.
func candidateCredentialSource(value string) plugin.CredentialSource {
	return func(context.Context, string) ([]byte, error) { return []byte(value), nil }
}

// pluginNodeProvisioner records which plugin build created a server.
type pluginNodeProvisioner struct {
	cloudPluginProvisioner
	version, digest string
}

func (p pluginNodeProvisioner) PluginProvenance() (string, string) { return p.version, p.digest }

// resolvePluginProvisioner builds the provisioner for one enabled provider plugin. src nil reads the stored credential.
func (rt *Router) resolvePluginProvisioner(ctx context.Context, id string, src plugin.CredentialSource) (pluginNodeProvisioner, *pluginProviderError) {
	rec, err := rt.pluginRecord(ctx, id)
	if err != nil {
		return pluginNodeProvisioner{}, &pluginProviderError{Reason: pluginProviderUnavailable, Status: http.StatusNotFound, Msg: "unknown provider"}
	}
	if !experimental.Enabled(experimental.Plugins) {
		return pluginNodeProvisioner{}, &pluginProviderError{Reason: pluginProviderFlagOff, Status: http.StatusConflict, Msg: "cloud provider plugins need the experimental plugins feature on"}
	}
	if rec.State != plugin.StateEnabled {
		return pluginNodeProvisioner{}, &pluginProviderError{Reason: pluginProviderDisabled, Status: http.StatusConflict, Msg: "the " + id + " provider plugin is " + rec.State + ", enable it in Settings, Plugins"}
	}
	if _, merr := plugin.ParseManifest([]byte(rec.Manifest)); merr != nil {
		var cv *plugin.ContractVersionError
		if errors.As(merr, &cv) {
			return pluginNodeProvisioner{}, &pluginProviderError{Reason: pluginProviderContract, Status: http.StatusConflict, Msg: merr.Error(), cause: merr}
		}
		return pluginNodeProvisioner{}, &pluginProviderError{Reason: pluginProviderUnavailable, Status: http.StatusConflict, Msg: "the " + id + " provider plugin manifest is not usable", cause: merr}
	}
	if src == nil {
		if rt.nodeProviderSecrets == nil {
			return pluginNodeProvisioner{}, &pluginProviderError{Reason: pluginProviderUnavailable, Status: http.StatusNotImplemented, Msg: "node provisioning is not configured on this control plane (no master key set)"}
		}
		ok, eerr := rt.nodeProviderSecrets.Exists(ctx, store.NodeProviderSecretsKey(id), store.NodeProviderTokenEnvKey)
		if eerr != nil || !ok {
			return pluginNodeProvisioner{}, &pluginProviderError{Reason: pluginProviderNoCredential, Status: http.StatusBadRequest, Msg: "no credential is stored for this provider yet"}
		}
		src = rt.pluginCredentialSource()
	}
	return pluginNodeProvisioner{cloudPluginProvisioner: rt.cloudHost().CloudProvisioner(id, src), version: rec.Version, digest: rec.Digest}, nil
}

// resolvePluginNodeProvisioner is the plugin branch of resolveNodeProvisionerForAccount.
func (rt *Router) resolvePluginNodeProvisioner(ctx context.Context, id, accountID string) (NodeProvisioner, bool, int, string) {
	if accountID != "" {
		if !rt.isKnownProviderID(ctx, id) {
			return nil, false, http.StatusNotFound, "unknown provider"
		}
		return nil, false, http.StatusBadRequest, "provider plugins have no cloud accounts"
	}
	p, perr := rt.resolvePluginProvisioner(ctx, id, nil)
	if perr != nil {
		return nil, false, perr.Status, perr.Msg
	}
	return p, true, 0, ""
}

// pluginCredentialValue validates the connect fields against the plugin's declared credential fields and
// returns the JSON object stored, and later handed to the plugin on each call.
func (rt *Router) pluginCredentialValue(ctx context.Context, req setNodeProviderCredentialRequest) (value, msg string) {
	rec, err := rt.pluginRecord(ctx, req.Provider)
	if err != nil {
		return "", "unknown provider"
	}
	man, err := plugin.ParseManifest([]byte(rec.Manifest))
	if err != nil {
		return "", "the provider plugin manifest is not usable"
	}
	modes := man.EffectiveCredentialModes()
	mode, found := plugin.PickCredentialMode(modes, strings.TrimSpace(req.Mode))
	if !found {
		if req.Mode != "" {
			return "", "unknown credential mode " + sanitizeModeID(req.Mode)
		}
		return "", "credential mode is required: choose one of " + modeIDList(modes)
	}
	declared := map[string]plugin.CredentialField{}
	for _, f := range mode.Fields {
		declared[f.Name] = f
	}
	out := map[string]string{}
	for k, v := range req.Credentials {
		if _, ok := declared[k]; !ok {
			// A blank value for a field this mode does not declare carries nothing, so it is dropped.
			if strings.TrimSpace(v) == "" {
				continue
			}
			return "", "unknown credential field " + sanitizeModeID(k)
		}
		if len(v) > pluginCredentialMaxValueLen {
			return "", "credential field " + k + " is too long"
		}
		if strings.TrimSpace(v) != "" {
			out[k] = v
		}
	}
	for _, f := range mode.Fields {
		if f.Required && out[f.Name] == "" {
			return "", "credential field " + f.Name + " is required"
		}
	}
	if len(out) == 0 {
		return "", "credentials are required"
	}
	out[plugin.ReservedCredentialModeKey] = mode.ID
	encoded, err := json.Marshal(out) //nolint:gosec // sealed by nodeProviderSecrets.SetValue, never logged or returned
	if err != nil {
		return "", "internal error"
	}
	return string(encoded), ""
}

// sanitizeModeID bounds a caller supplied id before it appears in an error text.
func sanitizeModeID(s string) string {
	s = plugin.SanitizeDisplayText(s)
	if r := []rune(s); len(r) > 40 {
		s = string(r[:40])
	}
	return s
}

func modeIDList(modes []plugin.CredentialMode) string {
	ids := make([]string, 0, len(modes))
	for _, m := range modes {
		ids = append(ids, m.ID)
	}
	return strings.Join(ids, ", ")
}

// storedPluginMode reads the mode id sealed with a connected plugin credential. Credentials
// stored before modes existed belong to the implicit default mode.
func (rt *Router) storedPluginMode(ctx context.Context, id string, modes []plugin.CredentialMode) string {
	if rt.nodeProviderSecrets == nil || len(modes) == 0 {
		return ""
	}
	raw, err := rt.nodeProviderSecrets.Resolve(ctx, store.NodeProviderSecretsKey(id), store.NodeProviderTokenEnvKey)
	if err != nil {
		return ""
	}
	var env struct {
		Mode string `json:"mode"`
	}
	_ = json.Unmarshal([]byte(raw), &env)
	if env.Mode == "" && len(modes) == 1 && modes[0].ID == plugin.DefaultCredentialModeID {
		return plugin.DefaultCredentialModeID
	}
	for _, m := range modes {
		if m.ID == env.Mode {
			return m.ID
		}
	}
	return ""
}

// testPluginCredential asks the plugin to validate value without storing it. The plugin's detail is
// already redacted and bounded by the adapter.
func (rt *Router) testPluginCredential(ctx context.Context, id, value string) (bool, string) {
	p, perr := rt.resolvePluginProvisioner(ctx, id, candidateCredentialSource(value))
	if perr != nil {
		return false, perr.Msg
	}
	ctx, cancel := context.WithTimeout(ctx, nodeProviderTestTimeout)
	defer cancel()
	ok, detail, err := p.ValidateCredential(ctx)
	if err != nil {
		return false, "Could not complete a call to the provider plugin: " + sanitizeProviderErr(err)
	}
	if !ok {
		if detail == "" {
			detail = "the provider plugin refused the credential"
		}
		return false, "The provider refused the credential: " + detail
	}
	if detail != "" {
		// The plugin's detail already went through its redactor; it names who the key belongs to.
		return true, "Connected: " + detail
	}
	return true, "Connected: the provider accepted the credential for a read-only call."
}

// tagLookup is implemented by provisioners that can find servers by provision id tag.
type tagLookup interface {
	ListServersByTag(ctx context.Context, tag string) ([]plugin.ServerRef, error)
}

// pluginTaggedServer resolves an unknown create outcome through the plugin's tag listing.
func (rt *Router) pluginTaggedServer(ctx context.Context, l tagLookup, provisionID, failure string) (string, string) {
	refs, err := l.ListServersByTag(ctx, provisionID)
	if err != nil {
		rt.logger.Error("api: node provision: plugin orphan lookup failed", slog.String("provision_id", provisionID))
		return "", failure + "; could not confirm no server was left, check the provider console for a server tagged " + provisionID
	}
	if len(refs) == 0 {
		return "", failure
	}
	return refs[0].ID, failure
}

// builtinProviderEntry is the listing shape of a compiled in provider.
func builtinProviderEntry(id string) nodeProviderResource {
	name := builtinProviderNames[id]
	if name == "" {
		name = id
	}
	return nodeProviderResource{
		ID: id, Name: name, Source: providerSourceBuiltin, Installed: true, Logo: id,
		CredentialFields: []plugin.CredentialField{}, CredentialModes: []plugin.CredentialMode{}, ContractOK: true, Scopes: []string{},
	}
}

// pluginProviderEntries lists installed provider plugins in the shared listing shape.
func (rt *Router) pluginProviderEntries(ctx context.Context) ([]nodeProviderResource, error) {
	host := rt.cloudHost()
	if host == nil {
		return nil, nil
	}
	recs, err := host.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list provider plugins: %w", err)
	}
	var out []nodeProviderResource
	for _, rec := range recs {
		// A built in id always wins, so a stray record never shadows one.
		if rec.Kind != plugin.KindCloudProvider || isKnownNodeProvider(rec.Name) || rec.Name == nodeProviderCustom {
			continue
		}
		e := nodeProviderResource{
			ID: rec.Name, Name: rec.Name, Source: providerSourcePlugin, Installed: true, Logo: rec.Name,
			CredentialFields: []plugin.CredentialField{}, CredentialModes: []plugin.CredentialMode{}, ContractOK: true, Publisher: rec.Publisher, Scopes: []string{},
			EgressHosts: nonNil(rec.OutboundHosts), Abilities: nonNil(rec.RequestedAbilities), PluginState: rec.State,
			TrustTier: "community",
		}
		if rec.KeyID != "" {
			e.TrustTier = "verified"
		}
		if man, merr := plugin.ParseManifest([]byte(rec.Manifest)); merr == nil {
			e.DisplayName = plugin.SanitizeDisplayText(man.DisplayName)
			e.CredentialFields = man.CredentialFields
			e.CredentialModes = man.EffectiveCredentialModes()
			e.Summary, e.Links, e.Scopes = providerDisplay(man.Summary, man.Links, man.Scopes)
		} else {
			var cv *plugin.ContractVersionError
			e.ContractOK = !errors.As(merr, &cv)
		}
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b nodeProviderResource) int { return strings.Compare(a.ID, b.ID) })
	return out, nil
}

// installableProviderEntries lists provider plugins from operator configured signed indexes. With no
// source configured the marketplace makes no outbound call and the list is empty.
func (rt *Router) installableProviderEntries(ctx context.Context, taken map[string]bool) []nodeProviderResource {
	if rt.marketplace == nil {
		return nil
	}
	cat, err := rt.marketplace.Catalog(ctx, false)
	if err != nil {
		rt.logger.Warn("api: provider marketplace unavailable", slog.String("error", err.Error()))
		return nil
	}
	var out []nodeProviderResource
	for _, ce := range cat.Entries {
		if !slices.Contains(ce.Categories, installableCategory) || ce.Installed || taken[ce.ID] || isKnownNodeProvider(ce.ID) || ce.ID == nodeProviderCustom {
			continue
		}
		logo := ce.Icon
		if logo == "" {
			logo = ce.ID
		}
		tier := "community"
		if ce.KeyTrusted {
			tier = "verified"
		}
		taken[ce.ID] = true
		e := nodeProviderResource{
			ID: ce.ID, Name: firstSet(ce.Name, ce.ID), Source: providerSourceInstallable, Logo: logo,
			CredentialFields: []plugin.CredentialField{}, CredentialModes: []plugin.CredentialMode{}, ContractOK: ce.Compatible, TrustTier: tier,
			Publisher: ce.Publisher, EgressHosts: nonNil(ce.OutboundHosts), Abilities: nonNil(ce.Abilities),
		}
		e.Summary, e.Links, e.Scopes = providerDisplay(ce.Summary, ce.Links, ce.Scopes)
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b nodeProviderResource) int { return strings.Compare(a.ID, b.ID) })
	return out
}

// providerDisplay re-sanitizes plugin supplied dialog text on the way out, so a
// stored manifest from an older build can never reach the UI with hidden characters.
func providerDisplay(summary string, links plugin.ProviderLinks, scopes []string) (string, plugin.ProviderLinks, []string) {
	summary = plugin.SanitizeDisplayText(summary)
	if r := []rune(summary); len(r) > providerSummaryMax {
		summary = string(r[:providerSummaryMax])
	}
	out := make([]string, 0, len(scopes))
	for _, s := range scopes {
		if s = plugin.SanitizeDisplayText(s); s != "" {
			out = append(out, s)
		}
	}
	return summary, links, out
}
