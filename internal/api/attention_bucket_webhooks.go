package api

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"

	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/store"
)

type failingBucketWebhookLister interface {
	ListFailingBucketWebhooks(ctx context.Context) ([]store.BucketWebhook, error)
}

// bucketWebhookAttentionItems lists webhooks whose newest finished delivery failed,
// for callers who may read the bucket. Only the receiver's host is shown.
func (rt *Router) bucketWebhookAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: 39f9a2317305
	d := rt.storage
	if d == nil || d.Buckets == nil || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	lister, ok := d.Buckets.(failingBucketWebhookLister)
	if !ok {
		return nil
	}
	ctx := r.Context()
	failing, err := lister.ListFailingBucketWebhooks(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list failing bucket webhooks failed", slog.String("error", err.Error()))
		return nil
	}
	if len(failing) == 0 {
		return nil
	}
	buckets, err := d.Buckets.ListStorageBuckets(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list buckets failed", slog.String("error", err.Error()))
		return nil
	}
	names := make(map[string]string, len(buckets))
	for _, b := range buckets {
		names[b.ID] = b.Name
	}
	var items []attention.Item
	for _, w := range failing {
		name, found := names[w.BucketID]
		if !found {
			continue
		}
		apps, err := rt.bucketAppRefs(ctx, d, w.BucketID)
		if err == nil {
			var allowed bool
			if allowed, err = rt.bucketAllowed(r, apps, AbilityRead); err == nil && !allowed {
				continue
			}
		}
		if err != nil {
			rt.logger.Warn("api: attention feed: bucket access failed", slog.String("bucket", name), slog.String("error", err.Error()))
			continue
		}
		host := "the receiver"
		if u, err := url.Parse(w.URL); err == nil && u.Host != "" {
			host = u.Host
		}
		it := feedItem("warning", attention.KindBucketWebhookFailing, name, "The last delivery to "+host+" failed",
			map[string]string{"bucket_id": w.BucketID, "webhook_id": w.ID, "host": host})
		it.ID = attention.KindBucketWebhookFailing + ":" + w.ID
		items = append(items, it)
	}
	return items
}
