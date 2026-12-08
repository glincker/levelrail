// Live proof that a logical backup restores every row and schema object, from local
// disk and from S3 compatible storage, both into a new database and in place.
package e2e

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/api"
	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/brand"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/test/e2e/testenv"
)

const (
	minioImageEnv     = "LEVELRAIL_E2E_MINIO_IMAGE"
	minioDefaultImage = "ghcr.io/coollabsio/minio:RELEASE.2025-10-15T17-29-55Z"
)

type proofEngine struct {
	engine  string
	version string
	creds   func() database.Option
	ready   func(ctx context.Context, t *testing.T, rt docker.Runtime, container string)
	sql     func(ctx context.Context, t *testing.T, rt docker.Runtime, container, sql string) string
	seed    []string
	// damage changes data and schema so an in place restore has something to undo.
	damage []string
	// fingerprint reports row counts, checksums and schema objects.
	fingerprint []string
}

func pgProofSQL(ctx context.Context, t *testing.T, rt docker.Runtime, container, sql string) string {
	t.Helper()
	script := `exec psql --no-password -X -At -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" "$POSTGRES_USER" -c "$1"`
	rc, err := rt.Exec(ctx, container, []string{"sh", "-c", script, "sh", sql})
	if err != nil {
		t.Fatalf("psql %q: %v", sql, err)
	}
	defer func() { _ = rc.Close() }()
	out, err := io.ReadAll(rc)
	if err != nil {
		t.Fatalf("psql %q: %v", sql, err)
	}
	return string(out)
}

func postgresProof() proofEngine {
	return proofEngine{
		engine: store.EnginePostgres, version: "16",
		creds: func() database.Option {
			return database.WithPostgresCredentials(&database.PostgresCredentials{Username: "leveltest", Password: "leveltestpass"})
		},
		ready: func(ctx context.Context, t *testing.T, rt docker.Runtime, c string) {
			waitReady(ctx, t, rt, c, []string{"sh", "-c", `exec psql -h 127.0.0.1 -U "$POSTGRES_USER" "$POSTGRES_USER" -c "SELECT 1"`}, 3*time.Minute)
		},
		sql: pgProofSQL,
		seed: []string{
			`CREATE TABLE items (id serial PRIMARY KEY, name text NOT NULL, payload bytea, note text, tags text[])`,
			`INSERT INTO items (name, payload, note, tags) SELECT U&'\65E5\672C \+01F600 ''q'' \\ ' || n, decode(md5(n::text) || '00ff', 'hex'), CASE WHEN n % 3 = 0 THEN NULL ELSE E'tab\there\nnewline ' || n END, ARRAY['a', n::text] FROM generate_series(1, 900) n`,
			`CREATE VIEW items_with_note AS SELECT id FROM items WHERE note IS NOT NULL`,
			`CREATE MATERIALIZED VIEW items_total AS SELECT count(*) AS n FROM items`,
			`CREATE TABLE audit (item_id int, at timestamptz DEFAULT now())`,
			`CREATE FUNCTION log_item() RETURNS trigger LANGUAGE plpgsql AS $f$ BEGIN INSERT INTO audit (item_id) VALUES (NEW.id); RETURN NEW; END $f$`,
			`CREATE TRIGGER items_audit AFTER UPDATE ON items FOR EACH ROW EXECUTE FUNCTION log_item()`,
			`UPDATE items SET name = name WHERE id <= 25`,
			`CREATE SCHEMA reporting`,
			`CREATE TABLE reporting.totals (k text PRIMARY KEY, v bigint REFERENCES public.items(id))`,
			`INSERT INTO reporting.totals VALUES ('first', 1), ('last', 900)`,
			`SELECT lo_from_bytea(424242, decode('00112233445566778899', 'hex'))`,
		},
		damage: []string{
			`DELETE FROM items WHERE id % 2 = 0 AND id <> 900`,
			`DROP VIEW items_with_note`,
			`CREATE TABLE junk (i int)`,
			`CREATE TABLE reporting.junk (i int)`,
			`UPDATE reporting.totals SET k = 'changed' WHERE v = 1`,
		},
		fingerprint: []string{
			`SELECT 'items', count(*), md5(string_agg(concat_ws('|', id, name, encode(payload, 'hex'), coalesce(note, '<null>'), tags::text), ';' ORDER BY id)) FROM public.items`,
			`SELECT 'audit', count(*), sum(item_id) FROM public.audit`,
			`SELECT 'totals', string_agg(k || '=' || v, ',' ORDER BY k) FROM reporting.totals`,
			`SELECT 'matview', n FROM public.items_total`,
			`SELECT 'seq', last_value FROM public.items_id_seq`,
			`SELECT 'relations', string_agg(n.nspname || '.' || c.relname || ':' || c.relkind::text, ',' ORDER BY n.nspname, c.relname) FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE n.nspname IN ('public', 'reporting')`,
			`SELECT 'triggers', string_agg(tgname, ',' ORDER BY tgname) FROM pg_trigger WHERE NOT tgisinternal`,
			`SELECT 'largeobject', encode(lo_get(424242), 'hex')`,
		},
	}
}

