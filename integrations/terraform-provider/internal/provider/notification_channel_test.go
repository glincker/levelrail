package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// fakeChannelAPI answers with a masked destination, which must never reach state.
func fakeChannelAPI(t *testing.T) *httptest.Server {
	t.Helper()
	var mu sync.Mutex
	chans := map[string]map[string]any{}
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		id := strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, channelsPath), "/")
		switch {
		case id == "" && r.Method == http.MethodGet:
			out := []map[string]any{}
			for _, c := range chans {
				out = append(out, c)
			}
			_ = json.NewEncoder(w).Encode(out)
			return
		case id == "" && r.Method == http.MethodPost:
			n++
			id = fmt.Sprintf("nc_%d", n)
			w.WriteHeader(http.StatusCreated)
		case chans[id] == nil:
			w.WriteHeader(http.StatusNotFound)
			return
		case r.Method == http.MethodDelete:
			delete(chans, id)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		body := map[string]any{}
		_ = json.NewDecoder(r.Body).Decode(&body)
		body["id"], body["notify_url"] = id, "masked"
		delete(body, "interactive_secret")
		chans[id] = body
		_ = json.NewEncoder(w).Encode(body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func channelConfig(url, name string) string {
	return fmt.Sprintf(`
provider "%[1]s" {
  url   = %[2]q
  token = "tok"
}

resource "%[1]s_notification_channel" "ops" {
  name       = %[3]q
  kind       = "slack"
  notify_url = "https://hooks.slack.com/services/T0/B0/x"
}
`, TypeName, url, name)
}

// Needs a terraform binary, so it only runs with TF_ACC set like the other plan tests.
func TestNotificationChannelResource(t *testing.T) {
	srv := fakeChannelAPI(t)
	addr := TypeName + "_notification_channel.ops"
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6Factories,
		Steps: []resource.TestStep{
			{
				Config: channelConfig(srv.URL, "ops"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "enabled", "true"),
					resource.TestCheckResourceAttr(addr, "notify_url", "https://hooks.slack.com/services/T0/B0/x"),
				),
			},
			{
				Config: channelConfig(srv.URL, "oncall"),
				Check:  resource.TestCheckResourceAttr(addr, "name", "oncall"),
			},
			{
				ResourceName:            addr,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"notify_url"},
			},
		},
	})
}
