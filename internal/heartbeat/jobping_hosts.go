package heartbeat

import (
	"context"

	"github.com/glincker/levelrail/internal/store"
)

type keyLister interface {
	ListKeys(ctx context.Context, serviceName string) ([]store.SecretKeyInfo, error)
}

// Hosts is Host for many jobs: one key listing, so only configured jobs cost a read.
func (p *JobPinger) Hosts(ctx context.Context, taskIDs []string) map[string]string {
	// ref: 33df3e0ba998
	var configured map[string]bool
	if l, ok := p.secrets.(keyLister); ok {
		if keys, err := l.ListKeys(ctx, jobSecretsService); err == nil {
			configured = make(map[string]bool, len(keys))
			for _, k := range keys {
				configured[k.Key] = true
			}
		}
	}
	out := map[string]string{}
	for _, id := range taskIDs {
		if configured != nil && !configured[jobKey(id, "url")] {
			continue
		}
		if host, ok := p.Host(ctx, id); ok {
			out[id] = host
		}
	}
	return out
}
