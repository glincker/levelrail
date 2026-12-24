package backup

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/dockertest"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/store"
)

const mysqlUpgradeFixture = `
ALTER DATABASE CHARACTER SET latin1 COLLATE latin1_swedish_ci;
CREATE TABLE people (id INT PRIMARY KEY AUTO_INCREMENT, name VARCHAR(80) CHARACTER SET utf8mb4 NOT NULL, raw BLOB, KEY by_name (name)) DEFAULT CHARSET=utf8mb4;
CREATE TABLE log (id INT PRIMARY KEY AUTO_INCREMENT, person INT, FOREIGN KEY (person) REFERENCES people (id));
CREATE VIEW names AS SELECT name FROM people;
CREATE TRIGGER people_log AFTER INSERT ON people FOR EACH ROW INSERT INTO log (person) VALUES (NEW.id);
CREATE PROCEDURE bump() UPDATE people SET name = name;
CREATE EVENT grow ON SCHEDULE EVERY 1 SECOND DO INSERT INTO log (person) VALUES (NULL);
SET NAMES utf8mb4;
INSERT INTO people (name, raw) VALUES (CONCAT('Zo', _utf8mb4 0xC3AB, ' ', _utf8mb4 0xF09F9A80), 0x000A0D27FF), ('plain', NULL);
`

func TestMajorUpgradeMySQLFamily_Live(t *testing.T) {
	dockertest.SkipIfShort(t)
	rt, err := docker.NewClient()
	if err != nil {
		t.Skipf("no docker client: %v", err)
	}
	pingCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, err := rt.InspectByName(pingCtx, "levelrail-ping"); err != nil {
		t.Skipf("docker daemon not reachable: %v", err)
	}
	for _, tt := range []struct{ engine, from, to string }{
		{store.EngineMySQL, "8.0", "8.4"},
		{store.EngineMariaDB, "10.11", "11.4"},
	} {
		t.Run(tt.engine, func(t *testing.T) { runMySQLUpgradeLive(t, rt, tt.engine, tt.from, tt.to) })
	}
}

func runMySQLUpgradeLive(t *testing.T, rt *docker.Client, engine, from, to string) {
	ctx := context.Background()
	name := "lr_mup-live-" + engine
	container := database.ContainerName(name)
	snapshot := "db-" + name + "-data-pre" + majorLabel(from) + "-mulive"
	cleanup := func() {
		for _, c := range []string{container, "db-" + name + "-upgrade-src-mulive", "db-" + name + "-upgrade-dst-mulive"} {
			if st, err := rt.InspectByName(ctx, c); err == nil && st != nil {
				_ = rt.Remove(ctx, st.ID, true)
			}
		}
		for _, v := range []string{"db-" + name + "-data", snapshot} {
			_ = rt.RemoveVolume(ctx, v)
		}
	}
	cleanup()
	t.Cleanup(cleanup)

	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "levelrail.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: name, Engine: engine, Version: from}); err != nil {
		t.Fatal(err)
	}
	ctrl := database.New(name, db, rt,
		database.WithMySQLCredentials(&database.MySQLCredentials{Username: name, Password: "pw"}),
		database.WithMariaDBCredentials(&database.MariaDBCredentials{Username: name, Password: "pw"}))
	loopCtx, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for loopCtx.Err() == nil {
			_, _ = ctrl.Reconcile(loopCtx)
			_ = sleepCtx(loopCtx, 500*time.Millisecond)
		}
	}()
	t.Cleanup(func() { stop(); <-done })

	r := &MajorUpgradeRunner{
		Store: db, Runtime: rt, Secrets: fixedPassword{}, WorkDir: t.TempDir(), Wait: 3 * time.Minute, Poll: time.Second,
		Dumper: &ContainerDumper{Runtime: rt}, Restorer: &ContainerRestorer{Runtime: rt, Fences: db},
	}
	if err := r.waitContainerRunning(ctx, &upgradeRun{name: name, container: container, engine: engine}, from); err != nil {
		t.Fatal(err)
	}
	sql := func(q string) string {
		t.Helper()
		out, err := r.mysqlSQL(ctx, container, "pw", "USE `"+name+"`;\n"+q)
		if err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return out
	}
	sql(mysqlUpgradeFixture)

	sql("CREATE USER 'reporting'@'%' IDENTIFIED BY 'x';")
	if reasons, err := r.PreflightMajorUpgrade(ctx, name, to); err != nil || !strings.Contains(strings.Join(reasons, " "), "reporting@%") {
		t.Fatalf("preflight with another login = %v, %v", reasons, err)
	}
	sql("DROP USER 'reporting'@'%';")
	sql("ALTER TABLE log ADD COLUMN ratio FLOAT;")
	if reasons, err := r.PreflightMajorUpgrade(ctx, name, to); err != nil || !strings.Contains(strings.Join(reasons, " "), "FLOAT column log.ratio") {
		t.Fatalf("preflight with a FLOAT column = %v, %v", reasons, err)
	}
	sql("ALTER TABLE log MODIFY ratio DOUBLE;")
	if reasons, err := r.PreflightMajorUpgrade(ctx, name, to); err != nil || len(reasons) != 0 {
		t.Fatalf("clean preflight = %v, %v", reasons, err)
	}

	const content = "SELECT GROUP_CONCAT(HEX(name), ':', COALESCE(HEX(raw), '-') ORDER BY id) FROM people;"
	want := sql(content)
	if err := r.RunMajorUpgrade(ctx, "mu_live", name, to); err != nil {
		t.Fatal(err)
	}
	if v := sql("SELECT VERSION();"); !strings.HasPrefix(v, to+".") {
		t.Errorf("server version = %q, want %s", v, to)
	}
	if got := sql(content); got != want {
		t.Errorf("content = %q, want %q", got, want)
	}
	if got := sql("SELECT @@collation_database;"); got != "latin1_swedish_ci" {
		t.Errorf("schema collation = %q", got)
	}
	if got := sql("INSERT INTO people (name) VALUES ('new'); CALL bump(); SELECT COUNT(*) FROM names;"); got != "3" {
		t.Errorf("rows through the view = %q, want 3", got)
	}

	if err := r.Rollback(ctx, "mu_live"); err != nil {
		t.Fatal(err)
	}
	if v := sql("SELECT VERSION();"); !strings.HasPrefix(v, from+".") {
		t.Errorf("version after rollback = %q, want %s", v, from)
	}
	if got := sql(content); got != want {
		t.Errorf("content after rollback = %q, want %q", got, want)
	}
}
