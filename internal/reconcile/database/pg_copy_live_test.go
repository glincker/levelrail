package database

import (
	"context"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/dockertest"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/store"
)

// otherNode stands in for a second host: it shifts host ports so both fit one daemon.
type otherNode struct{ *docker.Client }

func (o otherNode) Create(ctx context.Context, spec docker.ContainerSpec) (string, error) {
	ports := append([]docker.PortBinding(nil), spec.Ports...)
	for i := range ports {
		ports[i].HostPort++
	}
	spec.Ports = ports
	return o.Client.Create(ctx, spec)
}

// noReplicationRule makes the seed fail by withholding the pg_hba rule.
type noReplicationRule struct{ *docker.Client }

func (n noReplicationRule) ExecWithInput(ctx context.Context, id string, cmd []string, stdin io.Reader) (io.ReadCloser, error) {
	if strings.Contains(strings.Join(cmd, " "), "echo changed") {
		return io.NopCloser(strings.NewReader("")), nil
	}
	return n.Client.ExecWithInput(ctx, id, cmd, stdin)
}

// natSource widens the /32 rule: Docker Desktop NATs the copy's source address.
type natSource struct {
	*docker.Client
	ip   string
	seen *bool
}

func (n natSource) ExecWithInput(ctx context.Context, id string, cmd []string, stdin io.Reader) (io.ReadCloser, error) {
	cmd = append([]string(nil), cmd...)
	for i := range cmd {
		if strings.Contains(cmd[i], " "+n.ip+"/32 ") {
			*n.seen = true
			cmd[i] = strings.ReplaceAll(cmd[i], " "+n.ip+"/32 ", " 0.0.0.0/0 ")
		}
	}
	return n.Client.ExecWithInput(ctx, id, cmd, stdin)
}

func lanIP(t *testing.T) string {
	t.Helper()
	conn, err := net.Dial("udp", "192.0.2.1:9")
	if err != nil {
		t.Skipf("no routable address: %v", err)
	}
	defer func() { _ = conn.Close() }()
	return conn.LocalAddr().(*net.UDPAddr).IP.String()
}

func TestCopyController_Postgres_Live(t *testing.T) {
	dockertest.SkipIfShort(t)
	t.Run("plain", func(t *testing.T) { runCopyLive(t, "16-alpine", nil) })
	t.Run("tls", func(t *testing.T) {
		cert, key, err := GenerateSelfSignedCert(containerName("lrtest-copydb"))
		if err != nil {
			t.Fatal(err)
		}
		runCopyLive(t, "16", &TLSMaterial{CertPEM: cert, KeyPEM: key})
	})
}