func mysqlFamilyProof(c mysqlFamilyCase) proofEngine {
	return proofEngine{
		engine: c.engine, version: c.version,
		creds: func() database.Option { return mysqlFamilyCreds(c) },
		ready: waitMySQLReady,
		sql:   mysqlSQL,
		seed: []string{
			`CREATE TABLE items (id INT AUTO_INCREMENT PRIMARY KEY, name VARCHAR(190) CHARACTER SET utf8mb4 NOT NULL, payload BLOB, note TEXT) DEFAULT CHARSET=utf8mb4`,
			`INSERT INTO items (name, payload, note) WITH RECURSIVE s(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM s WHERE n < 900) SELECT CONCAT(CONVERT(UNHEX('E697A5E69CACF09F988027715C') USING utf8mb4), n), CONCAT(UNHEX('00FF1A0D0A'), UNHEX(SHA2(n, 512))), IF(n % 3 = 0, NULL, CONCAT('line', CHAR(10), n)) FROM s`,
			`CREATE VIEW items_with_note AS SELECT id FROM items WHERE note IS NOT NULL`,
			`CREATE TABLE audit (item_id INT)`,
			`CREATE TRIGGER items_audit AFTER UPDATE ON items FOR EACH ROW INSERT INTO audit VALUES (NEW.id)`,
			`UPDATE items SET note = CONCAT('touched ', id) WHERE id <= 25`,
			`CREATE FUNCTION double_it(x INT) RETURNS INT DETERMINISTIC RETURN x * 2`,
			`CREATE PROCEDURE count_items() SELECT COUNT(*) FROM items`,
			`CREATE EVENT prune_audit ON SCHEDULE EVERY 1 DAY DO DELETE FROM audit WHERE item_id < 0`,
		},
		damage: []string{
			`DELETE FROM items WHERE id % 2 = 0`,
			`DROP VIEW items_with_note`,
			`DROP FUNCTION double_it`,
			`CREATE TABLE junk (i INT)`,
		},
		fingerprint: []string{
			`SELECT 'items', COUNT(*), SUM(CRC32(CONCAT_WS('|', id, HEX(name), HEX(payload), IFNULL(HEX(note), '<null>')))), BIT_XOR(CRC32(CONCAT(id, HEX(payload)))) FROM items`,
			`SELECT 'audit', COUNT(*), SUM(item_id) FROM audit`,
			`SELECT 'tables', TABLE_NAME, TABLE_TYPE FROM information_schema.TABLES WHERE TABLE_SCHEMA = DATABASE() ORDER BY TABLE_NAME`,
			`SELECT 'routine', ROUTINE_TYPE, ROUTINE_NAME FROM information_schema.ROUTINES WHERE ROUTINE_SCHEMA = DATABASE() ORDER BY ROUTINE_NAME`,
			`SELECT 'trigger', TRIGGER_NAME FROM information_schema.TRIGGERS WHERE TRIGGER_SCHEMA = DATABASE() ORDER BY TRIGGER_NAME`,
			`SELECT 'event', EVENT_NAME FROM information_schema.EVENTS WHERE EVENT_SCHEMA = DATABASE() ORDER BY EVENT_NAME`,
		},
	}
}

func (pe proofEngine) run(ctx context.Context, t *testing.T, rt docker.Runtime, container string, statements []string) string {
	t.Helper()
	var out strings.Builder
	for _, s := range statements {
		out.WriteString(pe.sql(ctx, t, rt, container, s))
	}
	return out.String()
}

