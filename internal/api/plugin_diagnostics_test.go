package api

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/plugin"
)

func TestPluginKeyRemovalAndProblemsFeed(t *testing.T) {
	rt, db, admin := pluginRouter(t)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	manifest := pluginManifest("example-notify")
	id := plugin.Fingerprint(pub)
	req := func(cookie *http.Cookie, method, path, body string) (int, string) {
		rec := serveMobile(rt, authedRequest(t, cookie, method, path, body))
		return rec.Code, rec.Body.String()
	}
	js := func(v any) string { b, _ := json.Marshal(v); return string(b) }
	if code, body := req(admin, http.MethodPost, "/api/v1/plugin-keys", js(map[string]string{"name": "pub", "public_key": base64.StdEncoding.EncodeToString(pub)})); code != http.StatusCreated {
		t.Fatalf("add key = %d %s", code, body)
	}
	if code, body := req(admin, http.MethodPost, "/api/v1/plugins", js(map[string]string{"manifest": manifest, "key_id": id, "signature": plugin.Sign(priv, []byte(manifest), pluginTestDigest)})); code != http.StatusCreated {
		t.Fatalf("install = %d %s", code, body)
	}

	if code, body := req(admin, http.MethodGet, "/api/v1/plugin-keys/"+id+"/uses", ""); code != http.StatusOK || !strings.Contains(body, "example-notify") {
		t.Fatalf("uses = %d %s", code, body)
	}
	if code, body := req(admin, http.MethodDelete, "/api/v1/plugin-keys/"+id+"?confirm_uses=stale", ""); code != http.StatusConflict {
		t.Fatalf("stale confirm = %d %s", code, body)
	}
	if code, body := req(admin, http.MethodDelete, "/api/v1/plugin-keys/"+id, ""); code != http.StatusNoContent {
		t.Fatalf("remove = %d %s", code, body)
	}

	if _, body := req(admin, http.MethodGet, "/api/v1/attention/feed", ""); !strings.Contains(body, "plugin_key_untrusted") {
		t.Fatalf("admin feed lacks the plugin item: %s", body)
	}
	items := func(scope *teamScope) int {
		r := authedRequest(t, admin, http.MethodGet, "/api/v1/attention/feed", "")
		return len(rt.pluginAttentionItems(r.WithContext(context.WithValue(r.Context(), teamScopeKey{}, scope)), []string{AbilityRoot}))
	}
	if items(nil) == 0 || items(&teamScope{instance: true}) == 0 {
		t.Fatal("an instance admin must see the plugin item")
	}
	if items(&teamScope{roles: map[string]string{"t1": "admin"}}) != 0 {
		t.Fatal("a team scoped admin sees an instance wide plugin item")
	}
	experimental.Set()
	if items(nil) != 0 {
		t.Fatal("plugin items show while the feature is off")
	}
	experimental.Set(experimental.Plugins)
	reader := storeUserWithAbilitiesForTest(t, db, "reader@example.com", []string{AbilityRead, AbilityWrite})
	if _, body := req(sessionCookieForTest(t, rt, reader.ID), http.MethodGet, "/api/v1/attention/feed", ""); strings.Contains(body, "example-notify") {
		t.Fatalf("a non-admin sees a plugin: %s", body)
	}
}
