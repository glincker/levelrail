package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// fakeStackAPI serves one stack and refuses any delete that is not mode=forget.
func fakeStackAPI(t *testing.T) *httptest.Server {
	t.Helper()
	var mu sync.Mutex
	var stored *wireStack
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.URL.Path == stacksPath && r.Method == http.MethodPost:
			stored = &wireStack{DriftPolicy: "warn"}
			_ = json.NewDecoder(r.Body).Decode(stored)
			w.WriteHeader(http.StatusCreated)
		case stored == nil || r.URL.Path != stackItemPath(stored.Name):
			w.WriteHeader(http.StatusNotFound)
			return
		case r.Method == http.MethodDelete:
			if r.URL.Query().Get("mode") != "forget" {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			stored = nil
			return
		case r.Method == http.MethodPatch:
			_ = json.NewDecoder(r.Body).Decode(stored)
		}
		_ = json.NewEncoder(w).Encode(stored)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func stackConfig(url, policy string) string {
	return fmt.Sprintf(`
provider "%[1]s" {
  url   = %[2]q
  token = "tok"
}

resource "%[1]s_stack" "shop" {
  name         = "shop"
  project      = "shop"
  drift_policy = %[3]q
}
`, TypeName, url, policy)
}

// Needs a terraform binary, so it only runs with TF_ACC set like the other plan tests.
func TestStackResource(t *testing.T) {
	srv := fakeStackAPI(t)
	addr := TypeName + "_stack.shop"
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6Factories,
		Steps: []resource.TestStep{
			{
				Config: stackConfig(srv.URL, "warn"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "id", "shop"),
					resource.TestCheckResourceAttr(addr, "allow_prune", "false"),
				),
			},
			{
				Config: stackConfig(srv.URL, "lock"),
				Check:  resource.TestCheckResourceAttr(addr, "drift_policy", "lock"),
			},
			{
				ResourceName:      addr,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}
