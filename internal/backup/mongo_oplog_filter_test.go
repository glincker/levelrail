package backup

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func tdoc(fields ...[]byte) []byte {
	body := bytes.Join(fields, nil)
	out := binary.LittleEndian.AppendUint32(nil, uint32(len(body)+5)) //nolint:gosec // tiny test documents
	return append(append(out, body...), 0)
}

func tfield(kind byte, name string, value []byte) []byte {
	return append(append([]byte{kind}, name+"\x00"...), value...)
}

func tstr(name, v string) []byte {
	return tfield(0x02, name, append(binary.LittleEndian.AppendUint32(nil, uint32(len(v)+1)), v+"\x00"...)) //nolint:gosec // tiny test strings
}

func tstamp(name string, sec uint32) []byte {
	return tfield(0x11, name, binary.LittleEndian.AppendUint32(binary.LittleEndian.AppendUint32(nil, 1), sec))
}

func tapplyOps(ns string, ops ...[]byte) []byte {
	var items [][]byte
	for k, op := range ops {
		items = append(items, tfield(0x03, string(rune('0'+k)), op))
	}
	return tdoc(tstr("op", "c"), tstr("ns", ns), tfield(0x03, "o", tdoc(tfield(0x04, "applyOps", tdoc(items...)))))
}

// ttxn is a transaction entry at sec linked to prev, a partial piece or the commit.
func ttxn(sec, prev uint32, partial bool, op []byte) []byte {
	o := [][]byte{tfield(0x04, "applyOps", tdoc(tfield(0x03, "0", op)))}
	if partial {
		o = append(o, tfield(0x08, "partialTxn", []byte{1}))
	}
	var prevTS []byte
	if prev == 0 {
		prevTS = tfield(0x11, "ts", make([]byte, 8))
	} else {
		prevTS = tstamp("ts", prev)
	}
	return tdoc(tstamp("ts", sec), tstr("op", "c"), tstr("ns", "admin.$cmd"), tfield(0x03, "o", tdoc(o...)), tfield(0x03, "prevOpTime", tdoc(prevTS)))
}

func tinsert(ns string) []byte { return tdoc(tstr("op", "i"), tstr("ns", ns)) }

func TestOplogFilterTransactionsAcrossTheFloor(t *testing.T) {
	first, commit := ttxn(10, 0, true, tinsert("shop.a")), ttxn(120, 10, false, tinsert("shop.a"))
	f := &oplogFilter{floor: 100, limit: 200}
	if n, _, err := f.copy(io.Discard, bytes.NewReader(first)); n != 1 || err != nil {
		t.Fatalf("piece before the floor: %d, %v", n, err)
	}
	if n, _, err := f.copy(io.Discard, bytes.NewReader(commit)); n != 1 || err != nil {
		t.Fatalf("commit: %d, %v", n, err)
	}
	f = &oplogFilter{floor: 100, limit: 200}
	if _, _, err := f.copy(io.Discard, bytes.NewReader(commit)); err == nil {
		t.Fatal("a commit with a missing piece was replayed")
	}
	// The first piece of three is missing, the middle one is present.
	f = &oplogFilter{floor: 100, limit: 200}
	chunk := append(ttxn(20, 10, true, tinsert("shop.a")), ttxn(120, 20, false, tinsert("shop.a"))...)
	if _, _, err := f.copy(io.Discard, bytes.NewReader(chunk)); err == nil {
		t.Fatal("a commit with a broken chain was replayed")
	}
}

func TestOplogFilterRefusesSystemNamespacesInApplyOps(t *testing.T) {
	nested := tapplyOps("admin.$cmd", tinsert("admin.system.users"))
	for name, op := range map[string][]byte{
		"admin": tinsert("admin.system.users"), "config": tinsert("config.settings"),
		"local": tinsert("local.x"), "nested": nested,
	} {
		f := &oplogFilter{floor: 100, limit: 200}
		_, _, err := f.copy(io.Discard, bytes.NewReader(ttxn(120, 0, false, op)))
		if err == nil || !strings.Contains(err.Error(), "system namespace") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestMongoPITRPlanAndChunkIntegrity(t *testing.T) {
	ctx := context.Background()
	src := store.DesiredDatabase{
		Name: "shop", Engine: store.EngineMongoDB, CreatedAt: "1970-01-01T00:00:00Z",
		OplogTargetID: "t1", OplogEnabledAt: "1970-01-01T00:00:50Z",
	}
	prefix := OplogPrefix(src.WALKeyRoot(), time.Unix(50, 0))
	objects := &pitrBucket{objects: map[string][]byte{}}
	entry := func(sec uint32) []byte { return tdoc(tstamp("ts", sec), tstr("op", "i"), tstr("ns", "shop.a")) }
	one := oplogChunk{seq: 1, from: oplogTS{60, 1}, to: oplogTS{100, 1}}
	two := oplogChunk{seq: 2, from: oplogTS{100, 1}, to: oplogTS{300, 1}}
	body := append(entry(200), entry(300)...)
	for c, b := range map[oplogChunk][]byte{one: entry(100), two: body} {
		_ = objects.Upload(ctx, Destination{}, prefix+c.name(), bytes.NewReader(b), 0)
	}
	st := &mongoLiveStore{backup: store.BackupHistory{
		ID: "b1", DatabaseName: "shop", Status: store.BackupStatusSucceeded,
		StartedAt: "1970-01-01T00:02:30Z", FinishedAt: "1970-01-01T00:02:40Z",
	}}
	r := &MongoPITRRunner{Store: st, Downloader: objects, Lister: objects}
	req := MongoPITRRestore{Source: src, NewName: "copy", BackupID: "b1", Target: time.Unix(200, 0)}
	if _, err := r.plan(ctx, req); err == nil {
		t.Fatal("chunks without a hash must not count as captured")
	}
	for c, b := range map[oplogChunk][]byte{one: entry(100), two: body} {
		putHash(ctx, objects, prefix+c.name(), b)
	}
	p, err := r.plan(ctx, req)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if p.limit != 201 || len(p.chunks) != 2 {
		t.Fatalf("limit = %d, chunks = %d", p.limit, len(p.chunks))
	}
	var out bytes.Buffer
	n, err := r.copyChunk(ctx, &out, p, &oplogFilter{floor: p.floor, limit: p.limit}, two)
	if n != 1 || err != nil {
		t.Fatalf("copy = %d, %v", n, err)
	}
	// Cut at a document boundary: still valid BSON, but not the shipped chunk.
	_ = objects.Upload(ctx, Destination{}, prefix+two.name(), bytes.NewReader(entry(200)), 0)
	if _, err := r.copyChunk(ctx, io.Discard, p, &oplogFilter{floor: p.floor, limit: p.limit}, two); err == nil {
		t.Fatal("a truncated chunk was accepted")
	}
	// A hash taken of the short body still fails: it does not reach the chunk end.
	putHash(ctx, objects, prefix+two.name(), entry(200))
	if _, err := r.copyChunk(ctx, io.Discard, p, &oplogFilter{floor: p.floor, limit: p.limit}, two); err == nil {
		t.Fatal("a chunk ending early was accepted")
	}
}

func putHash(ctx context.Context, objects *pitrBucket, key string, body []byte) {
	sum := sha256.Sum256(body)
	_ = objects.Upload(ctx, Destination{}, key+oplogHashSuffix, strings.NewReader(hex.EncodeToString(sum[:])), 0)
}