// startMinIO runs a throwaway MinIO server; the image is overridable for mirrors.
func startMinIO(ctx context.Context, t *testing.T, rt docker.Runtime, name string, hostPort int) {
	t.Helper()
	image := os.Getenv(minioImageEnv)
	if image == "" {
		image = minioDefaultImage
	}
	id, err := rt.Create(ctx, docker.ContainerSpec{
		Name:    name,
		Image:   image,
		Command: []string{"minio", "server", "/data"},
		Env:     map[string]string{"MINIO_ROOT_USER": "minioadmin", "MINIO_ROOT_PASSWORD": "minioadmin"},
		Ports:   []docker.PortBinding{{ContainerPort: 9000, HostPort: hostPort, HostIP: "127.0.0.1"}},
	})
	if err != nil {
		t.Fatalf("create minio container: %v", err)
	}
	if err := rt.Start(ctx, id); err != nil {
		t.Fatalf("start minio container: %v", err)
	}
	url := fmt.Sprintf("http://127.0.0.1:%d/minio/health/ready", hostPort)
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := http.Get(url) //nolint:noctx,gosec // test helper, loopback-only
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatalf("minio %q never became ready", name)
}

func TestRestoreProof_Live_Postgres(t *testing.T) {
	testenv.RequireFullLive(t)
	runRestoreProof(t, postgresProof())
}

func TestRestoreProof_Live_MySQL(t *testing.T) {
	testenv.RequireFullLive(t)
	runRestoreProof(t, mysqlFamilyProof(mysqlFamilyCases[0]))
}

func TestRestoreProof_Live_MariaDB(t *testing.T) {
	testenv.RequireFullLive(t)
	runRestoreProof(t, mysqlFamilyProof(mysqlFamilyCases[1]))
}