func runCopyLive(t *testing.T, version string, tlsMaterial *TLSMaterial) {
	t.Helper()
	rt, raw := setupLiveDockerTest(t)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	const name, node, zone = "lrtest-copydb", "node-b", "zone-b"
	names := namesForCopy(name, zone)
	cleanup := func() {
		bg := context.Background()
		for _, c := range []string{containerName(name), names.container, names.seed, names.seed + "-probe", names.seed + "-auth"} {
			if s, err := rt.InspectByName(bg, c); err == nil && s != nil {
				_ = rt.Remove(bg, s.ID, true)
			}
		}
		for _, v := range []string{names.data, names.certs, names.auth, dataVolumeName(name), walArchiveVolumeName(name), certsVolumeName(name)} {
			_ = raw.VolumeRemove(bg, v, true)
		}
		_ = rt.RemoveNetwork(bg, names.network)
	}
	cleanup()
	t.Cleanup(cleanup)

	db := openLiveStore(t)
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: name, Engine: store.EnginePostgres, Version: version}); err != nil {
		t.Fatal(err)
	}
	ip := lanIP(t)
	endpoints := fixedEndpoints{"": ip, node: ip}
	if _, err := db.EnsureDatabaseMeshPort(ctx, name, 25611, 25611); err != nil {
		t.Fatal(err)
	}
	primaryCtl := New(name, db, rt, WithPostgresCredentials(&PostgresCredentials{Username: name, Password: "test-only-pw"}),
		WithMeshEndpoint(endpoints, db), WithTLS(tlsMaterial))
	if _, err := primaryCtl.Reconcile(ctx); err != nil {
		t.Fatalf("primary Reconcile() error = %v", err)
	}
	primary, err := rt.InspectByName(ctx, containerName(name))
	if err != nil || primary == nil {
		t.Fatalf("primary missing: %v", err)
	}
	sqlOn := func(id, sql string) (string, error) {
		return execOutput(ctx, rt, id, copyPsql, sql+"\n")
	}
	eventually(ctx, t, "primary accepts writes", func() bool {
		_, err := sqlOn(primary.ID, "CREATE TABLE IF NOT EXISTS t (v int);")
		return err == nil
	})
	if _, err := sqlOn(primary.ID, "INSERT INTO t VALUES (1);"); err != nil {
		t.Fatal(err)
	}

	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	cfg := CopyConfig{
		Database: name, NodeID: node, Zone: zone, Store: db, Runtime: otherNode{rt}, Primary: rt,
		Endpoints: endpoints, Secrets: secrets.NewManager(db, mk), TLS: tlsMaterial,
		MaxLagSeconds:   func(context.Context) int { return 30 },
		SlotMaxWALMB:    func(context.Context) int { return 512 },
		SlotFreePercent: func(context.Context) int { return 50 },
	}
	sawRule := false
	cfg.Primary = natSource{Client: rt, ip: ip, seen: &sawRule}
	row := func() *store.DatabaseCopy {
		rows, err := db.ListDatabaseCopies(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		for i := range rows {
			if rows[i].NodeID == node {
				return &rows[i]
			}
		}
		return nil
	}
	slots := func() string {
		out, err := sqlOn(primary.ID, "SELECT count(*) FROM pg_replication_slots;")
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(out)
	}
	drive := func(ctl *CopyController, what string, done func() bool) {
		eventually(ctx, t, what, func() bool {
			if _, err := ctl.Reconcile(ctx); err != nil {
				t.Logf("reconcile: %v", err)
			}
			if r := row(); r != nil {
				t.Logf("state %s %s", r.State, r.Message)
			}
			return done()
		})
	}
	add := func() {
		if err := db.AddDatabaseCopy(ctx, name, "zone-a", node, zone); err != nil {
			t.Fatal(err)
		}
	}
	remove := func(ctl *CopyController) {
		if err := db.RequestDatabaseCopyRemoval(ctx, name, node, false); err != nil {
			t.Fatal(err)
		}
		drive(ctl, "copy removed", func() bool { return row() == nil })
	}

	// A failed seed cleans up after itself and leaves the primary alone.
	failing := cfg
	failing.Primary = noReplicationRule{rt}
	add()
	bad := NewCopyController(failing)
	drive(bad, "seed fails", func() bool { return row().State == store.DatabaseCopySeedingFailed })
	if s, _ := rt.InspectByName(ctx, names.seed); s != nil {
		t.Errorf("seed container left behind")
	}
	if _, err := raw.VolumeInspect(ctx, names.data); err == nil {
		t.Errorf("partial volume left behind")
	}
	if got := slots(); got != "0" {
		t.Errorf("slots after failed seed = %s", got)
	}
	if s, err := rt.InspectByName(ctx, containerName(name)); err != nil || s == nil || s.ID != primary.ID || !s.Running {
		t.Errorf("primary was touched by a failed seed")
	}
	remove(NewCopyController(cfg))

	add()
	ctl := NewCopyController(cfg)
	drive(ctl, "copy streams", func() bool { return row().State == store.DatabaseCopyStreaming })
	replica, err := rt.InspectByName(ctx, names.container)
	if err != nil || replica == nil {
		t.Fatalf("replica missing: %v", err)
	}
	for _, p := range replica.Ports {
		if p.HostPort != 0 && p.HostIP != ip {
			t.Errorf("replica bound to %q, want the mesh address only", p.HostIP)
		}
	}
	if _, err := sqlOn(primary.ID, "INSERT INTO t VALUES (2);"); err != nil {
		t.Fatal(err)
	}
	eventually(ctx, t, "row reaches the copy", func() bool {
		out, err := sqlOn(replica.ID, "SELECT count(*) FROM t;")
		return err == nil && strings.TrimSpace(out) == "2"
	})
	if _, err := sqlOn(replica.ID, "INSERT INTO t VALUES (3);"); err == nil {
		t.Errorf("the copy accepted a write")
	}
	if !sawRule {
		t.Errorf("the replication rule did not name the copy node's address")
	}
	if inspected, err := raw.ContainerInspect(ctx, replica.ID); err != nil || strings.Contains(strings.Join(inspected.Config.Env, " "), "PGPASSWORD") {
		t.Errorf("replica env carries a password or cannot be read: %v", err)
	}
	if mode, err := execOutput(ctx, rt, replica.ID, []string{"stat", "-c", "%a %U", copyPassfile}, ""); err != nil || strings.TrimSpace(mode) != "600 postgres" {
		t.Errorf("passfile = %q %v", mode, err)
	}
	readPassword, err := cfg.Secrets.Resolve(ctx, name, CopyReadSecretKey)
	if err != nil {
		t.Fatal(err)
	}
	// Over the container's own address, where pg_hba asks for the password.
	asReader := func(id, sql string) (string, error) {
		script := `read -r PGPASSWORD; export PGPASSWORD; exec psql -X -q -t -v ON_ERROR_STOP=1 -h "$(hostname -i | awk '{print $1}')" ` +
			map[bool]string{true: `"sslmode=require dbname=` + name + ` user=lr_read"`, false: `-U lr_read ` + name}[tlsMaterial != nil] + ` -c "` + sql + `"`
		return execOutput(ctx, rt, id, []string{"sh", "-c", script}, readPassword+"\n")
	}
	if out, err := asReader(replica.ID, "SELECT count(*) FROM t"); err != nil || strings.TrimSpace(out) != "2" {
		t.Errorf("read login cannot read the copy: %q %v", out, err)
	}
	if _, err := asReader(replica.ID, "SELECT pg_promote()"); err == nil {
		t.Errorf("read login could promote the copy")
	}
	if _, err := asReader(primary.ID, "SET default_transaction_read_only = off; INSERT INTO t VALUES (9)"); err == nil {
		t.Errorf("read login could write on the primary")
	}
	if got, err := sqlOn(primary.ID, "SHOW max_slot_wal_keep_size;"); err != nil || strings.TrimSpace(got) != "512MB" {
		t.Errorf("slot cap = %q %v", got, err)
	}

	if tlsMaterial != nil {
		out, err := sqlOn(primary.ID, "SELECT s.ssl FROM pg_stat_ssl s JOIN pg_stat_replication r ON r.pid = s.pid;")
		if err != nil || strings.TrimSpace(out) != "t" {
			t.Errorf("replication connection is not encrypted: %q %v", out, err)
		}
	}

	remove(ctl)
	if got := slots(); got != "0" {
		t.Errorf("slots after removal = %s", got)
	}
	roles, err := sqlOn(primary.ID, "SELECT count(*) FROM pg_roles WHERE rolname LIKE 'lr_repl_%';")
	if err != nil || strings.TrimSpace(roles) != "0" {
		t.Errorf("replication roles left = %q err %v", roles, err)
	}
	if got, err := sqlOn(primary.ID, "SELECT count(*) FROM pg_roles WHERE rolname = 'lr_read';"); err != nil || strings.TrimSpace(got) != "0" {
		t.Errorf("read login left = %q err %v", got, err)
	}
	if got, err := sqlOn(primary.ID, "SHOW max_slot_wal_keep_size;"); err != nil || strings.TrimSpace(got) != "-1" {
		t.Errorf("slot cap not reset = %q %v", got, err)
	}
	if left, err := cfg.Secrets.Exists(ctx, name, CopyReadSecretKey); err != nil || left {
		t.Errorf("read secret left = %v %v", left, err)
	}
	if s, _ := rt.InspectByName(ctx, names.container); s != nil {
		t.Errorf("replica container left behind")
	}
}

func eventually(ctx context.Context, t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for !ok() {
		if time.Now().After(deadline) || ctx.Err() != nil {
			t.Fatalf("timed out waiting until %s", what)
		}
		time.Sleep(time.Second)
	}
}
