package queueview

import (
	"context"
	"encoding/base64"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

var testNow = time.Unix(1_700_000_000, 0)

// fakeRedis answers the read commands from maps and records each command word.
type fakeRedis struct {
	lists   map[string][]string
	zsets   map[string][]string
	hashes  map[string]map[string]string
	clients []string
	cursor  string
	err     error
	used    []string
}

func (f *fakeRedis) Replies(_ context.Context, commands [][]string) ([]string, error) {
	if f.err != nil {
		return nil, f.err
	}
	var out []string
	for _, c := range commands {
		f.used = append(f.used, c[0])
		switch c[0] {
		case "SCAN":
			out = append(out, f.cursor)
			for k := range f.hashes {
				if strings.HasSuffix(k, ":meta") {
					out = append(out, k)
				}
			}
		case "HEXISTS":
			_, ok := f.hashes[c[1]][c[2]]
			out = append(out, map[bool]string{true: "1", false: "0"}[ok])
		case "EXISTS":
			out = append(out, "0")
		case "LLEN":
			out = append(out, strconv.Itoa(len(f.lists[c[1]])))
		case "ZCARD":
			out = append(out, strconv.Itoa(len(f.zsets[c[1]])))
		case "LINDEX":
			l := f.lists[c[1]]
			i, _ := strconv.Atoi(c[2])
			v := ""
			if len(l)+i >= 0 {
				v = l[len(l)+i]
			}
			out = append(out, v)
		case "HGET":
			out = append(out, f.hashes[c[1]][c[2]])
		case "ZREVRANGE":
			out = append(out, f.zsets[c[1]]...)
		case "HMGET":
			for _, field := range c[2:] {
				out = append(out, f.hashes[c[1]][field])
			}
		}
	}
	return out, nil
}

func (f *fakeRedis) ClientList(context.Context) ([]string, bool, error) {
	return f.clients, true, f.err
}

func queueRedis(waiting, paused []string, meta map[string]string, clients ...string) *fakeRedis {
	m := map[string]string{"opts.maxLenEvents": "10000"}
	for k, v := range meta {
		m[k] = v
	}
	at := strconv.FormatInt(testNow.Add(-14*time.Minute).UnixMilli(), 10)
	return &fakeRedis{
		cursor:  "0",
		lists:   map[string][]string{"bull:emails:wait": waiting, "bull:emails:paused": paused},
		zsets:   map[string][]string{},
		hashes:  map[string]map[string]string{"bull:emails:meta": m, "bull:emails:7": {"timestamp": at}},
		clients: append([]string{"id=1 name= cmd=client|list"}, clients...),
	}
}

func testOptions() Options {
	return Options{ScanCount: 10, ScanSteps: 2, Budget: time.Second, MaxQueues: 10, Now: func() time.Time { return testNow }}
}

func deref(n *int64) int64 {
	if n == nil {
		return -1
	}
	return *n
}

func TestRead(t *testing.T) {
	named := "id=2 name=bull:" + base64.StdEncoding.EncodeToString([]byte("emails")) + " cmd=bzpopmin"
	tests := []struct {
		name                     string
		redis                    *fakeRedis
		waiting, oldest, workers int64
		paused                   bool
		status                   string
	}{
		{"nobody connected is a proven zero", queueRedis([]string{"7"}, nil, nil), 1, 840, 0, false, StatusNoWorker},
		{"unnamed clients leave workers unknown", queueRedis([]string{"7"}, nil, nil, "id=2 name= cmd=brpoplpush"), 1, 840, -1, false, StatusNotProcessing},
		{"a named worker", queueRedis([]string{"7"}, nil, nil, named), 1, 840, 1, false, StatusNotProcessing},
		{"marker is not a job", queueRedis([]string{"7", "0:0"}, nil, nil), 1, 840, 0, false, StatusNoWorker},
		{"only a marker", queueRedis([]string{"0:0"}, nil, nil), 0, -1, 0, false, ""},
		{"old paused layout", queueRedis(nil, []string{"7"}, nil), 1, 840, 0, true, StatusPaused},
		{"new paused layout", queueRedis([]string{"7"}, nil, map[string]string{"paused": "1"}), 1, 840, 0, true, StatusPaused},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Read(context.Background(), tt.redis, testOptions())
			if err != nil || len(got.Queues) != 1 || got.Partial {
				t.Fatalf("Read = %+v, %v", got, err)
			}
			q := got.Queues[0]
			if deref(q.Waiting) != tt.waiting || deref(q.OldestWaitingSeconds) != tt.oldest || deref(q.Workers) != tt.workers ||
				q.Paused == nil || *q.Paused != tt.paused || q.Status != tt.status {
				t.Errorf("waiting %d oldest %d workers %d status %q, want %+v", deref(q.Waiting), deref(q.OldestWaitingSeconds), deref(q.Workers), q.Status, tt)
			}
			for _, c := range tt.redis.used {
				if !slices.Contains([]string{"SCAN", "HEXISTS", "EXISTS", "LLEN", "ZCARD", "LINDEX", "HGET"}, c) {
					t.Errorf("unexpected command %q", c)
				}
			}
		})
	}
}

func TestReadNoQueuesCutOffAndUnreachable(t *testing.T) {
	ctx := context.Background()
	got, err := Read(ctx, &fakeRedis{cursor: "0"}, testOptions())
	if err != nil || len(got.Queues) != 0 || got.Partial {
		t.Errorf("no queues: %+v, %v", got, err)
	}
	got, err = Read(ctx, &fakeRedis{cursor: "42"}, testOptions())
	if err != nil || !got.Partial || got.NextCursor != "42" {
		t.Errorf("cut off: %+v, %v", got, err)
	}
	if _, err := Read(ctx, &fakeRedis{err: errors.New("connection refused")}, testOptions()); err == nil {
		t.Error("unreachable: want an error, never an empty reading")
	}
	if _, err := Read(ctx, &fakeRedis{cursor: "NOAUTH Authentication required."}, testOptions()); err == nil {
		t.Error("refused scan: want an error")
	}
}

func TestFailuresReadsOnlySafeFields(t *testing.T) {
	f := &fakeRedis{
		zsets:  map[string][]string{"bull:emails:failed": {"9"}},
		hashes: map[string]map[string]string{"bull:emails:9": {"name": "send", "failedReason": "boom boom", "atm": "3", "finishedOn": "1700000000000", "data": "secret"}},
	}
	got, err := Failures(context.Background(), f, "bull", "emails", 20, 4)
	if err != nil || len(got) != 1 {
		t.Fatalf("Failures = %+v, %v", got, err)
	}
	if got[0].Reason != "boom..." || deref(got[0].Attempts) != 3 || got[0].FailedAt == "" {
		t.Errorf("failure = %+v", got[0])
	}
	if slices.ContainsFunc(failureFields, func(s string) bool {
		return s == "data" || s == "returnvalue" || s == "opts" || s == "stacktrace"
	}) {
		t.Error("job payload fields must never be read")
	}
}