func runRestoreProof(t *testing.T, pe proofEngine) {
	env := newLiveBuildEnv(t)
	rt := env.Runtime
	t.Setenv("APP_BACKUP_LOCAL_ROOT", t.TempDir())

	storages := []string{"local", "minio"}
	suffix := fmt.Sprintf("%d", time.Now().UnixNano()%1_000_000_000)
	srcName := "lr-e2e-rp-" + pe.engine + "-" + suffix
	srcC := "db-" + srcName
	minioName := "lr-e2e-rp-minio-" + suffix
	names := []string{srcName}
	for _, s := range storages {
		names = append(names, srcName+"-"+s)
	}
	t.Cleanup(func() {
		for _, n := range names {
			c := "db-" + n
			removeContainerAndVolumes(env.DockerCli, c, c+"-data", c+"-certs", c+"-wal-archive", c+"-binlog")
			_ = env.DockerCli.NetworkRemove(context.Background(), database.PrivateNetworkName(n))
		}
		removeContainerAndVolumes(env.DockerCli, minioName)
	})

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	defer cancel()

	minioPort := freePort(t)
	startMinIO(ctx, t, rt, minioName, minioPort)
	endpoint := fmt.Sprintf("http://127.0.0.1:%d", minioPort)
	createBucket(ctx, t, endpoint, "restore-proof")

	svcStore := openLiveStore(t)
	masterKey, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatalf("GenerateMasterKey() error = %v", err)
	}
	sm := secrets.NewManager(svcStore, masterKey)

	if err := svcStore.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: srcName, Engine: pe.engine, Version: pe.version}); err != nil {
		t.Fatalf("SaveDesiredDatabase() error = %v", err)
	}
	controllers := make([]reconcile.Controller, 0, len(names))
	for _, n := range names {
		controllers = append(controllers, database.New(n, svcStore, rt, pe.creds()))
	}
	engine := reconcile.NewEngine(discardTestLogger(), controllers...)
	engine.SetStore(svcStore)
	engineCtx, stop := context.WithCancel(ctx)
	defer stop()
	go func() { _ = engine.Run(engineCtx, nil, 2*time.Second) }()

	waitContainerRunningE2E(ctx, t, rt, srcC, 3*time.Minute)
	pe.ready(ctx, t, rt, srcC)
	pe.run(ctx, t, rt, srcC, pe.seed)
	want := pe.run(ctx, t, rt, srcC, pe.fingerprint)

	storage := backup.Routed{LocalRootFn: backup.ResolvedLocalRoot}
	restorer := &backup.ContainerRestorer{Runtime: rt}
	router := api.NewRouter(discardTestLogger(), &brand.Brand{Name: "E2E Test Platform", BinaryName: "e2e-test-platform"}, svcStore,
		api.WithBackupSecrets(sm),
		api.WithBackupRunner(&backup.Runner{Store: svcStore, Secrets: sm, Dumper: &backup.ContainerDumper{Runtime: rt}, Uploader: storage}),
		api.WithBackupVerifier(&backup.VerifyRunner{Store: svcStore, Secrets: sm, Downloader: storage}),
		api.WithRestoreRunner(&backup.RestoreRunner{Store: svcStore, Secrets: sm, Downloader: storage, Restorer: restorer}),
		api.WithCloneRestoreRunner(&backup.CloneRestoreRunner{Store: svcStore, Secrets: sm, Downloader: storage, Restorer: restorer, PollInterval: 500 * time.Millisecond}),
	)
	ts := newE2ETestServer(t, router)
	// Wired as the control plane does it, so a drill reads every target kind.
	drills := &backup.DrillRunner{
		Store: svcStore, Secrets: sm, Downloader: storage, Prober: storage,
		Runtime: rt, DBRestorer: restorer, ImageFor: database.ImageRef,
		DBInfo: func(context.Context, string) (string, string, error) { return pe.engine, pe.version, nil },
	}
	if err := api.BootstrapAdmin(ctx, svcStore, e2eMySQLAdminUsername, e2eMySQLAdminPassword); err != nil {
		t.Fatalf("BootstrapAdmin() error = %v", err)
	}
	client := loginE2EClient(t, ts.URL, e2eMySQLAdminUsername, e2eMySQLAdminPassword)
	base := ts.URL + "/api/v1/databases/" + srcName

	targets := map[string]string{
		"local": `{"name":"local-proof","provider":"local","bucket":"restore-proof"}`,
		"minio": fmt.Sprintf(`{"name":"minio-proof","provider":"custom","endpoint":%q,"region":"us-east-1","bucket":"restore-proof","access_key_id":"minioadmin","secret_access_key":"minioadmin"}`, endpoint),
	}
	var lastBackupID string
	for _, s := range storages {
		status, body := postJSON(t, client, ts.URL+"/api/v1/backup-targets", targets[s])
		if status != http.StatusCreated && status != http.StatusOK {
			t.Fatalf("%s: create backup target: status = %d, body = %s", s, status, body)
		}
		targetID := jsonID(t, body)

		status, body = postJSON(t, client, base+"/backups", `{"target_id":"`+targetID+`"}`)
		if status != http.StatusAccepted {
			t.Fatalf("%s: trigger backup: status = %d, body = %s", s, status, body)
		}
		lastBackupID = jsonID(t, body)
		waitHistoryStatus(t, client, base+"/backups", lastBackupID, s+" backup", 3*time.Minute)

		status, body = postJSON(t, client, base+"/backups/"+lastBackupID+"/verify", ``)
		if status != http.StatusAccepted {
			t.Fatalf("%s: verify backup: status = %d, body = %s", s, status, body)
		}
		waitHistoryStatus(t, client, base+"/backups/"+lastBackupID+"/verifications", jsonID(t, body), s+" verification", 2*time.Minute)

		d, err := drills.RunDrill(ctx, "bkd-"+suffix+"-"+s, lastBackupID, store.DrillTriggerManual)
		if err != nil || d.Status != store.DrillStatusPassed || !d.RestoreOK || !d.ContentOK {
			t.Errorf("%s: restore drill: %v %+v", s, err, d)
		}

		newName := srcName + "-" + s
		status, body = postJSON(t, client, base+"/restore-as-new", fmt.Sprintf(`{"backup_id":%q,"new_name":%q}`, lastBackupID, newName))
		if status != http.StatusAccepted {
			t.Fatalf("%s: restore as new: status = %d, body = %s", s, status, body)
		}
		waitHistoryStatus(t, client, base+"/clone-restores", jsonID(t, body), s+" clone restore", 6*time.Minute)

		if got := pe.run(ctx, t, rt, "db-"+newName, pe.fingerprint); got != want {
			t.Errorf("%s: restore into a new database differs from the source\n got: %s\nwant: %s", s, got, want)
		}
	}

	pe.run(ctx, t, rt, srcC, pe.damage)
	status, body := postJSON(t, client, base+"/restore", fmt.Sprintf(`{"backup_id":%q}`, lastBackupID))
	if status != http.StatusAccepted {
		t.Fatalf("in place restore: status = %d, body = %s", status, body)
	}
	waitHistoryStatus(t, client, base+"/restores", jsonID(t, body), "in place restore", 4*time.Minute)
	if got := pe.run(ctx, t, rt, srcC, pe.fingerprint); got != want {
		t.Errorf("in place restore differs from the backed up data\n got: %s\nwant: %s", got, want)
	}
}
