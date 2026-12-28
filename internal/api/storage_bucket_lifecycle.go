package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/objectstore"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	maxLifecyclePrefixLen = 1024
	lifecycleBodyLimit    = 1 << 18
)

var lifecycleRuleID = lazyre.New(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// BucketLifecycleStore is the rule storage; the bucket store implements it and handlers reach it by assertion.
type BucketLifecycleStore interface {
	ListBucketLifecycleRules(ctx context.Context, bucketID string) ([]store.BucketLifecycleRule, error)
	ReplaceBucketLifecycleRules(ctx context.Context, bucketID string, rules []store.BucketLifecycleRule) error
}

// BucketLifecyclePreviewer lists what rules would delete; the bucket sweeper implements it.
type BucketLifecyclePreviewer interface {
	Preview(ctx context.Context, b store.StorageBucket, rules []store.BucketLifecycleRule) ([]objectstore.LifecycleMatch, bool, error)
}

type bucketLifecycleRuleResource struct {
	ID              string     `json:"id"`
	Prefix          string     `json:"prefix"`
	ExpireAfterDays int        `json:"expire_after_days"`
	Enabled         bool       `json:"enabled"`
	LastDeleted     int64      `json:"last_deleted"`
	LastError       string     `json:"last_error,omitempty"`
	LastRanAt       *time.Time `json:"last_ran_at,omitempty"`
}

type bucketLifecycleResource struct {
	Rules    []bucketLifecycleRuleResource `json:"rules"`
	MaxRules int                           `json:"max_rules"`
}

type bucketLifecycleRequest struct {
	Rules []bucketLifecycleRuleRequest `json:"rules"`
}

type bucketLifecycleRuleRequest struct {
	ID              string `json:"id"`
	Prefix          string `json:"prefix"`
	ExpireAfterDays int    `json:"expire_after_days"`
	Enabled         bool   `json:"enabled"`
}

type bucketLifecycleDryRunResource struct {
	Matches   []objectstore.LifecycleMatch `json:"matches"`
	Truncated bool                         `json:"truncated"`
	Cap       int                          `json:"cap"`
}

// BucketLifecycleLimits reads the live sweep tunables; the sweeper calls it on every pass.
func (rt *Router) BucketLifecycleLimits(ctx context.Context) objectstore.LifecycleLimits {
	// ref: d423e5737e18
	get := func(key string, def int) int {
		if rt.runtimeSettings == nil {
			return def
		}
		return rt.runtimeSettings.Limit(ctx, key)
	}
	return objectstore.LifecycleLimits{
		Interval: time.Duration(get(runtimesettings.KeyBucketLifecycleInterval, runtimesettings.BucketLifecycleIntervalDef)) * time.Minute,
		Batch:    get(runtimesettings.KeyBucketLifecycleBatch, runtimesettings.BucketLifecycleBatchDef),
	}
}

func (rt *Router) bucketLifecycleMaxRules(ctx context.Context) int {
	if rt.runtimeSettings == nil {
		return runtimesettings.BucketLifecycleMaxRulesDef
	}
	return rt.runtimeSettings.Limit(ctx, runtimesettings.KeyBucketLifecycleMaxRules)
}

func (rt *Router) bucketLifecycleStore(w http.ResponseWriter, d *StorageDeps) (BucketLifecycleStore, bool) {
	st, ok := any(d.Buckets).(BucketLifecycleStore)
	if !ok {
		writeError(w, http.StatusNotImplemented, "bucket lifecycle rules are not available on this control plane")
	}
	return st, ok
}

func toBucketLifecycleResource(rules []store.BucketLifecycleRule, maxRules int) bucketLifecycleResource {
	out := bucketLifecycleResource{Rules: make([]bucketLifecycleRuleResource, 0, len(rules)), MaxRules: maxRules}
	for _, r := range rules {
		var ran *time.Time
		if r.LastRanAt != nil {
			t := r.LastRanAt.UTC()
			ran = &t
		}
		out.Rules = append(out.Rules, bucketLifecycleRuleResource{ID: r.ID, Prefix: r.Prefix, ExpireAfterDays: r.ExpireAfterDays,
			Enabled: r.Enabled, LastDeleted: r.LastDeleted, LastError: r.LastError, LastRanAt: ran})
	}
	return out
}

// validateLifecycleRules checks the list and fills in missing ids; it returns a message for a 400.
func validateLifecycleRules(in []bucketLifecycleRuleRequest, maxRules int) ([]store.BucketLifecycleRule, string) {
	if len(in) > maxRules {
		return nil, fmt.Sprintf("a bucket may have at most %d lifecycle rules", maxRules)
	}
	out := make([]store.BucketLifecycleRule, 0, len(in))
	seen := map[string]bool{}
	for i, r := range in {
		if r.ExpireAfterDays < 1 || r.ExpireAfterDays > maxBucketLifecycleDays {
			return nil, fmt.Sprintf("rule %d: expire_after_days must be between 1 and %d", i+1, maxBucketLifecycleDays)
		}
		if len(r.Prefix) > maxLifecyclePrefixLen || strings.ContainsRune(r.Prefix, 0) {
			return nil, fmt.Sprintf("rule %d: prefix must be at most %d characters and contain no NUL", i+1, maxLifecyclePrefixLen)
		}
		id := r.ID
		if id == "" {
			var err error
			if id, err = newLifecycleRuleID(); err != nil {
				return nil, "could not generate a rule id"
			}
		}
		if !lifecycleRuleID.MatchString(id) {
			return nil, fmt.Sprintf("rule %d: id must be lowercase letters, digits, - or _ and at most 64 characters", i+1)
		}
		if seen[id] {
			return nil, fmt.Sprintf("rule %d: duplicate id %q", i+1, id)
		}
		seen[id] = true
		out = append(out, store.BucketLifecycleRule{ID: id, Prefix: r.Prefix, ExpireAfterDays: r.ExpireAfterDays, Enabled: r.Enabled})
	}
	return out, ""
}

func newLifecycleRuleID() (string, error) {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "lcr-" + hex.EncodeToString(b), nil
}

// handleGetBucketLifecycle returns a bucket's lifecycle rules with the last run of each.
func (rt *Router) handleGetBucketLifecycle(w http.ResponseWriter, r *http.Request) {
	d, b, ok := rt.loadBucketFor(w, r, AbilityRead)
	if !ok {
		return
	}
	st, ok := rt.bucketLifecycleStore(w, d)
	if !ok {
		return
	}
	rules, err := st.ListBucketLifecycleRules(r.Context(), b.ID)
	if err != nil {
		rt.internalError(w, "api: list bucket lifecycle rules failed", err)
		return
	}
	writeJSON(w, http.StatusOK, toBucketLifecycleResource(rules, rt.bucketLifecycleMaxRules(r.Context())))
}

// handlePutBucketLifecycle replaces a bucket's whole lifecycle rule list.
func (rt *Router) handlePutBucketLifecycle(w http.ResponseWriter, r *http.Request) {
	d, b, ok := rt.loadBucketFor(w, r, AbilityWrite)
	if !ok {
		return
	}
	st, ok := rt.bucketLifecycleStore(w, d)
	if !ok {
		return
	}
	req, ok := decodeJSON[bucketLifecycleRequest](w, r, lifecycleBodyLimit)
	if !ok {
		return
	}
	maxRules := rt.bucketLifecycleMaxRules(r.Context())
	rules, msg := validateLifecycleRules(req.Rules, maxRules)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if err := st.ReplaceBucketLifecycleRules(r.Context(), b.ID, rules); err != nil {
		rt.internalError(w, "api: replace bucket lifecycle rules failed", err)
		return
	}
	rt.auditStorage(r, "storage_bucket.lifecycle_updated", http.StatusOK, map[string]string{"bucket_id": b.ID, "name": b.Name, "rules": fmt.Sprint(len(rules))})
	saved, err := st.ListBucketLifecycleRules(r.Context(), b.ID)
	if err != nil {
		rt.internalError(w, "api: list bucket lifecycle rules failed", err)
		return
	}
	writeJSON(w, http.StatusOK, toBucketLifecycleResource(saved, maxRules))
}

// handleBucketLifecycleDryRun lists up to 100 objects the lifecycle rules would delete and deletes nothing.
func (rt *Router) handleBucketLifecycleDryRun(w http.ResponseWriter, r *http.Request) {
	d, b, ok := rt.loadBucketFor(w, r, AbilityWriteSensitive)
	if !ok {
		return
	}
	st, ok := rt.bucketLifecycleStore(w, d)
	if !ok {
		return
	}
	pv, ok := d.BucketSweeper.(BucketLifecyclePreviewer)
	if !ok {
		writeError(w, http.StatusNotImplemented, "bucket lifecycle is not configured on this control plane")
		return
	}
	rules, err := st.ListBucketLifecycleRules(r.Context(), b.ID)
	if err != nil {
		rt.internalError(w, "api: list bucket lifecycle rules failed", err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	matches, truncated, err := pv.Preview(ctx, b, rules)
	if err != nil {
		rt.internalError(w, "api: bucket lifecycle dry run failed", err)
		return
	}
	writeJSON(w, http.StatusOK, bucketLifecycleDryRunResource{Matches: matches, Truncated: truncated, Cap: objectstore.DryRunCap})
}
