package backup

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"
)

func TestOplogWindowReportsGaps(t *testing.T) {
	prefix := OplogPrefix("db/i-1", time.Unix(50, 0))
	at := func(s uint32) oplogTS { return oplogTS{s, 1} }
	chunks := []oplogChunk{
		{seq: 1, from: at(100), to: at(200)},
		{seq: 2, from: at(200), to: at(300)},
		{seq: 3, from: at(450), to: at(500), gap: true},
		{seq: 4, from: at(500), to: at(600)},
	}
	var objs []RemoteObject
	for _, c := range []int{3, 0, 2, 1} {
		objs = append(objs, hashedChunk(prefix, chunks[c])...)
	}
	w := oplogWindow(parseOplogChunks(prefix, objs))
	if w.Chunks != 4 || w.Start.Unix() != 450 || w.End.Unix() != 600 {
		t.Fatalf("window = %+v", w)
	}
	if len(w.Gaps) != 1 || w.Gaps[0].From.Unix() != 300 || w.Gaps[0].To.Unix() != 450 {
		t.Fatalf("gaps = %+v", w.Gaps)
	}
	// A missing chunk is a gap even without a marker.
	w = oplogWindow(parseOplogChunks(prefix, append(hashedChunk(prefix, chunks[0]), hashedChunk(prefix, chunks[3])...)))
	if len(w.Gaps) != 1 || w.Start.Unix() != 500 {
		t.Fatalf("missing chunk window = %+v", w)
	}
}

func hashedChunk(prefix string, c oplogChunk) []RemoteObject {
	return []RemoteObject{{Key: prefix + c.name()}, {Key: prefix + c.name() + oplogHashSuffix}}
}

type oplogObjects map[string]bool

func (o oplogObjects) List(context.Context, Destination, string) (out []RemoteObject, _ error) {
	for k := range o {
		out = append(out, RemoteObject{Key: k})
	}
	return out, nil
}

func (o oplogObjects) Delete(_ context.Context, _ Destination, key string) error {
	delete(o, key)
	return nil
}

func TestOplogPruneFollowsRetention(t *testing.T) {
	old, current := "db/i-1/oplog/1/", "db/i-1/oplog/2/"
	at := func(s uint32) oplogTS { return oplogTS{s, 1} }
	stale := oplogChunk{seq: 1, from: at(10), to: at(20)}
	first := oplogChunk{seq: 1, from: at(100), to: at(200)}
	second := oplogChunk{seq: 2, from: at(200), to: at(300)}
	third := oplogChunk{seq: 3, from: at(300), to: at(400)}
	objs := oplogObjects{}
	for _, k := range []string{old + stale.name(), current + first.name(), current + second.name(), current + third.name()} {
		objs[k], objs[k+oplogHashSuffix] = true, true
	}
	s := &OplogShipper{Lister: objs, Deleter: objs}
	n, err := s.Prune(context.Background(), Destination{}, "db/i-1", current, time.Unix(250, 0))
	if err != nil || n != 2 {
		t.Fatalf("removed %d, err %v", n, err)
	}
	left, _ := objs.List(context.Background(), Destination{}, "")
	if w := oplogWindow(parseOplogChunks(current, left)); w.Start.Unix() != 200 || w.End.Unix() != 400 || len(w.Gaps) != 0 {
		t.Fatalf("window = %+v", w)
	}
	// Everything expired still leaves the chunk the next pass continues from.
	if _, err := s.Prune(context.Background(), Destination{}, "db/i-1", current, time.Unix(9999, 0)); err != nil || len(objs) != 2 || !objs[current+third.name()] {
		t.Fatalf("left %v, err %v", objs, err)
	}
}

func TestOplogIdleShipsOnlyWhenAnchorAges(t *testing.T) {
	st := oplogState{oldest: oplogTS{t: 0}, newest: oplogTS{t: 1000}}
	if anchorAging(st, oplogTS{t: 600}) {
		t.Fatal("a recent anchor must not force an idle upload")
	}
	if !anchorAging(st, oplogTS{t: 400}) {
		t.Fatal("an anchor in the older half must be refreshed")
	}
}

type oplogFake struct {
	Runtime
	bounds  string
	scripts []string
	keys    []string
}

func (f *oplogFake) Exec(_ context.Context, _ string, cmd []string) (io.ReadCloser, error) {
	f.scripts = append(f.scripts, strings.Join(cmd, " "))
	if cmd[0] == "mongosh" {
		return io.NopCloser(strings.NewReader(f.bounds)), nil
	}
	return io.NopCloser(strings.NewReader("bson")), nil
}

func (f *oplogFake) Upload(_ context.Context, _ Destination, key string, r io.Reader, _ int64) error {
	f.keys = append(f.keys, key)
	_, err := io.ReadAll(r)
	return err
}

func TestOplogShipStartsAfterEnableAndEndsAtCommitPoint(t *testing.T) {
	// oldest 10 is from before a disable, 1500 is the first entry of this history.
	f := &oplogFake{bounds: "oplog 10 1 1500 1 1900 1 1800 1 1 1\n"}
	s := &OplogShipper{Runtime: f, Uploader: f, Lister: oplogObjects{}}
	if n, err := s.Ship(context.Background(), Destination{}, OplogPrefix("db/i", time.Unix(1000, 0)), "c"); n != 1 || err != nil {
		t.Fatalf("ship = %d, %v", n, err)
	}
	want := (oplogChunk{seq: 1, from: oplogTS{1500, 1}, to: oplogTS{1800, 1}}).name()
	if len(f.keys) != 2 || !strings.HasSuffix(f.keys[0], "/oplog/1000/"+want) || f.keys[1] != f.keys[0]+oplogHashSuffix {
		t.Fatalf("keys = %v, want suffix %s", f.keys, want)
	}
	if js := f.scripts[0]; !strings.Contains(js, "Timestamp(1001, 0)") || !strings.Contains(js, "lastCommittedOpTime") || strings.Contains(js, "$natural: -1") {
		t.Fatalf("bounds query = %s", js)
	}
	if dump := f.scripts[1]; strings.Contains(dump, "--password") || !strings.Contains(dump, "--config") {
		t.Fatalf("dump script = %s", dump)
	}

	f.bounds, f.keys = "oplog 10 1 0 0 900 1 900 1 0 0\n", nil
	if n, err := s.Ship(context.Background(), Destination{}, OplogPrefix("db/i", time.Unix(1000, 0)), "c"); n != 0 || err != nil || len(f.keys) != 0 {
		t.Fatalf("before the replica set wrote anything: %d, %v, %v", n, err, f.keys)
	}
}
