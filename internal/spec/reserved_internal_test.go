package spec

import "testing"

func TestIsInternalSecretOwner(t *testing.T) {
	for _, o := range []string{"_cp/ddns", "_cp/model/chat", "audit/chain-key", "sso/saml-sp", "webpush", "dns-cloudflare", "monitor-abc"} {
		if !IsInternalSecretOwner(o) {
			t.Errorf("%q should be internal", o)
		}
	}
	for _, o := range []string{"blog", "my-app", "wiki-wiki"} {
		if IsInternalSecretOwner(o) {
			t.Errorf("%q is a user app", o)
		}
	}
}
