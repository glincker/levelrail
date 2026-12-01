package store

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/spec"
)

func TestSharedEnvNamespacesNeverReserved(t *testing.T) {
	ids := []string{"vault", "email-settings", "heartbeat", "", "..", "a/b", "dns-server"}
	for _, id := range ids {
		for _, ns := range []string{ProjectEnvSecretsKey(id), EnvironmentEnvSecretsKey(id), OrganizationEnvSecretsKey(id)} {
			if !strings.Contains(ns, "/") || spec.IsReservedName(ns) || spec.ValidateServiceName(ns) == nil {
				t.Errorf("namespace %q for id %q could collide with an app namespace", ns, id)
			}
		}
	}
}
