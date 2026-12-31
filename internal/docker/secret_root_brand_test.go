package docker

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/bindmount"
	"github.com/glincker/levelrail/internal/brand"
)

func TestDefaultSecretRootMatchesBrandAndIsForbidden(t *testing.T) {
	for _, short := range []string{"", "Acme"} {
		t.Run("short="+short, func(t *testing.T) {
			t.Setenv("APP_BRAND_SHORT_NAME", short)
			t.Setenv(EnvSecretFilesDir, "")
			b, err := brand.LoadEmbedded()
			if err != nil {
				t.Fatal(err)
			}
			want := "/var/lib/" + strings.ToLower(b.ShortName) + "-secrets"
			got := brandSecretFilesDir()
			if got != want {
				t.Fatalf("brandSecretFilesDir() = %q, want %q", got, want)
			}
			if err := bindmount.ValidateHostPath(got); err == nil {
				t.Errorf("ValidateHostPath(%q) accepted the secret root", got)
			}
		})
	}
}
