package demo

import (
	"os"
	"strings"
	"testing"
)

// Equal ingress addresses make one plain HTTP listener, so the https app links dev-local prints fail.
func TestDevLocalUsesDistinctIngressPorts(t *testing.T) {
	raw, err := os.ReadFile("../../scripts/dev-local.sh")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`APP_INGRESS_HTTP_ADDR="127.0.0.1:$ingress_http_port"`,
		`APP_INGRESS_HTTPS_ADDR="127.0.0.1:$ingress_https_port"`,
	} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("scripts/dev-local.sh lacks %s", want)
		}
	}
}
