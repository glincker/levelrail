package api

import (
	"log/slog"
	"net/http"

	"github.com/glincker/levelrail/internal/attention"
)

// bucketExpiryAttentionItems names each bucket with an enabled expiry rule whose
// last run failed, for callers who may read the bucket.
func (rt *Router) bucketExpiryAttentionItems(r *http.Request, abilities []string) []attention.Item {
	// ref: 3c7bc9143d3a
	d := rt.storage
	if d == nil || d.Buckets == nil || !hasAbility(abilities, AbilityRead) {
		return nil
	}
	lifecycle, ok := d.Buckets.(BucketLifecycleStore)
	if !ok {
		return nil
	}
	ctx := r.Context()
	buckets, err := d.Buckets.ListStorageBuckets(ctx)
	if err != nil {
		rt.logger.Warn("api: attention feed: list buckets failed", slog.String("error", err.Error()))
		return nil
	}
	var items []attention.Item
	for _, b := range buckets {
		rules, err := lifecycle.ListBucketLifecycleRules(ctx, b.ID)
		if err != nil {
			rt.logger.Warn("api: attention feed: list expiry rules failed", slog.String("bucket", b.Name), slog.String("error", err.Error()))
			continue
		}
		lastError := ""
		for _, rule := range rules {
			if rule.Enabled && rule.LastError != "" {
				lastError = rule.LastError
				break
			}
		}
		if lastError == "" {
			continue
		}
		apps, err := rt.bucketAppRefs(ctx, d, b.ID)
		if err == nil {
			var allowed bool
			if allowed, err = rt.bucketAllowed(r, apps, AbilityRead); err == nil && !allowed {
				continue
			}
		}
		if err != nil {
			rt.logger.Warn("api: attention feed: bucket access failed", slog.String("bucket", b.Name), slog.String("error", err.Error()))
			continue
		}
		it := feedItem(attention.Warning, attention.KindBucketExpiryFailing, b.Name,
			"The last run failed: "+safeNoticeError(lastError), map[string]string{"bucket_id": b.ID})
		it.ID = attention.KindBucketExpiryFailing + ":" + b.ID
		items = append(items, it)
	}
	return items
}
