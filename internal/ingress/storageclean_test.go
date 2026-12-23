package ingress

import (
	"encoding/json"
	"testing"

	"github.com/caddyserver/caddy/v2/modules/caddytls"
)

func TestWithoutStorageClean(t *testing.T) {
	cases := map[string]string{
		"implicit tls app": `{"apps":{"http":{}}}`,
		"explicit tls app": `{"apps":{"http":{},"tls":{"automation":{}}}}`,
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			out, err := withoutStorageClean([]byte(in))
			if err != nil {
				t.Fatal(err)
			}
			var got struct {
				Apps struct {
					TLS caddytls.TLS `json:"tls"`
				} `json:"apps"`
			}
			if err := json.Unmarshal(out, &got); err != nil {
				t.Fatal(err)
			}
			if !got.Apps.TLS.DisableStorageClean {
				t.Fatalf("storage cleaning left on: %s", out)
			}
		})
	}
}
