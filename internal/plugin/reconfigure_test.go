package plugin

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

func (s *memStore) SwapPluginConfig(_ context.Context, name, digest, oldConfig, newConfig string, hosts []string, updatedAt string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.plugins[name]
	if !ok || r.Digest != digest || r.ConfigJSON != oldConfig || r.State == StateRemoving {
		return false, nil
	}
	r.ConfigJSON, r.OutboundHosts, r.UpdatedAt = newConfig, hosts, updatedAt
	s.plugins[name] = r
	return true, nil
}

func (s *memStore) SwapPlugin(ctx context.Context, old, next Record) (bool, error) {
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.plugins[old.Name]
	if !ok || r.Version != old.Version || r.Digest != old.Digest || r.KeyID != old.KeyID || r.ConfigJSON != old.ConfigJSON || r.State != old.State || r.ApprovedAt != old.ApprovedAt {
		return false, nil
	}
	s.plugins[old.Name] = next
	return true, nil
}

func (s *failUpdateStore) SwapPlugin(ctx context.Context, old, next Record) (bool, error) {
	if s.failNext > 0 {
		s.failNext--
		return false, errBoom
	}
	return s.memStore.SwapPlugin(ctx, old, next)
}

const configTestSchema = `{"type":"object","required":["server_url","sender"],"properties":{"server_url":{"type":"string"},"sender":{"type":"string"},"pin":{"type":"string","writeOnly":true}}}`

