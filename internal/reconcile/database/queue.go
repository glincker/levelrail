package database

import (
	"context"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

const (
	rabbitMQContainerPort = 5672
	rabbitMQDataPath      = "/var/lib/rabbitmq"
	// RabbitMQPasswordEnvKey is the secrets key holding a RabbitMQ database's password.
	RabbitMQPasswordEnvKey = "rabbitmq_password" //nolint:gosec // a storage key name, not a credential
	// The data directory is keyed by node name, which would otherwise follow the
	// container's random hostname and lose every queue on a recreate.
	rabbitMQNodeName = "rabbit@localhost"
)

func rabbitMQSpec(spec *docker.ContainerSpec) {
	// ref: ae73938eafdd
	spec.Labels[engineConfigLabelKey] = engineConfigRevision(spec)
}

func (c *Controller) reconcileRabbitMQ(ctx context.Context, desired *store.DesiredDatabase) (reconcile.Result, error) {
	if c.apiKeyCreds == nil || c.apiKeyCreds.Key == "" {
		return credentialsBlockedResult(), nil
	}
	env := map[string]string{
		"RABBITMQ_DEFAULT_USER": c.dbName,
		"RABBITMQ_DEFAULT_PASS": c.apiKeyCreds.Key,
		"RABBITMQ_NODENAME":     rabbitMQNodeName,
	}
	return c.reconcileEngine(ctx, desired, env, nil, rabbitMQDataPath, rabbitMQContainerPort, nil, rabbitMQSpec)
}
