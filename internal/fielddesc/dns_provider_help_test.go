package fielddesc

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/dnszones"
)

func TestEveryDNSProviderHasHelp(t *testing.T) {
	want := append([]string{dnszones.ProviderCloudflare, dnszones.ProviderRoute53, dnszones.ProviderGoogleCloud}, dnszones.TokenProviders...)
	if len(DNSProviderHelp) != len(want) {
		t.Fatalf("help has %d entries, providers %d", len(DNSProviderHelp), len(want))
	}
	for _, id := range want {
		h, ok := ProviderHelpFor(id)
		if !ok {
			t.Fatalf("provider %s has no help entry", id)
		}
		if h.Name == "" || len(h.Steps) == 0 || len(h.CredFields) == 0 || !strings.HasPrefix(h.DocURL, "https://") || !strings.HasPrefix(h.KeyPageURL, "https://") || h.Scopes == nil || (h.Status != StatusStable && h.Status != StatusBeta) {
			t.Errorf("%s: incomplete help entry", id)
		}
	}
}
