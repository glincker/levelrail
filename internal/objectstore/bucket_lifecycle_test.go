package objectstore

import (
	"context"
	"sort"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

var lcNow = time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)

func TestShouldExpire(t *testing.T) {
	day := func(n int) time.Time { return lcNow.AddDate(0, 0, -n) }
	rule := func(prefix string, days int, on bool) store.BucketLifecycleRule {
		return store.BucketLifecycleRule{ID: "r", Prefix: prefix, ExpireAfterDays: days, Enabled: on}
	}
	cases := []struct {
		name string
		key  string
		mod  time.Time
		rule store.BucketLifecycleRule
		want bool
	}{
		{"older than age", "tmp/a", day(8), rule("tmp/", 7, true), true},
		{"exact age boundary expires", "tmp/a", day(7), rule("tmp/", 7, true), true},
		{"one second younger stays", "tmp/a", day(7).Add(time.Second), rule("tmp/", 7, true), false},
		{"prefix boundary excludes sibling", "tmpx/a", day(30), rule("tmp/", 7, true), false},
		{"prefix itself matches", "tmp/", day(30), rule("tmp/", 7, true), true},
		{"empty prefix is whole bucket", "any/key", day(30), rule("", 7, true), true},
		{"disabled rule", "tmp/a", day(30), rule("tmp/", 7, false), false},
		{"zero days never expires", "tmp/a", day(30), rule("tmp/", 0, true), false},
	}
	for _, c := range cases {
		if got := ShouldExpire(c.key, c.mod, c.rule, lcNow); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

// fakeBucket is an in-memory lister; deleted records every key removed.
type fakeBucket struct {
	objs    map[string]Object
	deleted []string
}

func (f *fakeBucket) List(_ context.Context, prefix, _ string, _ int32) (ListPage, error) {
	keys := make([]string, 0, len(f.objs))
	for k := range f.objs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var page ListPage
	for _, k := range keys {
		if len(k) >= len(prefix) && k[:len(prefix)] == prefix {
			page.Objects = append(page.Objects, f.objs[k])
		}
	}
	return page, nil
}

func (f *fakeBucket) Delete(_ context.Context, key string) error {
	delete(f.objs, key)
	f.deleted = append(f.deleted, key)
	return nil
}

func newFakeBucket(keys map[string]int) *fakeBucket {
	f := &fakeBucket{objs: map[string]Object{}}
	for k, age := range keys {
		f.objs[k] = Object{Key: k, Size: 10, LastModified: lcNow.AddDate(0, 0, -age)}
	}
	return f
}

type fakeRuleStore struct {
	rules map[string][]store.BucketLifecycleRule
	runs  map[string]int64
}

func (f *fakeRuleStore) ListBucketLifecycleRules(_ context.Context, id string) ([]store.BucketLifecycleRule, error) {
	return f.rules[id], nil
}

func (f *fakeRuleStore) RecordBucketLifecycleRun(_ context.Context, bucketID, ruleID string, deleted int64, _ string, _ time.Time) error {
	f.runs[bucketID+"/"+ruleID] = deleted
	return nil
}

func TestSweepRulesDeletesOnlyMatchesAndRespectsBatch(t *testing.T) {
	rules := []store.BucketLifecycleRule{{ID: "tmp", Prefix: "tmp/", ExpireAfterDays: 7, Enabled: true}}
	a := newFakeBucket(map[string]int{"tmp/1": 9, "tmp/2": 9, "tmp/3": 9, "tmp/new": 1, "keep/old": 99})
	b := newFakeBucket(map[string]int{"tmp/other": 99})
	rs := &fakeRuleStore{runs: map[string]int64{}}
	s := &BucketSweeper{Lifecycle: rs, Now: func() time.Time { return lcNow },
		Limits: func(context.Context) LifecycleLimits { return LifecycleLimits{Interval: time.Hour, Batch: 2} }}

	s.sweepRulesWith(context.Background(), "bkt_a", a, rules)
	if len(a.deleted) != 2 || rs.runs["bkt_a/tmp"] != 2 {
		t.Fatalf("batch cap: deleted %v runs %v", a.deleted, rs.runs)
	}
	s.sweepRulesWith(context.Background(), "bkt_a", a, rules)
	if _, ok := a.objs["tmp/new"]; !ok {
		t.Fatal("young object deleted")
	}
	if _, ok := a.objs["keep/old"]; !ok {
		t.Fatal("object outside the prefix deleted")
	}
	if len(a.deleted) != 3 || rs.runs["bkt_a/tmp"] != 1 {
		t.Fatalf("second pass: deleted %v runs %v", a.deleted, rs.runs)
	}
	if len(b.deleted) != 0 || len(b.objs) != 1 {
		t.Fatalf("other bucket touched: %v", b.deleted)
	}
}

func TestPreviewLifecycleCapsAndDoesNotDelete(t *testing.T) {
	keys := map[string]int{}
	for i := 0; i < 5; i++ {
		keys["old/"+string(rune('a'+i))] = 40
	}
	f := newFakeBucket(keys)
	rules := []store.BucketLifecycleRule{
		{ID: "r1", Prefix: "old/", ExpireAfterDays: 30, Enabled: true},
		{ID: "r2", Prefix: "", ExpireAfterDays: 30, Enabled: true},
	}
	got, truncated, err := PreviewLifecycle(context.Background(), f, rules, lcNow, 3)
	if err != nil || len(got) != 3 || !truncated || len(f.deleted) != 0 {
		t.Fatalf("capped: %v %v %v deleted=%v", got, truncated, err, f.deleted)
	}
	got, truncated, _ = PreviewLifecycle(context.Background(), f, rules, lcNow, 100)
	if len(got) != 5 || truncated {
		t.Fatalf("dedupe across rules: %d truncated=%v", len(got), truncated)
	}
}
