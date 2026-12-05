package api

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/glincker/levelrail/internal/dbaudit"
	"github.com/glincker/levelrail/internal/dbauthz"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/store"
)

// echoOnEnginePort listens on the first free engine port, since the tunnel always dials the engine's own.
func echoOnEnginePort(t *testing.T) string {
	t.Helper()
	for _, engine := range []string{store.EnginePostgres, store.EngineRedis, store.EngineMySQL, store.EngineMongoDB} {
		port, _ := database.ContainerPort(engine)
		ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:"+strconv.Itoa(port))
		if err != nil {
			continue
		}
		t.Cleanup(func() { _ = ln.Close() })
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				go func() { defer func() { _ = c.Close() }(); _, _ = io.Copy(c, c) }()
			}
		}()
		return engine
	}
	t.Skip("every engine port is in use on this machine")
	return ""
}

func TestDatabaseTunnel_RelaysThroughAuditedRouteOnRealServer(t *testing.T) {
	engine := echoOnEnginePort(t)
	rt, db, fake := newViewerTestRouter(t, engine)
	fake.inspectState = &docker.ContainerState{ID: "c1", Running: true, Networks: []docker.ContainerNetwork{{Name: "bridge", IPAddress: "127.0.0.1"}}}
	w := dbaudit.New(db, auditTestSettings{}, dbaudit.Options{FlushInterval: time.Hour})
	rt.WithDatabaseAudit(w)
	cookie := loginTestSession(t, rt, db)
	srv := httptest.NewServer(rt.Handler())
	t.Cleanup(srv.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/api/v1/databases/main/tunnel", &websocket.DialOptions{HTTPHeader: http.Header{"Cookie": {cookie.String()}}})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	conn := websocket.NetConn(ctx, ws, websocket.MessageBinary)
	if _, err := conn.Write([]byte("ping")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(conn, buf); err != nil || string(buf) != "ping" {
		t.Fatalf("echo = %q, %v", buf, err)
	}
	_ = conn.Close()

	// The statement row is written when the handler returns, after the close.
	for {
		w.Flush(ctx)
		rows, _, err := db.ListDatabaseStatementAudits(ctx, store.DatabaseStatementAuditFilter{DatabaseName: "main"})
		if err != nil {
			t.Fatalf("tunnel audit row: %v", err)
		}
		if len(rows) == 1 {
			if rows[0].Action != string(dbauthz.ActionAdmin) || rows[0].OpKind != "tunnel" || rows[0].Outcome != dbaudit.OutcomeOK {
				t.Fatalf("audit row = %+v", rows[0])
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestDatabaseAuditStoresEveryAction(t *testing.T) {
	db := openTestDB(t)
	w := dbaudit.New(db, auditTestSettings{}, dbaudit.Options{FlushInterval: time.Hour})
	for _, a := range dbauthz.Actions {
		w.Record(context.Background(), dbaudit.Event{At: time.Now(), DatabaseName: "main", Action: string(auditStoredAction(a)), Outcome: dbaudit.OutcomeOK})
	}
	w.Flush(context.Background())
	rows, _, err := db.ListDatabaseStatementAudits(context.Background(), store.DatabaseStatementAuditFilter{DatabaseName: "main", Limit: 100})
	if err != nil || len(rows) != len(dbauthz.Actions) {
		t.Fatalf("stored %d of %d actions: %v", len(rows), len(dbauthz.Actions), err)
	}
}
