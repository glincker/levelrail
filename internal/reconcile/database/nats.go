package database

import (
	"context"
	"strings"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

const (
	natsContainerPort = 4222
	natsDataPath      = "/data"
	// NATSPasswordEnvKey is the secrets key holding a NATS database's password.
	NATSPasswordEnvKey = "nats_password" //nolint:gosec // a storage key name, not a credential
	// NATSRestoreDir is where a restore unpacks; the next boot swaps it in.
	NATSRestoreDir = natsDataPath + "/restore.staging"
)

const natsTLSBlock = `tls {
  cert_file: "` + ServerCertPath + `"
  key_file: "` + serverKeyPath + `"
}
`

// natsStartScript writes the config at boot so the password never reaches the
// command line, and refuses to start without one: auth is never optional.
func natsStartScript(tls bool) string {
	// ref: 974e219aa51f
	var b strings.Builder
	b.WriteString(`set -eu
[ -n "${NATS_PASSWORD:-}" ] || { echo "no password, refusing to start" >&2; exit 1; }
if [ -f ` + NATSRestoreDir + `/.complete ]; then
  rm -rf ` + natsDataPath + `/jetstream
  mv ` + NATSRestoreDir + `/jetstream ` + natsDataPath + `/jetstream
  rm -rf ` + NATSRestoreDir + `
fi
umask 077
cat > /tmp/nats.conf <<CONF
port: 4222
http: "127.0.0.1:8222"
authorization { user: "$NATS_USER", password: "$NATS_PASSWORD" }
jetstream { store_dir: "` + natsDataPath + `" }
CONF
`)
	if tls {
		b.WriteString("cat >> /tmp/nats.conf <<'CONF'\n" + natsTLSBlock + "CONF\n")
	}
	b.WriteString("exec nats-server -c /tmp/nats.conf\n")
	return b.String()
}

func natsSpec(spec *docker.ContainerSpec) {
	spec.Labels[engineConfigLabelKey] = engineConfigRevision(spec)
}

func (c *Controller) reconcileNATS(ctx context.Context, desired *store.DesiredDatabase) (reconcile.Result, error) {
	if c.apiKeyCreds == nil || c.apiKeyCreds.Key == "" {
		return credentialsBlockedResult(), nil
	}
	env := map[string]string{"NATS_USER": c.dbName, "NATS_PASSWORD": c.apiKeyCreds.Key}
	command := []string{"sh", "-c", natsStartScript(c.tls != nil)}
	return c.reconcileEngine(ctx, desired, env, command, natsDataPath, natsContainerPort, c.tls, natsSpec)
}
