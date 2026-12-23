package ingress

import (
	"context"
	"log/slog"
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

type publishedStore struct{ ServiceStore }

func (publishedStore) GetFixitSetting(context.Context, string) (string, bool, error) {
	return `[{"hostname":"a.example.com","app_id":"web","internal_cert":true},
		{"hostname":"moved.example.com","app_id":"web","internal_cert":true},
		{"hostname":"gone.example.com","app_id":"deleted","internal_cert":true}]`, true, nil
}

func TestPublishedTunnelHostsNeedTheOwningApp(t *testing.T) {
	t.Parallel()
	c := &Controller{store: publishedStore{}, logger: slog.Default()}
	got := c.publishedTunnelHosts(context.Background(), []store.DesiredService{
		{Name: "web", Domains: []string{"A.example.com"}},
		{Name: "other", Domains: []string{"moved.example.com"}},
	})
	if !slices.Equal(got, []string{"a.example.com"}) {
		t.Fatalf("hosts = %v", got)
	}
}