func configHarness(t *testing.T, config string) *harness {
	t.Helper()
	h := newHarness(t)
	h.rpc.describe.ConfigSchema = configTestSchema
	ctx := context.Background()
	req := h.request(append(manifestYAML("[read]"), "outbound_hosts_from_config: [server_url]\n"...))
	req.ConfigJSON, req.Approve = config, []string{AbilityRead}
	if _, err := h.m.Install(ctx, req, "admin"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.m.Enable(ctx, "example", "admin"); err != nil {
		t.Fatal(err)
	}
	h.m.Reconcile(ctx)
	return h
}

func (h *harness) record() Record {
	h.t.Helper()
	rec, err := h.m.Get(context.Background(), "example")
	if err != nil {
		h.t.Fatal(err)
	}
	return rec
}

func (h *harness) summary() ConfigSummary {
	h.t.Helper()
	return h.m.ConfigSummaries(context.Background(), []Record{h.record()})["example"]
}

func TestReconfigureNeedsHostConfirmation(t *testing.T) {
	h := configHarness(t, `{}`)
	ctx := context.Background()
	if got := h.summary().NeedsSettings; !slices.Equal(got, []string{"sender", "server_url"}) {
		t.Fatalf("needs settings = %v", got)
	}
	up := ConfigUpdate{Config: json.RawMessage(`{"server_url":"https://chat.example.com","sender":"a"}`)}
	for _, confirm := range [][]string{nil, {"other.example.com"}, {"chat.example.com", "other.example.com"}} {
		up.ConfirmHosts = confirm
		_, err := h.m.Reconfigure(ctx, "example", up, "admin")
		var hosts *HostsNotConfirmedError
		if !errors.As(err, &hosts) || !slices.Equal(hosts.Added, []string{"chat.example.com"}) {
			t.Fatalf("confirm %v: err = %v", confirm, err)
		}
		if got := h.record(); got.ConfigJSON != `{}` || len(got.OutboundHosts) != 0 {
			t.Fatalf("refused change was written: %s %v", got.ConfigJSON, got.OutboundHosts)
		}
	}
	up.ConfirmHosts = []string{"chat.example.com"}
	res, err := h.m.Reconfigure(ctx, "example", up, "admin")
	if err != nil || !res.Restarted || !slices.Equal(h.record().OutboundHosts, up.ConfirmHosts) || len(res.NeedsSettings) != 0 {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
}

func TestReconfigureRestoresAfterFailedStart(t *testing.T) {
	old := `{"sender":"a","server_url":"https://chat.example.com"}`
	h := configHarness(t, old)
	h.dk.startErr = errBoom
	_, err := h.m.Reconfigure(context.Background(), "example", ConfigUpdate{
		Config: json.RawMessage(`{"sender":"b","server_url":"https://new.example.com"}`), ConfirmHosts: []string{"new.example.com"},
	}, "admin")
	var rejected *ConfigRejectedError
	if !errors.As(err, &rejected) || !rejected.Restored {
		t.Fatalf("err = %v", err)
	}
	if got := h.record(); got.ConfigJSON != old || !slices.Equal(got.OutboundHosts, []string{"chat.example.com"}) {
		t.Fatalf("not restored: %s %v", got.ConfigJSON, got.OutboundHosts)
	}
	if !strings.Contains(err.Error(), "start container: boom") {
		t.Fatalf("the start failure is not named: %v", err)
	}
}

func TestReconfigureNeverReturnsSecrets(t *testing.T) {
	h := configHarness(t, `{"sender":"a","pin":"9911","api_token":"tok-1","nested":{"password":"pw-1"}}`)
	ctx := context.Background()
	view, err := h.m.ConfigOf(ctx, "example")
	if err != nil {
		t.Fatal(err)
	}
	listed := h.summary().Config
	for _, leak := range []string{"9911", "tok-1", "pw-1"} {
		if strings.Contains(listed, leak) {
			t.Fatalf("secret listed: %s", listed)
		}
		if strings.Contains(string(view.Config), leak) {
			t.Fatalf("secret returned: %s", view.Config)
		}
	}
	if !slices.Equal(view.SecretSet, []string{"api_token", "nested.password", "pin"}) {
		t.Fatalf("secret_set = %v", view.SecretSet)
	}
	// Saving the listed document back keeps every secret.
	if _, err := h.m.Reconfigure(ctx, "example", ConfigUpdate{Config: json.RawMessage(listed)}, "admin"); err != nil {
		t.Fatal(err)
	}
	if got := h.record().ConfigJSON; strings.Contains(got, SecretMarker) || !strings.Contains(got, "pw-1") {
		t.Fatalf("round trip = %s", got)
	}
	var inv *InvalidError
	_, err = h.m.Reconfigure(ctx, "example", ConfigUpdate{Config: json.RawMessage(`{"client_secret":"` + SecretMarker + `"}`)}, "admin")
	if !errors.As(err, &inv) {
		t.Fatalf("marker without a stored secret = %v", err)
	}
	view, err = h.m.ConfigOf(ctx, "example")
	if err != nil {
		t.Fatal(err)
	}
	// Left out or empty keeps the value, null removes it.
	_, err = h.m.Reconfigure(ctx, "example", ConfigUpdate{Config: json.RawMessage(`{"sender":"b","pin":"","api_token":null,"nested":{}}`), Revision: view.Revision}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if got := h.record().ConfigJSON; got != `{"nested":{"password":"pw-1"},"pin":"9911","sender":"b"}` {
		t.Fatalf("config = %s", got)
	}
	// The revision shown before that save is now stale.
	if _, err := h.m.Reconfigure(ctx, "example", ConfigUpdate{Config: json.RawMessage(`{}`), Revision: view.Revision}, "admin"); !errors.Is(err, ErrConfigStale) {
		t.Fatalf("stale save = %v", err)
	}
}

func TestReconfigureStoppedPluginHasNoSchema(t *testing.T) {
	h := configHarness(t, `{}`)
	ctx := context.Background()
	if _, err := h.m.Disable(ctx, "example", "admin"); err != nil {
		t.Fatal(err)
	}
	view, err := h.m.ConfigOf(ctx, "example")
	if err != nil || view.SchemaAvailable || len(view.NeedsSettings) != 0 {
		t.Fatalf("view = %+v, err = %v", view, err)
	}
	res, err := h.m.Reconfigure(ctx, "example", ConfigUpdate{Config: json.RawMessage(`{"sender":"a"}`)}, "admin")
	if err != nil || res.Restarted || h.record().ConfigJSON != `{"sender":"a"}` {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
}

func TestReconfigureNeverWidensCloudProvider(t *testing.T) {
	h := newHarness(t)
	hosts := []string{"api.fakecloud.example"}
	h.store.plugins["fakecloud"] = Record{Name: "fakecloud", Kind: KindCloudProvider, Manifest: string(cloudManifest("")), OutboundHosts: hosts, ConfigJSON: `{}`, State: StateInstalled}
	res, err := h.m.Reconfigure(context.Background(), "fakecloud", ConfigUpdate{Config: json.RawMessage(`{"endpoint":"https://other.example.com"}`)}, "admin")
	if err != nil || len(res.AddedHosts) != 0 || !slices.Equal(h.store.plugins["fakecloud"].OutboundHosts, hosts) {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
}

func TestParseConfigSchemaHostileInput(t *testing.T) {
	for name, raw := range map[string]string{
		"too large": `{"properties":{}}` + strings.Repeat(" ", maxSchemaBytes),
		"too deep":  strings.Repeat(`{"a":`, maxSchemaDepth+1) + "1" + strings.Repeat("}", maxSchemaDepth+1),
		"not json":  `{`,
		"null":      `null`,
	} {
		if _, ok := parseConfigSchema(raw); ok {
			t.Errorf("%s was accepted", name)
		}
	}
	s, ok := parseConfigSchema(`{"required":[1,"a"],"properties":{"a":7,"b":{"type":["x"],"description":"` + strings.Repeat("d", 2*maxSchemaText) + `"},"c":{"enum":[1,2]}}}`)
	if !ok || len(s.fields) != 3 || s.fields[0].Type != FieldJSON || len(s.fields[1].Description) != maxSchemaText || s.fields[2].Type != FieldJSON {
		t.Fatalf("fields = %+v", s)
	}
}

func TestRestoreMarkersInLists(t *testing.T) {
	s := &configSchema{known: true}
	restore := func(old, next []any) (any, error) {
		o := map[string]any{"hooks": old}
		return restoreMarkers(o, hidden(o, "", "", false, s, &[]string{}), map[string]any{"hooks": next}, "")
	}
	entry := func(name, token string) any { return map[string]any{"name": name, "token": token} }
	old := []any{entry("a", "t1"), entry("b", "t2")}
	got, err := restore(old, []any{entry("a", SecretMarker), entry("b", SecretMarker)})
	if err != nil || hasMarker(got) {
		t.Fatalf("got = %v, err = %v", got, err)
	}
	const link = "https://u:p@one.example.com" //nolint:gosec // G101: a made-up URL
	for name, c := range map[string][2][]any{
		"reordered":        {old, {entry("b", SecretMarker), entry("a", SecretMarker)}},
		"removed":          {old, {entry("b", SecretMarker)}},
		"mixed, reordered": {{link, "plain"}, {"plain", SecretMarker}},
	} {
		if _, err := restore(c[0], c[1]); err == nil || !strings.Contains(err.Error(), "moved, added or removed") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestZeroAndFalseAreRealValues(t *testing.T) {
	for _, v := range []any{json.Number("0"), false, "x", []any{""}} {
		if emptyValue(v) {
			t.Errorf("%v counts as empty", v)
		}
	}
	for _, v := range []any{nil, "", []any{}, map[string]any{}} {
		if !emptyValue(v) {
			t.Errorf("%v does not count as empty", v)
		}
	}
	h := configHarness(t, `{"pin":0}`)
	if _, err := h.m.Reconfigure(context.Background(), "example", ConfigUpdate{Config: json.RawMessage(`{"pin":"` + SecretMarker + `"}`)}, "admin"); err != nil || h.record().ConfigJSON != `{"pin":0}` {
		t.Fatalf("a hidden 0 was lost: %s, %v", h.record().ConfigJSON, err)
	}
}

// Stored settings may only be measured against a verified package of the installed signer.
func TestInspectKeepsStoredSettingsFromOtherPackages(t *testing.T) {
	h := configHarness(t, `{"server_url":"https://stored.example.com","api_token":"tok.example.com"}`)
	ctx := context.Background()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	man := manifestV("2.0.0", testDigest2, "[read]", "[]", "outbound_hosts_from_config: [server_url]\n")
	other := InstallRequest{Manifest: man, KeyID: Fingerprint(pub), Signature: Sign(priv, man, testDigest2)}
	marked := `{"server_url":"` + SecretMarker + `"}`
	unresolved := func(when string) {
		t.Helper()
		for _, config := range []string{"", marked} {
			req := other
			req.ConfigJSON = config
			if err := h.m.RestoreMarkers(ctx, &req); err != nil {
				t.Fatal(err)
			}
			pv, err := h.m.Inspect(ctx, req)
			if err != nil || len(pv.ConfigHosts) != 0 || len(pv.AddedHosts) != 0 {
				t.Fatalf("%s, config %q: preview = %+v, err = %v", when, config, pv, err)
			}
		}
	}
	unresolved("untrusted key")
	h.store.keys = append(h.store.keys, TrustedKey{KeyID: Fingerprint(pub), Name: "other", PublicKey: b64(pub)})
	unresolved("another trusted key")
	other.ConfigJSON = marked
	var inv *InvalidError
	if _, err := h.m.Upgrade(ctx, other, "admin"); !errors.As(err, &inv) {
		t.Fatalf("upgrade with an unresolved marker = %v", err)
	}

	same := h.requestV2(man)
	same.ConfigJSON = marked
	if err := h.m.RestoreMarkers(ctx, &same); err != nil {
		t.Fatal(err)
	}
	if pv, err := h.m.Inspect(ctx, same); err != nil || !slices.Equal(pv.ConfigHosts, []string{"stored.example.com"}) {
		t.Fatalf("same signer: preview = %+v, err = %v", pv, err)
	}
	secret := h.requestV2(manifestV("2.0.0", testDigest2, "[read]", "[]", "outbound_hosts_from_config: [api_token]\n"))
	if pv, err := h.m.Inspect(ctx, secret); !errors.As(err, &inv) || strings.Contains(err.Error(), "tok.example.com") {
		t.Fatalf("host from a secret: preview = %+v, err = %v", pv, err)
	}
	if _, err := h.m.Upgrade(ctx, secret, "admin"); !errors.As(err, &inv) {
		t.Fatalf("upgrade with a host from a secret = %v", err)
	}
}

func TestSchemaThatIsNotFollowedHidesEverything(t *testing.T) {
	marked := `{"properties":{"room":{"writeOnly":true}}}`
	for _, raw := range []string{
		`{"$ref":"#/$defs/c","$defs":{"c":` + marked + `}}`,
		`{"allOf":[` + marked + `]}`, `{"anyOf":[` + marked + `]}`, `{"oneOf":[` + marked + `]}`,
		`{"additionalProperties":{"writeOnly":true}}`, `{"patternProperties":{"^r":{"writeOnly":true}}}`,
		`{"if":{},"then":` + marked + `}`, `{"properties":{"room":{"prefixItems":[{"writeOnly":true}]}}}`,
		`{"properties":{"room":{"items":[{"writeOnly":true}]}}}`, `{"properties":{"room":{"x-sensitive":true}}}`, `{"writeOnly":true}`,
	} {
		s, ok := parseConfigSchema(raw)
		if !ok || s.known {
			t.Errorf("%s: ok = %v, schema = %+v", raw, ok, s)
			continue
		}
		if got := hidden(map[string]any{"room": "blue"}, "", "", false, s, &[]string{}); !hasMarker(got) {
			t.Errorf("%s: shown as %v", raw, got)
		}
	}
	s, ok := parseConfigSchema(`{"type":"object","additionalProperties":false,"properties":{"room":{"type":"string"},"list":{"items":{"properties":{"pin":{"writeOnly":true}}}}}}`)
	if !ok || !s.known || !s.secrets["list"] || s.secrets["room"] {
		t.Fatalf("plain schema = %+v", s)
	}
}

func TestSecretsAreFoundByNameAndValue(t *testing.T) {
	ctx := context.Background()
	h := configHarness(t, `{"sender":"a","pwd":"s1","dbPass":"s2","auth":"s3","dsn":"s4","target":"https://u:s5@h.example.com","links":["https://h.example.com/?token=s6"]}`)
	got := h.summary().Config
	for _, leak := range []string{"s1", "s2", "s3", "s4", "s5", "s6"} {
		if strings.Contains(got, leak) {
			t.Errorf("%s is shown in %s", leak, got)
		}
	}
	if !strings.Contains(got, `"sender":"a"`) {
		t.Errorf("a plain value is hidden: %s", got)
	}
	// Leaving them all out keeps them.
	if _, err := h.m.Reconfigure(ctx, "example", ConfigUpdate{Config: json.RawMessage(`{"sender":"b"}`)}, "admin"); err != nil {
		t.Fatal(err)
	}
	for _, kept := range []string{"s1", "s2", "s3", "s4", "s5", "s6"} {
		if !strings.Contains(h.record().ConfigJSON, kept) {
			t.Errorf("%s was dropped: %s", kept, h.record().ConfigJSON)
		}
	}
}

func TestAbsentSchemaHidesEverything(t *testing.T) {
	h := configHarness(t, `{"room":"blue"}`)
	h.rpc.describe.ConfigSchema = ""
	schemaCache.forget(h.m, "example")
	view, err := h.m.ConfigOf(context.Background(), "example")
	if err != nil || view.SchemaAvailable || !view.ValuesHidden || strings.Contains(string(view.Config), "blue") {
		t.Fatalf("view = %+v, err = %v", view, err)
	}
}

func TestFailedSchemaReadIsNotRepeatedAtOnce(t *testing.T) {
	h := configHarness(t, `{}`)
	schemaCache.forget(h.m, "example") // the start may already have learned it
	h.rpc.describeErr = errBoom
	h.summary()
	h.rpc.describeErr = nil
	if got := h.summary().NeedsSettings; len(got) != 0 {
		t.Fatalf("the plugin was asked again at once: %v", got)
	}
	h.advance(h.m.cfg.ReconcileInterval)
	if got := h.summary().NeedsSettings; len(got) != 2 {
		t.Fatalf("the plugin was not asked again later: %v", got)
	}
}

// racingStore runs meanwhile between the read and the write of the next change.
type racingStore struct {
	*memStore
	meanwhile func()
}

func (s *racingStore) SwapPlugin(ctx context.Context, old, next Record) (bool, error) {
	if f := s.meanwhile; f != nil {
		s.meanwhile = nil
		f()
	}
	return s.memStore.SwapPlugin(ctx, old, next)
}

func TestLifecycleChangesKeepAConcurrentSave(t *testing.T) {
	ctx := context.Background()
	for name, change := range map[string]func(h *harness) error{
		"approve": func(h *harness) error {
			_, err := h.m.Approve(ctx, "example", []string{AbilityRead}, "admin")
			return err
		},
		"enable":  func(h *harness) error { _, err := h.m.Enable(ctx, "example", "admin"); return err },
		"disable": func(h *harness) error { _, err := h.m.Disable(ctx, "example", "admin"); return err },
		"upgrade": func(h *harness) error {
			_, err := h.m.Upgrade(ctx, h.requestV2(manifestV("2.0.0", testDigest2, "[read]", "[]", "")), "admin")
			if !errors.Is(err, ErrPluginChanged) {
				return errors.Join(errors.New("want ErrPluginChanged"), err)
			}
			return nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := configHarness(t, `{"sender":"a"}`)
			h.m.store = &racingStore{memStore: h.store, meanwhile: func() {
				rec := h.store.plugins["example"]
				rec.ConfigJSON = `{"sender":"b"}`
				h.store.plugins["example"] = rec
			}}
			if err := change(h); err != nil {
				t.Fatal(err)
			}
			if got := h.record().ConfigJSON; got != `{"sender":"b"}` {
				t.Fatalf("the save was undone: %s", got)
			}
		})
	}
}

func TestRevisionIsKeyed(t *testing.T) {
	rec := Record{Digest: testDigest, ConfigJSON: `{"pin":"1"}`}
	got := configRevision(rec)
	if got != configRevision(rec) {
		t.Fatal("the revision is not stable")
	}
	key := revisionKey
	t.Cleanup(func() { revisionKey = key })
	if revisionKey = newRevisionKey(); got == configRevision(rec) {
		t.Fatal("the revision can be computed without the key")
	}
}

func TestReconfigureTakesBackAnUnauditedSave(t *testing.T) {
	h := configHarness(t, `{"sender":"a"}`)
	h.audit.fail = errBoom
	_, err := h.m.Reconfigure(context.Background(), "example", ConfigUpdate{Config: json.RawMessage(`{"sender":"b"}`)}, "admin")
	if !errors.Is(err, errBoom) || h.record().ConfigJSON != `{"sender":"a"}` {
		t.Fatalf("config = %s, err = %v", h.record().ConfigJSON, err)
	}
}

func TestStoredNullCountsAsEmpty(t *testing.T) {
	h := configHarness(t, `null`)
	if _, err := h.m.Reconfigure(context.Background(), "example", ConfigUpdate{Config: json.RawMessage(`{"sender":"a"}`)}, "admin"); err != nil {
		t.Fatal(err)
	}
}
