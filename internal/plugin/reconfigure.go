package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"
)

// AuditConfigure records a settings change. Its detail names fields, never values.
const AuditConfigure = "plugin.configure"

// The schema comes from third party code, so its size and shape are capped.
const (
	maxSchemaBytes = 16 << 10
	maxSchemaDepth = 8
	maxSchemaItems = 64
	maxSchemaText  = 400
	maxFieldName   = 100
)

// Field types a form can render. FieldJSON means only a JSON editor fits.
const (
	FieldString  = "string"
	FieldNumber  = "number"
	FieldInteger = "integer"
	FieldBoolean = "boolean"
	FieldEnum    = "enum"
	FieldJSON    = "json"
)

// ErrConfigStale means the settings changed since the caller read them.
var ErrConfigStale = errors.New("plugin: the settings changed since they were read, load them again")

// HostsNotConfirmedError refuses a change that opens new outbound hosts.
type HostsNotConfirmedError struct{ Added []string }

func (e *HostsNotConfirmedError) Error() string {
	// ref: c3dde0489b31
	list := strings.Join(e.Added, ",")
	if list == "" {
		return "plugin: the confirmed hosts do not match this change, which adds no hosts"
	}
	return fmt.Sprintf("plugin: this change lets the plugin reach new hosts: %s. Confirm exactly these hosts to save (CLI: --confirm-hosts %s)", list, list)
}

// ConfigRejectedError means the plugin did not start after a save.
type ConfigRejectedError struct {
	Reason   string
	Restored bool
}

func (e *ConfigRejectedError) Error() string {
	after := "The old settings and hosts were restored."
	if !e.Restored {
		after = "The old settings could not be restored because the plugin changed meanwhile, check them now."
	}
	return fmt.Sprintf("plugin: the plugin did not start after the save: %s. This does not have to be caused by the settings. %s", e.Reason, after)
}

// ConfigField is one setting a plugin declares, reduced to what a form needs.
type ConfigField struct {
	Name        string   `json:"name"`
	Type        string   `json:"type"`
	Description string   `json:"description,omitempty"`
	Enum        []string `json:"enum,omitempty"`
	Required    bool     `json:"required"`
	Secret      bool     `json:"secret"`
}

// ConfigView is a plugin's settings with secret values replaced by SecretMarker.
type ConfigView struct {
	Plugin          string          `json:"plugin"`
	Config          json.RawMessage `json:"config"`
	SecretSet       []string        `json:"secret_set"`
	Schema          []ConfigField   `json:"schema"`
	SchemaAvailable bool            `json:"schema_available"`
	NeedsSettings   []string        `json:"needs_settings"`
	// ValuesHidden is true when the schema does not settle which values are secret, so all are hidden.
	ValuesHidden bool `json:"values_hidden"`
	// Revision binds a save to the settings that were shown.
	Revision string `json:"revision"`
}

// ConfigUpdate replaces a plugin's settings. A hidden value left out or empty is kept, null removes it.
type ConfigUpdate struct {
	Config       json.RawMessage
	ConfirmHosts []string
	Revision     string
}

// ConfigResult reports what a save changed.
type ConfigResult struct {
	ConfigView
	Changed      []string `json:"changed"`
	AddedHosts   []string `json:"added_hosts"`
	RemovedHosts []string `json:"removed_hosts"`
	Restarted    bool     `json:"restarted"`
}

type configSwapper interface {
	SwapPluginConfig(ctx context.Context, name, digest, oldConfig, newConfig string, hosts []string, updatedAt string) (bool, error)
}

