package api

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/plugin"
)

func TestPluginSecretsSurviveListThenSave(t *testing.T) {
	rt, db, admin := pluginRouter(t)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	js := func(v any) string { b, _ := json.Marshal(v); return string(b) }
	const secret, nested = "tok-live-1", "pw-live-2"
	req := func(method, path, body string) (int, string) {
		rec := serveMobile(rt, authedRequest(t, admin, method, path, body))
		out := rec.Body.String()
		if strings.Contains(out, secret) || strings.Contains(out, nested) {
			t.Fatalf("%s %s returned a secret: %s", method, path, out)
		}
		return rec.Code, out
	}
	pkg := func(version, config string) string {
		manifest := strings.Replace(pluginManifest("example-notify"), "1.0.0", version, 1)
		return js(map[string]string{"manifest": manifest, "key_id": plugin.Fingerprint(pub), "signature": plugin.Sign(priv, []byte(manifest), pluginTestDigest), "config_json": config})
	}
	listed := func() string {
		_, body := req(http.MethodGet, "/api/v1/plugins/example-notify", "")
		var p struct {
			ConfigJSON string `json:"config_json"`
		}
		if err := json.Unmarshal([]byte(body), &p); err != nil {
			t.Fatal(err)
		}
		return p.ConfigJSON
	}
	stored := func() string {
		rec, err := plugin.NewSQLStore(db).GetPlugin(t.Context(), "example-notify")
		if err != nil {
			t.Fatal(err)
		}
		return rec.ConfigJSON
	}
	want := `{"api_token":"` + secret + `","nested":{"password":"` + nested + `"}}`

	if code, body := req(http.MethodPost, "/api/v1/plugin-keys", js(map[string]string{"name": "example", "public_key": base64.StdEncoding.EncodeToString(pub)})); code != http.StatusCreated {
		t.Fatalf("trust = %d %s", code, body)
	}
	if code, body := req(http.MethodPost, "/api/v1/plugins", pkg("1.0.0", `{"api_token":"`+plugin.SecretMarker+`"}`)); code != http.StatusBadRequest {
		t.Fatalf("marker with nothing stored = %d %s", code, body)
	}
	if code, body := req(http.MethodPost, "/api/v1/plugins", pkg("1.0.0", want)); code != http.StatusCreated {
		t.Fatalf("install = %d %s", code, body)
	}
	req(http.MethodGet, "/api/v1/plugins", "")
	if code, body := req(http.MethodPost, "/api/v1/plugins/example-notify/upgrade", pkg("1.1.0", listed())); code != http.StatusOK || stored() != want {
		t.Fatalf("upgrade = %d %s, stored %s", code, body, stored())
	}
	if code, body := req(http.MethodPut, "/api/v1/plugin-config/example-notify", `{"config":`+listed()+`}`); code != http.StatusOK || stored() != want {
		t.Fatalf("save = %d %s, stored %s", code, body, stored())
	}
	if code, body := req(http.MethodPut, "/api/v1/plugin-config/example-notify", `{"config":{"api_token":null}}`); code != http.StatusOK || stored() != `{"nested":{"password":"`+nested+`"}}` {
		t.Fatalf("clear = %d %s, stored %s", code, body, stored())
	}
}
