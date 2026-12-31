package api

import (
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/store"
)

func TestAppQueueRetryPassesDatabaseCA(t *testing.T) {
	const name, ca, key = "cache", "-----BEGIN CERTIFICATE-----\nzzca\n-----END CERTIFICATE-----\n", "zzprivatekey"
	setter := &fakeSecretSetter{
		existsValues:  map[string]bool{name + "/" + database.TLSCertEnvKey: true},
		resolveValues: map[string]string{name + "/" + database.TLSCertEnvKey: ca, name + "/" + database.TLSKeyEnvKey: key},
	}
	rt, db := newTestRouterWithSecrets(t, setter)
	cookie := loginTestSession(t, rt, db)
	ctx := t.Context()
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: name, Engine: store.EngineRedis, Version: "7"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{
		Name: "web", Image: "web:1", Port: 80,
		DatabaseEnv: map[string]store.DatabaseEnvRef{"REDIS_URL": {Database: name, Field: "url"}},
	}); err != nil {
		t.Fatal(err)
	}
	eng := &fakeOneShotEngine{started: make(chan store.ScheduledTask, 1), finish: make(chan struct{})}
	close(eng.finish)
	rt.scheduledTaskRunner = eng

	post := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/queues/cache/emails/retry", body))
		return rec
	}

	preview := post(`{"all":true,"preview":true}`)
	if preview.Code != http.StatusOK || strings.Contains(preview.Body.String(), "zzca") {
		t.Fatalf("preview = %d %s", preview.Code, preview.Body.String())
	}
	run := post(`{"all":true}`)
	if run.Code != http.StatusAccepted || strings.Contains(run.Body.String(), "zzca") {
		t.Fatalf("run = %d %s", run.Code, run.Body.String())
	}
	task := <-eng.started
	if task.ExtraEnv[queueRetryCAEnv] != ca || task.ExtraEnv[queueRetryTLSNameEnv] != database.ContainerName(name) {
		t.Fatalf("job env = %v", task.ExtraEnv)
	}
	for _, v := range task.ExtraEnv {
		if strings.Contains(v, key) {
			t.Fatal("the private key reached the job")
		}
	}
	entries, err := db.ListAuditEntries(ctx, 50, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.Contains(e.Detail, "zzca") {
			t.Fatalf("audit detail holds the certificate: %s", e.Detail)
		}
	}
}

// The script must verify a managed database's self signed certificate, even behind another host name.
func TestQueueRetryScriptVerifiesDatabaseCertificate(t *testing.T) {
	t.Parallel()
	_, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	const certName = "levelrail-db-cache"
	certPEM, keyPEM, err := database.GenerateSelfSignedCert(certName)
	if err != nil {
		t.Fatal(err)
	}
	otherPEM, _, err := database.GenerateSelfSignedCert(certName)
	if err != nil {
		t.Fatal(err)
	}
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{pair}, MinVersion: tls.VersionTLS12})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer func() { _ = c.Close() }()
				_ = c.(*tls.Conn).Handshake()
				_, _ = c.Read(make([]byte, 1))
			}(conn)
		}
	}()

	// A stand-in bullmq that only opens the connection the script asked for.
	dir := t.TempDir()
	stub := `const tls = require('tls');
exports.Queue = class {
  constructor(name, o) { this.c = o.connection; }
  on() {}
  waitUntilReady() {
    return new Promise((ok, no) => {
      const s = tls.connect({ host: this.c.host, port: this.c.port, ...this.c.tls }, () => { s.end(); ok(); });
      s.on('error', no);
    });
  }
  getFailed() { return Promise.resolve([]); }
};`
	mod := filepath.Join(dir, "node_modules", "bullmq")
	if err := os.MkdirAll(mod, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mod, "index.js"), []byte(stub), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct{ name, ca, want string }{
		{"own certificate", string(certPEM), "nothing_failed"},
		{"no certificate", "", "connect_failed"},
		{"another certificate", string(otherPEM), "connect_failed"},
	} {
		cmd := exec.CommandContext(t.Context(), "node", "-e", queueRetryScript, "--", "all", "bull", "emails", "", "10", "REDIS_URL", "", "", "", "")
		cmd.Dir = dir
		cmd.Env = []string{"REDIS_URL=rediss://" + ln.Addr().String(), queueRetryCAEnv + "=" + tt.ca, queueRetryTLSNameEnv + "=" + certName}
		out, _ := cmd.Output()
		if !strings.Contains(string(out), `"result":"`+tt.want+`"`) {
			t.Errorf("%s: output = %s, want %s", tt.name, out, tt.want)
		}
	}
}
