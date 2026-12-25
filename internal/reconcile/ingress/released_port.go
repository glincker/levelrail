package ingress

import (
	"context"
	"log/slog"

	"github.com/glincker/levelrail/internal/store"
)

// releasedPortStore is the part of *store.DB that knows which port a live release really listens on.
type releasedPortStore interface {
	ReleasedPorts(ctx context.Context) ([]store.ReleasedRecord, error)
}

// useReleasedPorts routes to the port the running release listens on while a saved port change still waits. Without
// it a changed port would take the domain down before anyone released it. A copy that no longer belongs to the
// app's release, or that a container created from the saved settings retired, says nothing.
func (c *Controller) useReleasedPorts(ctx context.Context, services []store.DesiredService) {
	// ref: 3af7a463ad65
	st, ok := c.store.(releasedPortStore)
	if !ok {
		return
	}
	copies, err := st.ReleasedPorts(ctx)
	if err != nil {
		c.logger.WarnContext(ctx, "ingress: reading released ports failed, using the saved ones", slog.String("error", err.Error()))
		return
	}
	for i := range services {
		for _, rec := range copies {
			if rec.Matches(services[i]) {
				services[i].Port = rec.Port
			}
		}
	}
}
