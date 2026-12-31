//go:build !windows

package bindmount

import (
	"slices"
	"testing"
)

func TestSecretFilesDirForbidden(t *testing.T) {
	t.Setenv("APP_SECRET_FILES_DIR", "/srv/app-secrets/")
	for _, p := range []string{"/var/lib/levelrail-secrets", "/srv/app-secrets"} {
		if !slices.Contains(forbiddenPaths(), p) {
			t.Errorf("forbiddenPaths() lacks %s", p)
		}
	}
}

func TestRebrandedSecretRootForbidden(t *testing.T) {
	t.Setenv("APP_BRAND_SHORT_NAME", "Acme")
	t.Setenv("APP_SECRET_FILES_DIR", "")
	for _, p := range []string{"/var/lib/acme-secrets", "/var/lib/acme-secrets/web"} {
		if err := ValidateHostPath(p); err == nil {
			t.Errorf("ValidateHostPath(%q) accepted the secret root", p)
		}
	}
}
