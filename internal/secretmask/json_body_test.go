package secretmask_test

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/secretmask"
)

func TestJSONCredentialRegistersOnlySecretStrings(t *testing.T) {
	doc := `{"type": "service_account", "project_id": "public-project-name", "token_uri": "https://oauth2.example.com/token",` +
		` "private_key": "-----BEGIN PRIVATE KEY-----\nbodylineaaaa0001\nbodylinebbbb0002\n-----END PRIVATE KEY-----\n",` +
		` "nested": {"blob": "-----BEGIN RSA PRIVATE KEY-----\nbodylinecccc0003\n-----END RSA PRIVATE KEY-----"},` +
		` "client_secret": "json-client-value"}`
	for name, value := range map[string]string{"one line": doc, "indented": strings.ReplaceAll(doc, ", ", ",\n  ")} {
		r := secretmask.New()
		r.Add(value)
		for _, secret := range []string{"bodylineaaaa0001", "bodylinebbbb0002", "bodylinecccc0003", "json-client-value"} {
			if got := r.Mask("log: " + secret); strings.Contains(got, secret) {
				t.Errorf("%s: %s not masked: %q", name, secret, got)
			}
		}
		for _, plain := range []string{"service_account", "public-project-name", "https://oauth2.example.com/token", `"type": "service_account",`} {
			if got := r.Mask(plain); got != plain {
				t.Errorf("%s: %q was masked: %q", name, plain, got)
			}
		}
	}
}
