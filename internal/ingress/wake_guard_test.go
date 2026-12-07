package ingress

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestWakeRouteAuthenticatesBeforeWaking(t *testing.T) {
	handle, err := WakeRoute{
		Hosts: []string{"a.example.com"}, Dial: "127.0.0.1:1", App: "web",
		BasicAuth: &BasicAuthAccount{Username: "u", Password: "hash"},
	}.handlers()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(handle)
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	auth, proxy := strings.Index(s, `"authentication"`), strings.Index(s, `"reverse_proxy"`)
	if auth < 0 || proxy < 0 || auth > proxy {
		t.Fatalf("basic auth must run before the wake proxy: %s", s)
	}
}
