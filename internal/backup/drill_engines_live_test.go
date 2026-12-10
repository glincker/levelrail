package backup

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// Real data is dumped, drilled into a throwaway server, then the stored object
// is damaged and the drill must fail.
func TestDatabaseDrill_Live_Engines(t *testing.T) {
	const redisSeed = `redis-cli set a 1 && redis-cli set b 2 && redis-cli -n 1 set c 3`
	cases := []struct {
		engine, image, seed string
		want                int64
	}{
		{store.EngineValkey, "valkey/valkey:8.0-alpine", redisSeed, 3},
		{store.EngineRedis, "redis:7-alpine", redisSeed, 3},
		{store.EngineKeyDB, "eqalpha/keydb:latest", `keydb-cli set a 1 && keydb-cli set b 2 && keydb-cli -n 1 set c 3`, 3},
		{store.EngineDragonfly, "docker.dragonflydb.io/dragonflydb/dragonfly:v1.27.1", redisSeed, 3},
		{store.EngineMongoDB, "mongo:7", `mongosh --quiet -u drill -p drill --authenticationDatabase admin --eval 'const d=db.getSiblingDB("shop"); d.a.insertOne({v:1}); d.b.insertOne({v:2})'`, 2},
		{store.EngineClickHouse, "clickhouse/clickhouse-server:24.8", `clickhouse-client --user drill --password drill -d drilldb -n -q "CREATE TABLE a (v Int32) ENGINE=MergeTree ORDER BY v; INSERT INTO a VALUES (1),(2); CREATE TABLE b (v Int32) ENGINE=MergeTree ORDER BY v; INSERT INTO b VALUES (3)"`, 2},
	}
	for _, tc := range cases {
		t.Run(tc.engine, func(t *testing.T) {
			rt := liveRuntime(t)
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
			defer cancel()

			const dbName = "drilldb"
			src := "levelrail-test-drill-src-" + tc.engine
			runner := &DrillRunner{Runtime: rt, ImageFor: func(string, string) string { return tc.image }}
			removeSrc := func() {
				if st, err := rt.InspectByName(context.Background(), src); err == nil && st != nil {
					_ = removeScratch(context.Background(), rt, st.ID)
				}
			}
			removeSrc()
			t.Cleanup(removeSrc)
			id, err := rt.Create(ctx, runner.scratchSpec(src, tc.engine, "", dbName))
			if err != nil {
				t.Skipf("cannot create %s: %v", tc.image, err)
			}
			if err := rt.Start(ctx, id); err != nil {
				t.Fatalf("start source: %v", err)
			}
			if err := runner.waitScratchReady(ctx, tc.engine, src); err != nil {
				t.Fatalf("source not ready: %v", err)
			}
			if err := (&ContainerRestorer{Runtime: rt}).waitEngineReady(ctx, tc.engine, src); err != nil {
				t.Fatalf("source not accepting connections: %v", err)
			}
			seedLive(ctx, t, rt, src, tc.seed)

			objects := newMemObjects()
			hist := newMemHistory()
			hist.target = store.BackupTarget{ID: "bkt_test", Provider: store.BackupProviderCustom, Endpoint: "https://s3.invalid", Region: "r", Bucket: "b"}
			backups := &Runner{Store: hist, Secrets: newTestSecrets(), Dumper: &ContainerDumper{Runtime: rt}, Uploader: objects}
			if err := backups.RunBackup(ctx, "bkh_e", dbName, tc.engine, src, "bkt_test"); err != nil {
				t.Fatalf("backup: %v", err)
			}
			removeSrc()

			runner.Store, runner.Secrets, runner.Downloader = hist, newTestSecrets(), objects
			runner.DBRestorer = &ContainerRestorer{Runtime: rt}
			runner.DBInfo = func(context.Context, string) (string, string, error) { return tc.engine, "", nil }
			d, err := runner.RunDrill(ctx, "bkd_ok_"+tc.engine, "bkh_e", store.DrillTriggerManual)
			if err != nil || !d.RestoreOK || !d.ContentOK || d.Files != tc.want {
				t.Fatalf("drill: err=%v %+v", err, d)
			}

			row := hist.rows["bkh_e"]
			object := objects.objects[row.ObjectKey]
			objects.objects[row.ObjectKey] = append(append([]byte(nil), object[:12]...), "\x00garbage((("...)

			// Damaged in storage: the recorded checksum no longer matches.
			d, err = runner.RunDrill(ctx, "bkd_sum_"+tc.engine, "bkh_e", store.DrillTriggerManual)
			if err == nil || d.Status != store.DrillStatusFailed || d.ContentOK {
				t.Fatalf("damaged object must fail the drill: err=%v %+v", err, d)
			}

			// Damaged at the source: no recorded checksum to lean on.
			row.ChecksumSHA256, row.SizeBytes = "", 0
			hist.rows["bkh_e"] = row
			d, err = runner.RunDrill(ctx, "bkd_bad_"+tc.engine, "bkh_e", store.DrillTriggerManual)
			if err == nil || d.Status != store.DrillStatusFailed || d.ContentOK {
				t.Fatalf("damaged backup must fail the drill: err=%v %+v", err, d)
			}
			t.Logf("damaged backup failed at %s: %v", d.Stage, err)
			for _, name := range []string{"drill-bkd_ok_" + tc.engine, "drill-bkd_bad_" + tc.engine} {
				if st, _ := rt.InspectByName(ctx, name); st != nil {
					t.Fatalf("scratch container %s left behind", name)
				}
			}
		})
	}
}

func seedLive(ctx context.Context, t *testing.T, rt docker.Runtime, container, script string) {
	t.Helper()
	rc, err := rt.Exec(ctx, container, []string{"sh", "-c", script})
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	defer func() { _ = rc.Close() }()
	if _, err := io.Copy(io.Discard, rc); err != nil {
		t.Fatalf("seed: %v", err)
	}
}
