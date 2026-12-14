package objectstore

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

const (
	// DryRunCap bounds how many would-be deletions a dry run lists.
	DryRunCap = 100
	// lifecyclePage is the listing page size; the batch cap bounds deletes, not listing.
	lifecyclePage = 500
)

// ObjectLister is the part of Client a lifecycle pass needs, so tests can fake it.
type ObjectLister interface {
	List(ctx context.Context, prefix, token string, limit int32) (ListPage, error)
	Delete(ctx context.Context, key string) error
}

// ShouldExpire reports whether an object falls under rule: the rule is enabled, the key starts with
// its prefix (empty means the whole bucket) and the object is at least ExpireAfterDays old.
func ShouldExpire(key string, modified time.Time, rule store.BucketLifecycleRule, now time.Time) bool {
	// ref: 0f18ef01c3b1
	if !rule.Enabled || rule.ExpireAfterDays <= 0 || !strings.HasPrefix(key, rule.Prefix) {
		return false
	}
	return !modified.After(now.AddDate(0, 0, -rule.ExpireAfterDays))
}

// RuleOutcome is the result of one rule in one pass.
type RuleOutcome struct {
	RuleID  string
	Deleted int64
	Bytes   int64
	Err     error
}

// LifecycleMatch is one object a dry run would delete.
type LifecycleMatch struct {
	RuleID       string    `json:"rule_id"`
	Key          string    `json:"key"`
	Size         int64     `json:"size"`
	LastModified time.Time `json:"last_modified"`
}

// walkRule calls visit for each object matching rule until visit returns false or the listing ends.
func walkRule(ctx context.Context, l ObjectLister, rule store.BucketLifecycleRule, now time.Time, visit func(Object) (bool, error)) error {
	token := ""
	for {
		page, err := l.List(ctx, rule.Prefix, token, lifecyclePage)
		if err != nil {
			return err
		}
		for _, o := range page.Objects {
			if !ShouldExpire(o.Key, o.LastModified, rule, now) {
				continue
			}
			more, err := visit(o)
			if err != nil || !more {
				return err
			}
		}
		if page.Next == "" {
			return nil
		}
		token = page.Next
	}
}

// ApplyLifecycle deletes matching objects rule by rule, at most batch per rule; the rest waits for the
// next pass. Only the given lister is touched, so a rule never reaches another bucket.
func ApplyLifecycle(ctx context.Context, l ObjectLister, rules []store.BucketLifecycleRule, now time.Time, batch int) []RuleOutcome {
	var out []RuleOutcome
	for _, rule := range rules {
		if !rule.Enabled {
			continue
		}
		oc := RuleOutcome{RuleID: rule.ID}
		oc.Err = walkRule(ctx, l, rule, now, func(o Object) (bool, error) {
			if err := l.Delete(ctx, o.Key); err != nil {
				return false, err
			}
			oc.Deleted++
			oc.Bytes += o.Size
			return oc.Deleted < int64(batch), nil
		})
		out = append(out, oc)
	}
	return out
}

// PreviewLifecycle lists up to limit objects the rules would delete, without deleting. The bool is true
// when more matches exist than were listed.
func PreviewLifecycle(ctx context.Context, l ObjectLister, rules []store.BucketLifecycleRule, now time.Time, limit int) ([]LifecycleMatch, bool, error) {
	out := []LifecycleMatch{}
	seen := map[string]bool{}
	truncated := false
	for _, rule := range rules {
		if !rule.Enabled {
			continue
		}
		err := walkRule(ctx, l, rule, now, func(o Object) (bool, error) {
			if seen[o.Key] {
				return true, nil
			}
			if len(out) >= limit {
				truncated = true
				return false, nil
			}
			seen[o.Key] = true
			out = append(out, LifecycleMatch{RuleID: rule.ID, Key: o.Key, Size: o.Size, LastModified: o.LastModified.UTC()})
			return true, nil
		})
		if err != nil {
			return out, truncated, err
		}
		if truncated {
			break
		}
	}
	return out, truncated, nil
}

// LifecycleStore is the rule storage the sweeper reads and writes.
type LifecycleStore interface {
	ListBucketLifecycleRules(ctx context.Context, bucketID string) ([]store.BucketLifecycleRule, error)
	RecordBucketLifecycleRun(ctx context.Context, bucketID, ruleID string, deleted int64, runErr string, at time.Time) error
}

// LifecycleLimits are the live tunables of the rule sweep.
type LifecycleLimits struct {
	Interval time.Duration
	Batch    int
}

const (
	defaultLifecycleInterval = time.Hour
	defaultLifecycleBatch    = 500
)

func (s *BucketSweeper) lifecycleLimits(ctx context.Context) LifecycleLimits {
	lim := LifecycleLimits{Interval: defaultLifecycleInterval, Batch: defaultLifecycleBatch}
	if s.Limits != nil {
		if got := s.Limits(ctx); got.Interval > 0 && got.Batch > 0 {
			lim = got
		}
	}
	return lim
}

func (s *BucketSweeper) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// SweepRules runs the bucket's enabled rules once and records each rule's outcome.
func (s *BucketSweeper) SweepRules(ctx context.Context, b store.StorageBucket) ([]RuleOutcome, error) {
	if s.Lifecycle == nil {
		return nil, nil
	}
	rules, err := s.Lifecycle.ListBucketLifecycleRules(ctx, b.ID)
	if err != nil || len(rules) == 0 {
		return nil, err
	}
	client, _, err := s.Resolver.Client(ctx, b.TargetID)
	if err != nil {
		return nil, err
	}
	return s.sweepRulesWith(ctx, b.ID, client, scopeRules(b, rules)), nil
}

// scopeRules roots every rule prefix under the bucket's own key prefix, so a bucket never reaches a
// neighbour that shares its storage destination.
func scopeRules(b store.StorageBucket, rules []store.BucketLifecycleRule) []store.BucketLifecycleRule {
	out := make([]store.BucketLifecycleRule, len(rules))
	for i, r := range rules {
		r.Prefix = b.Prefix + r.Prefix
		out[i] = r
	}
	return out
}

func (s *BucketSweeper) sweepRulesWith(ctx context.Context, bucketID string, l ObjectLister, rules []store.BucketLifecycleRule) []RuleOutcome {
	now := s.now()
	outcomes := ApplyLifecycle(ctx, l, rules, now, s.lifecycleLimits(ctx).Batch)
	for _, oc := range outcomes {
		msg := ""
		if oc.Err != nil {
			msg = oc.Err.Error()
		}
		if err := s.Lifecycle.RecordBucketLifecycleRun(ctx, bucketID, oc.RuleID, oc.Deleted, msg, now); err != nil && s.Logger != nil {
			s.Logger.Warn("storage buckets: record lifecycle run failed", "bucket_id", bucketID, "rule_id", oc.RuleID, "error", err.Error())
		}
	}
	return outcomes
}

// Preview lists what the given rules would delete in b, capped at DryRunCap.
func (s *BucketSweeper) Preview(ctx context.Context, b store.StorageBucket, rules []store.BucketLifecycleRule) ([]LifecycleMatch, bool, error) {
	client, _, err := s.Resolver.Client(ctx, b.TargetID)
	if err != nil {
		return nil, false, fmt.Errorf("objectstore: %w", err)
	}
	matches, truncated, err := PreviewLifecycle(ctx, client, scopeRules(b, rules), s.now(), DryRunCap)
	for i := range matches {
		matches[i].Key = strings.TrimPrefix(matches[i].Key, b.Prefix)
	}
	return matches, truncated, err
}
