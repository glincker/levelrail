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

// fakeBackupAPI never returns the credentials, like the real routes.
func fakeBackupAPI(t *testing.T) *httptest.Server {
	t.Helper()
	var mu sync.Mutex
	var stored *wireBackupTarget
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		rest := strings.TrimPrefix(r.URL.Path, backupTargetsPath)
		var in wireBackupTarget
		_ = json.NewDecoder(r.Body).Decode(&in)
		switch {
		case rest == "" && r.Method == http.MethodPost:
			in.ID, in.EncryptDumps = "bt_1", true
			stored = &in
			w.WriteHeader(http.StatusCreated)
		case stored == nil:
			w.WriteHeader(http.StatusNotFound)
			return
		case r.Method == http.MethodDelete:
			stored = nil
			w.WriteHeader(http.StatusNoContent)
			return
		case r.Method == http.MethodPut && rest == "/bt_1":
			stored.Name, stored.Bucket = in.Name, in.Bucket
		}
		_ = json.NewEncoder(w).Encode(stored)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func backupTargetConfig(url, name string) string {
	return fmt.Sprintf(`
provider "%[1]s" {
  url   = %[2]q
  token = "tok"
}

resource "%[1]s_backup_target" "offsite" {
  name              = %[3]q
  provider_kind     = "aws"
  region            = "us-east-1"
  bucket            = "backups"
  access_key_id     = "AKIAEXAMPLE"
  secret_access_key = "not-a-real-secret"
}
`, TypeName, url, name)
}

// Needs a terraform binary, so it only runs with TF_ACC set like the other plan tests.
func TestBackupTargetResource(t *testing.T) {
	srv := fakeBackupAPI(t)
	addr := TypeName + "_backup_target.offsite"
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: protoV6Factories,
		Steps: []resource.TestStep{
			{
				Config: backupTargetConfig(srv.URL, "offsite"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "encrypt_dumps", "true"),
					resource.TestCheckResourceAttr(addr, "endpoint", ""),
				),
			},
			{
				Config: backupTargetConfig(srv.URL, "cold"),
				Check:  resource.TestCheckResourceAttr(addr, "name", "cold"),
			},
			{
				ResourceName:            addr,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"access_key_id", "secret_access_key"},
			},
		},
	})
}