// SwapPluginConfig writes settings and hosts only if package and settings are unchanged, so it
// never overwrites a concurrent approve, enable, disable, upgrade or remove.
func (s *SQLStore) SwapPluginConfig(ctx context.Context, name, digest, oldConfig, newConfig string, hosts []string, updatedAt string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE plugins SET config_json = ?, outbound_hosts = ?, updated_at = ?
		WHERE name = ? AND digest = ? AND config_json = ? AND state <> ?`,
		newConfig, marshalList(hosts), updatedAt, name, digest, oldConfig, StateRemoving)
	if err != nil {
		return false, fmt.Errorf("plugin: set config %q: %w", name, err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

type configSchema struct {
	fields  []ConfigField
	secrets map[string]bool // dotted paths the schema marks as secret
	known   bool            // the schema settles which fields are secret
	none    bool            // there is no usable schema
}

func parseConfigSchema(raw string) (*configSchema, bool) {
	if raw == "" || len(raw) > maxSchemaBytes || schemaDepth(raw) > maxSchemaDepth {
		return nil, false
	}
	var root map[string]any
	if err := json.Unmarshal([]byte(raw), &root); err != nil || root == nil {
		return nil, false
	}
	out := &configSchema{fields: []ConfigField{}, secrets: map[string]bool{}}
	out.known = collectSecrets(root, "", out.secrets)
	props, _ := root["properties"].(map[string]any)
	required := map[string]bool{}
	if list, ok := root["required"].([]any); ok {
		for _, v := range list {
			if s, ok := v.(string); ok {
				required[s] = true
			}
		}
	}
	names := make([]string, 0, len(props))
	for n := range props {
		if n != "" && len(n) <= maxFieldName {
			names = append(names, n)
		}
	}
	sort.Slice(names, func(i, j int) bool {
		if required[names[i]] != required[names[j]] {
			return required[names[i]]
		}
		return names[i] < names[j]
	})
	if len(names) > maxSchemaItems {
		names = names[:maxSchemaItems]
	}
	for _, n := range names {
		p, _ := props[n].(map[string]any)
		f := ConfigField{Name: n, Type: FieldJSON, Required: required[n], Secret: isSecret(n, n, out.secrets)}
		if d, ok := p["description"].(string); ok {
			f.Description = clipText(d)
		}
		switch t, _ := p["type"].(string); t {
		case FieldString, FieldNumber, FieldInteger, FieldBoolean:
			f.Type = t
		}
		if enum, ok := p["enum"].([]any); ok {
			f.Type, f.Enum = FieldJSON, nil
			values := []string{}
			for _, v := range enum {
				if s, ok := v.(string); ok && len(s) <= maxSchemaText {
					values = append(values, s)
				}
			}
			if len(values) == len(enum) && len(values) > 0 && len(values) <= maxSchemaItems {
				f.Type, f.Enum = FieldEnum, values
			}
		}
		out.fields = append(out.fields, f)
	}
	return out, true
}

func clipText(s string) string {
	if len(s) > maxSchemaText {
		s = s[:maxSchemaText]
	}
	return strings.ToValidUTF8(s, "")
}

// schemaDepth counts bracket nesting before the document is decoded.
func schemaDepth(raw string) int {
	depth, deepest, inString, escaped := 0, 0, false, false
	for _, r := range raw {
		switch {
		case escaped:
			escaped = false
		case inString:
			escaped = r == '\\'
			inString = r != '"'
		case r == '"':
			inString = true
		case r == '{' || r == '[':
			depth++
			deepest = max(deepest, depth)
		case r == '}' || r == ']':
			depth--
		}
	}
	return deepest
}

func decodeConfig(raw []byte) (map[string]any, error) {
	obj := map[string]any{}
	if len(bytes.TrimSpace(raw)) == 0 {
		return obj, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&obj); err != nil || obj == nil || dec.More() {
		return nil, invalid("config must be a JSON object")
	}
	return obj, nil
}

// storedConfig decodes saved settings. An install may have saved null, which means none.
func storedConfig(rec Record) (map[string]any, error) {
	if strings.TrimSpace(rec.ConfigJSON) == "null" {
		return map[string]any{}, nil
	}
	return decodeConfig([]byte(rec.ConfigJSON))
}

// mayReuseConfig: only the signer of the installed package may read its settings. Without a signature
// nobody is known, so only the very same package may.
func mayReuseConfig(rec Record, keyID, digest string) bool {
	return keyID == rec.KeyID && (keyID != "" || digest == rec.Digest)
}

// RestoreMarkers resolves markers in the settings of an install, upgrade or inspect request
// against what is stored for that plugin. They stay in place when the package does not verify or
// has another signer than the installed one: Inspect drops them, Install and Upgrade refuse them.
func (m *Manager) RestoreMarkers(ctx context.Context, req *InstallRequest) error {
	next, err := decodeConfig([]byte(req.ConfigJSON))
	if err != nil || !hasMarker(next) {
		return nil // nothing to resolve; the install path validates the JSON itself
	}
	man, err := ParseManifest(req.Manifest)
	if err != nil {
		return err
	}
	rec, err := m.store.GetPlugin(ctx, man.Name)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, keyID, err := m.verify(ctx, *req, man); err != nil || !mayReuseConfig(rec, keyID, man.Digest()) {
		return nil
	}
	old, err := storedConfig(rec)
	if err != nil {
		return err
	}
	s, _ := m.configSchema(ctx, rec)
	if _, err := restoreMarkers(old, hidden(old, "", "", false, s, &[]string{}), next, ""); err != nil {
		return err
	}
	b, err := json.Marshal(next)
	req.ConfigJSON = string(b)
	return err
}

// refuseSecretHosts refuses a package that newly reads an outbound host from a secret setting.
func (m *Manager) refuseSecretHosts(ctx context.Context, rec Record, man Manifest, configJSON string) error {
	if len(man.OutboundHostsFromConfig) == 0 {
		return nil
	}
	obj, err := storedConfig(Record{ConfigJSON: configJSON})
	if err != nil {
		return err
	}
	before, _ := ParseManifest([]byte(rec.Manifest)) // unreadable means it named no host field
	s, _ := m.configSchema(ctx, rec)
	for _, f := range man.OutboundHostsFromConfig {
		if isSecret(f, f, s.secrets) && !emptyValue(obj[f]) && !slices.Contains(before.OutboundHostsFromConfig, f) {
			return invalid("config field %q is secret and cannot name an outbound host", f)
		}
	}
	return nil
}

func changedFields(old, next map[string]any) []string {
	out := []string{}
	for k, v := range next {
		if was, ok := old[k]; !ok || !reflect.DeepEqual(was, v) {
			out = append(out, k)
		}
	}
	for k := range old {
		if _, ok := next[k]; !ok {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

func missingRequired(s *configSchema, obj map[string]any) []string {
	out := []string{}
	for _, f := range s.fields {
		if f.Required && emptyValue(obj[f.Name]) {
			out = append(out, f.Name)
		}
	}
	return out
}

// ConfigOf returns a plugin's settings and schema.
func (m *Manager) ConfigOf(ctx context.Context, name string) (ConfigView, error) {
	rec, err := m.store.GetPlugin(ctx, name)
	if err != nil {
		return ConfigView{}, err
	}
	return m.configView(ctx, rec)
}

func (m *Manager) configView(ctx context.Context, rec Record) (ConfigView, error) {
	s, available := m.configSchema(ctx, rec)
	obj, err := storedConfig(rec)
	if err != nil {
		return ConfigView{}, err
	}
	v := ConfigView{Plugin: rec.Name, SecretSet: []string{}, Schema: []ConfigField{}, SchemaAvailable: available, NeedsSettings: []string{}, Revision: configRevision(rec), ValuesHidden: !s.settled()}
	if available {
		v.Schema, v.NeedsSettings = s.fields, missingRequired(s, obj)
	}
	if v.Config, err = json.Marshal(hidden(obj, "", "", false, s, &v.SecretSet)); err != nil {
		return ConfigView{}, err
	}
	sort.Strings(v.SecretSet)
	return v, nil
}

// Reconfigure saves new settings and restarts an enabled plugin, restoring the old
// settings and hosts if it does not start.
func (m *Manager) Reconfigure(ctx context.Context, name string, up ConfigUpdate, actor string) (ConfigResult, error) {
	swapper, ok := m.store.(configSwapper)
	if !ok {
		return ConfigResult{}, errors.New("plugin: this store cannot change settings")
	}
	if _, err := m.store.GetPlugin(ctx, name); err != nil {
		return ConfigResult{}, err
	}
	defer m.configSaves.lock(name)()

	rec, err := m.store.GetPlugin(ctx, name)
	if err != nil {
		return ConfigResult{}, err
	}
	if rec.State == StateRemoving {
		return ConfigResult{}, ErrState
	}
	if up.Revision != "" && up.Revision != configRevision(rec) {
		return ConfigResult{}, ErrConfigStale
	}
	s, _ := m.configSchema(ctx, rec)
	old, err := storedConfig(rec)
	if err != nil {
		return ConfigResult{}, err
	}
	if len(bytes.TrimSpace(up.Config)) == 0 {
		return ConfigResult{}, invalid("config is required, send a JSON object")
	}
	next, err := decodeConfig(up.Config)
	if err != nil {
		return ConfigResult{}, err
	}
	keepSecrets(old, next, "", false, s)
	if _, err := restoreMarkers(old, hidden(old, "", "", false, s, &[]string{}), next, ""); err != nil {
		return ConfigResult{}, err
	}
	encoded, err := json.Marshal(next)
	if err != nil {
		return ConfigResult{}, err
	}
	raw, err := m.checkConfig(string(encoded))
	if err != nil {
		return ConfigResult{}, err
	}
	man, err := ParseManifest([]byte(rec.Manifest))
	if err != nil {
		return ConfigResult{}, err
	}
	hosts, err := EffectiveOutboundHosts(man, raw)
	if err != nil {
		return ConfigResult{}, err
	}
	added, removed := diff(rec.OutboundHosts, hosts)
	confirmed := slices.Clone(up.ConfirmHosts)
	sort.Strings(confirmed)
	if !slices.Equal(dedupe(confirmed), added) {
		return ConfigResult{}, &HostsNotConfirmedError{Added: added}
	}
	res := ConfigResult{Changed: changedFields(old, next), AddedHosts: added, RemovedHosts: removed}
	if len(res.Changed) == 0 && len(added) == 0 && len(removed) == 0 {
		res.ConfigView, err = m.configView(ctx, rec)
		return res, err
	}

	// A dropped request must not leave a half applied change behind.
	ctx = context.WithoutCancel(ctx)
	swapped, err := swapper.SwapPluginConfig(ctx, name, rec.Digest, rec.ConfigJSON, raw, hosts, stamp(m.now()))
	if err != nil {
		return ConfigResult{}, err
	}
	if !swapped {
		return ConfigResult{}, ErrConfigStale
	}
	detail := map[string]string{"fields": clipText(strings.Join(res.Changed, ",")), "added_hosts": strings.Join(added, ",")}
	if err := m.audit.Record(ctx, AuditEvent{Action: AuditConfigure, Actor: actor, Plugin: name, Detail: detail}); err != nil {
		if !m.swapBack(ctx, swapper, rec, raw) {
			return ConfigResult{}, fmt.Errorf("plugin: the new settings of %q are saved but could not be audited or taken back: %w", name, err)
		}
		return ConfigResult{}, err
	}
	if rec.State == StateEnabled {
		if err := m.restartWith(ctx, rec, raw, swapper, actor); err != nil {
			return ConfigResult{}, err
		}
		res.Restarted = true
	}
	fresh, err := m.store.GetPlugin(ctx, name)
	if err != nil {
		return ConfigResult{}, err
	}
	res.ConfigView, err = m.configView(ctx, fresh)
	return res, err
}

// swapBack restores the settings and hosts of old, unless they were changed again since raw was saved.
func (m *Manager) swapBack(ctx context.Context, swapper configSwapper, old Record, raw string) bool {
	restored, err := swapper.SwapPluginConfig(ctx, old.Name, old.Digest, raw, old.ConfigJSON, old.OutboundHosts, stamp(m.now()))
	if err != nil {
		m.log.Error("plugin config restore failed", "plugin", old.Name, "error", err)
	}
	return restored
}

func (m *Manager) restartWith(ctx context.Context, old Record, raw string, swapper configSwapper, actor string) error {
	fresh, err := m.Restart(ctx, old.Name, actor)
	if errors.Is(err, ErrState) {
		return nil // disabled meanwhile: the settings are saved and apply on enable
	}
	running := m.Running(old.Name)
	if err == nil && running && fresh.LastError == "" {
		return nil
	}
	restored := m.swapBack(ctx, swapper, old, raw)
	if restored {
		if _, rerr := m.Restart(ctx, old.Name, actor); rerr != nil {
			m.log.Warn("plugin restart after config restore failed", "plugin", old.Name, "error", rerr)
		}
		if aerr := m.audit.Record(ctx, AuditEvent{Action: AuditConfigure, Actor: actor, Plugin: old.Name, Detail: map[string]string{"restored": "true"}}); aerr != nil {
			m.log.Warn("plugin config restore was not audited", "plugin", old.Name, "error", aerr)
		}
	}
	if err != nil && running {
		return err // it started, but the restart could not be recorded
	}
	reason := fresh.LastError
	if reason == "" && err != nil {
		reason = err.Error()
	}
	if reason == "" {
		reason = "it is not running"
	}
	return &ConfigRejectedError{Reason: reason, Restored: restored}
}
