package backup

import (
	"bytes"
	"context"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/store"
)

func startLiveDocumentDB(ctx context.Context, t *testing.T, rt *docker.Client, name string) string {
	t.Helper()
	container, network := "db-"+name, "db-"+name+"-net"
	removeContainerIfExists(ctx, t, rt, container)
	if _, err := rt.EnsureNetwork(ctx, network); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rt.RemoveNetwork(context.Background(), network) })
	spec := docker.ContainerSpec{Name: container, Image: database.ImageRef(store.EngineDocumentDB, "pg17-1.2.0")}
	if err := documentDBScratchSpec(name, &spec); err != nil {
		t.Fatal(err)
	}
	spec.NetworkMode, spec.Network = network, &docker.NetworkAttachment{Name: network, Alias: container}
	id, err := rt.Create(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = removeScratch(context.Background(), rt, id) })
	if err := rt.Start(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := (&ContainerRestorer{Runtime: rt}).waitEngineReady(ctx, store.EngineDocumentDB, container); err != nil {
		t.Fatal(err)
	}
	return container
}

func TestDocumentDB_BackupRestoreNew_Live(t *testing.T) {
	if os.Getenv("APP_TEST_DOCUMENTDB_LIVE") == "" {
		t.Skip("set APP_TEST_DOCUMENTDB_LIVE=1 to run against a local Docker daemon")
	}
	rt := liveRuntime(t)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	src := startLiveDocumentDB(ctx, t, rt, "lrddb-src")
	dst := startLiveDocumentDB(ctx, t, rt, "lrddb-dst")

	srcTool, err := startDocumentDBTool(ctx, rt, src)
	if err != nil {
		t.Fatal(err)
	}
	defer srcTool.remove()
	seed := `const d=db0.getSiblingDB("lrddb-src");for(let i=0;i<500;i++){d.items.insertOne({k:i,email:"u"+i,big:Long("9007199254740993"),at:new Date()})}d.items.createIndex({email:1},{unique:true});d.createCollection("empty");db0.getSiblingDB("other").t.insertOne({a:1})`
	if _, err := srcTool.mongosh(ctx, documentDBConnectJS+seed); err != nil {
		t.Fatal(err)
	}

	dump, err := (&ContainerDumper{Runtime: rt}).Dump(ctx, store.EngineDocumentDB, src)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := io.ReadAll(dump)
	if err != nil {
		t.Fatal(err)
	}
	summarizer, ok := dump.(contentSummarizer)
	if !ok {
		t.Fatal("dump reports no content summary")
	}
	summary := summarizer.ContentSummary()
	if err := dump.Close(); err != nil {
		t.Fatal(err)
	}
	if summary == "" {
		t.Fatal("no content summary recorded")
	}
	if err := checkDocumentDBArchive(bytes.NewReader(archive)); err != nil {
		t.Fatalf("archive check: %v", err)
	}
	if checkDocumentDBArchive(bytes.NewReader(archive[:len(archive)/2])) == nil {
		t.Fatal("truncated archive passed the check")
	}

	keeper, err := startDocumentDBTool(ctx, rt, dst)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := keeper.mongosh(ctx, documentDBConnectJS+`db0.getSiblingDB("keepme").t.insertOne({a:1})`); err != nil {
		t.Fatal(err)
	}
	keeper.remove()

	restorer := &ContainerRestorer{Runtime: rt}
	rctx := withRestoreSource(ctx, "lrddb-src")
	// The second pass restores over existing data: it must replace it, not skip it.
	for pass := 1; pass <= 2; pass++ {
		if err := restorer.Restore(rctx, store.EngineDocumentDB, dst, bytes.NewReader(archive)); err != nil {
			t.Fatalf("restore pass %d: %v", pass, err)
		}
	}
	if restorer.Restore(rctx, store.EngineDocumentDB, dst, bytes.NewReader(archive[:len(archive)/2])) == nil {
		t.Fatal("truncated restore succeeded")
	}

	dstTool, err := startDocumentDBTool(ctx, rt, dst)
	if err != nil {
		t.Fatal(err)
	}
	defer dstTool.remove()
	got, err := dstTool.counts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want, err := DecodeSearchContent(summary)
	if err != nil {
		t.Fatal(err)
	}
	if got["keepme.t"] != 1 {
		t.Fatalf("a database absent from the archive was lost: %s", got.Encode())
	}
	delete(got, "keepme.t")
	delete(got, "keepme.t (indexes)")
	renamed := SearchContent{}
	for k, v := range want {
		if rest, found := strings.CutPrefix(k, "lrddb-src."); found {
			k = "lrddb-dst." + rest
		}
		renamed[k] = v
	}
	if diff := renamed.Diff(got); diff != "" {
		t.Fatalf("restored content differs: %s", diff)
	}
	// A drill scratch container has no network, so the helper must work through its namespace alone.
	drill := &DrillRunner{Runtime: rt}
	spec := docker.ContainerSpec{Name: "lrddb-drill", Image: database.ImageRef(store.EngineDocumentDB, "pg17-1.2.0")}
	if err := documentDBScratchSpec("lrddb-src", &spec); err != nil {
		t.Fatal(err)
	}
	drill.hardenScratch(&spec)
	raiseDocumentDBScratchMemory(&spec)
	removeContainerIfExists(ctx, t, rt, spec.Name)
	id, err := rt.Create(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = removeScratch(context.Background(), rt, id) })
	if err := rt.Start(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := restorer.Restore(drill.withDrillTool(ctx, spec.Name), store.EngineDocumentDB, spec.Name, bytes.NewReader(archive)); err != nil {
		t.Fatalf("drill restore: %v", err)
	}
	if n, verified, err := drill.checkDocumentDBContent(ctx, spec.Name, "none"); err != nil || n != 3 || verified {
		t.Fatalf("drill content: collections = %d, err = %v", n, err)
	}
	t.Logf("restored counts: %s (archive %d bytes)", got.Encode(), len(archive))
}
