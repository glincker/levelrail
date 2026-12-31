package redisusage

import (
	"context"
	"strings"
	"testing"
	"time"
)

type fakeRunner struct{ scripts []string }

func (f *fakeRunner) RedisLines(context.Context, string) ([]string, error) {
	return []string{"# Memory", "used_memory:900\r", "maxmemory:1000", "maxmemory_policy:noeviction"}, nil
}

func (f *fakeRunner) RedisValues(_ context.Context, script string) ([]string, error) {
	f.scripts = append(f.scripts, script)
	switch {
	case script == "DBSIZE\n":
		return []string{"3"}, nil
	case strings.HasPrefix(script, "SCAN "):
		return []string{"0", "user:1", "user:2", "lock"}, nil
	}
	return []string{"string", "-1", "100", "hash", "60", "300", "string", "-1", "50"}, nil
}

func TestCollect(t *testing.T) {
	f := &fakeRunner{}
	got, err := Collect(context.Background(), f, Options{MaxKeys: 10, Timeout: time.Minute, Top: 2, Batch: 100}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Sample.Complete || got.Sample.KeysScanned != 3 || got.Sample.MeasuredBytes != 450 {
		t.Fatalf("sample %+v", got.Sample)
	}
	if got.Prefixes[0] != (Prefix{Prefix: "user:*", Keys: 2, Bytes: 400, NoExpiry: 1}) {
		t.Fatalf("prefixes %+v", got.Prefixes)
	}
	if got.Biggest[0].Key != "user:2" || got.NoExpiry.Keys != 2 || got.Advice.SuggestedPolicy != "allkeys-lru" {
		t.Fatalf("report %+v", got)
	}
	for _, s := range f.scripts {
		if strings.Contains(s, "GET ") {
			t.Fatalf("value read: %q", s)
		}
	}
}

func TestCollectStopsAtKeyLimit(t *testing.T) {
	got, err := Collect(context.Background(), &fakeRunner{}, Options{MaxKeys: 2, Timeout: time.Minute, Top: 5, Batch: 100}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got.Sample.Complete || got.Sample.StoppedBy != StoppedByKeys || got.Sample.KeysScanned != 2 {
		t.Fatalf("sample %+v", got.Sample)
	}
}
