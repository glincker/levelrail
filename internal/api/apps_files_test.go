package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

const (
	rwNewFile = "/etc/new.conf"
	rwOldFile = "/etc/old.conf"
)

// restartingWrite is one route that stores a change and then restarts the app.
type restartingWrite struct {
	name, method, target, body string
	okStatus                   int
	stored                     string
}

func restartingWrites() []restartingWrite {
	return []restartingWrite{
		{"put file", http.MethodPut, "/api/v1/apps/web/files?apply=restart", `{"path":"` + rwNewFile + `","content":"a=1","mode":"0644","secret":true}`, http.StatusOK, "the file was saved"},
		{"delete file", http.MethodDelete, "/api/v1/apps/web/files?apply=restart&path=" + rwOldFile, "", http.StatusNoContent, "the file was deleted"},
		{"create stream", http.MethodPost, "/api/v1/apps/web/streams", `{"container_port":5433,"host_port":15433}`, http.StatusCreated, "the stream was saved"},
		{"delete stream", http.MethodDelete, "/api/v1/apps/web/streams/stream_old", "", http.StatusNoContent, "the stream was deleted"},
	}
}

func newRestartingWriteRouter(t *testing.T) (*Router, *store.DB, *http.Cookie) {
	t.Helper()
	rt, db, cookie := newTimelineRouter(t)
	ctx := context.Background()
	old := store.ServiceFile{Path: rwOldFile, Mode: "0644", Content: "b=1", Hash: store.FileContentHash("web", rwOldFile, "b=1")}
	if err := db.UpdateServiceFiles(ctx, "web", []store.ServiceFile{old}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveAppStream(ctx, store.AppStream{ID: "stream_old", ServiceName: "web", ContainerPort: 5432, HostPort: 15432, Protocol: store.AppStreamProtocolTCP, CreatedAt: "2026-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	return rt, db, cookie
}

// rwUnchanged reports whether files, secrets and streams are still exactly what the seed stored.
func rwUnchanged(t *testing.T, db *store.DB) bool {
	t.Helper()
	ctx := context.Background()
	svc, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	streams, err := db.ListAppStreamsForService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	hasSecret, err := db.HasSecretValue(ctx, "web", store.FileSecretKey(rwNewFile))
	if err != nil {
		t.Fatal(err)
	}
	return !hasSecret && len(svc.Files) == 1 && svc.Files[0].Path == rwOldFile && len(streams) == 1 && streams[0].ID == "stream_old"
}

// rwRestarts returns the nonce and how many restart attempts and restart events web has.
func rwRestarts(t *testing.T, db *store.DB) (nonce string, attempts, events int) {
	t.Helper()
	ctx := context.Background()
	svc, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := db.ListDeployAttempts(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range rows {
		if a.Source == store.DeployAttemptSourceRestart {
			attempts++
		}
	}
	evs, err := db.ListAppEvents(ctx, "web", nil, time.Time{}, []string{store.AppEventRestart}, 0)
	if err != nil {
		t.Fatal(err)
	}
	return svc.RestartNonce, attempts, len(evs)
}

func moveToOfflineNode(ctx context.Context, db *store.DB, app string) error {
	if err := db.SaveNode(ctx, store.Node{ID: "node-b", Name: "worker-b", Status: store.NodeStatusOffline, Schedulable: true}); err != nil {
		return err
	}
	if err := db.UpdateNodeStatus(ctx, "node-b", store.NodeStatusOffline); err != nil {
		return err
	}
	return db.UpdateServiceNode(ctx, app, "node-b")
}

func rwServe(t *testing.T, rt *Router, cookie *http.Cookie, c restartingWrite) *httptest.ResponseRecorder {
	t.Helper()
	return serve(rt, authedRequest(t, cookie, c.method, c.target, c.body))
}

func TestRestartingWriteRefusedStoresNothing(t *testing.T) {
	states := []struct {
		name     string
		set      func(ctx context.Context, db *store.DB) error
		want     int
		wantText string
	}{
		{"locked", func(ctx context.Context, db *store.DB) error {
			return db.SetAppProtection(ctx, "web", "demo week", "admin")
		}, http.StatusLocked, "demo week"},
		{"stopped", func(ctx context.Context, db *store.DB) error {
			return db.UpdateServiceSuspended(ctx, "web", true)
		}, http.StatusConflict, "app is stopped"},
		{"offline", func(ctx context.Context, db *store.DB) error {
			return moveToOfflineNode(ctx, db, "web")
		}, http.StatusConflict, errCodeNodeOffline},
	}
	for _, st := range states {
		for _, c := range restartingWrites() {
			if st.name == "stopped" && strings.Contains(c.target, "/streams") {
				continue // allowed, see TestStreamWriteOnStoppedAppStaysStopped
			}
			t.Run(st.name+"/"+c.name, func(t *testing.T) {
				rt, db, cookie := newRestartingWriteRouter(t)
				if err := st.set(context.Background(), db); err != nil {
					t.Fatal(err)
				}
				rec := rwServe(t, rt, cookie, c)
				if rec.Code != st.want || !strings.Contains(rec.Body.String(), st.wantText) {
					t.Fatalf("got %d %s, want %d with %q", rec.Code, rec.Body.String(), st.want, st.wantText)
				}
				if !rwUnchanged(t, db) {
					t.Error("a refused request stored its change")
				}
				if nonce, attempts, events := rwRestarts(t, db); nonce != "" || attempts != 0 || events != 0 {
					t.Errorf("a refused request restarted the app: nonce %q, %d attempts, %d events", nonce, attempts, events)
				}
			})
		}
	}
}

func TestRestartingWriteRecordsTheRestart(t *testing.T) {
	for _, c := range restartingWrites() {
		t.Run(c.name, func(t *testing.T) {
			rt, db, cookie := newRestartingWriteRouter(t)
			if rec := rwServe(t, rt, cookie, c); rec.Code != c.okStatus {
				t.Fatalf("got %d %s, want %d", rec.Code, rec.Body.String(), c.okStatus)
			}
			if rwUnchanged(t, db) {
				t.Error("the change was not stored")
			}
			if nonce, attempts, events := rwRestarts(t, db); nonce == "" || attempts != 1 || events != 1 {
				t.Errorf("nonce %q, %d attempts, %d events, want one recorded restart", nonce, attempts, events)
			}
		})
	}
}

func TestRestartingWriteReportsFailedRestart(t *testing.T) {
	for _, c := range restartingWrites() {
		t.Run(c.name, func(t *testing.T) {
			rt, db, cookie := newRestartingWriteRouter(t)
			rt.apps = failingRestartStore{db}
			rec := rwServe(t, rt, cookie, c)
			if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), c.stored) || !strings.Contains(rec.Body.String(), "could not be restarted") {
				t.Fatalf("got %d %s, want 500 saying %q", rec.Code, rec.Body.String(), c.stored)
			}
			if rwUnchanged(t, db) {
				t.Error("the answer says the change was stored, but it was not")
			}
			if _, attempts, events := rwRestarts(t, db); attempts != 0 || events != 0 {
				t.Errorf("a failed restart left %d attempts and %d events", attempts, events)
			}
		})
	}
}

func TestStreamWriteOnStoppedAppStaysStopped(t *testing.T) {
	for _, c := range restartingWrites()[2:] {
		t.Run(c.name, func(t *testing.T) {
			rt, db, cookie := newRestartingWriteRouter(t)
			ctx := context.Background()
			if err := db.UpdateServiceSuspended(ctx, "web", true); err != nil {
				t.Fatal(err)
			}
			if rec := rwServe(t, rt, cookie, c); rec.Code != c.okStatus {
				t.Fatalf("got %d %s, want %d", rec.Code, rec.Body.String(), c.okStatus)
			}
			if rwUnchanged(t, db) {
				t.Error("the change was not stored")
			}
			svc, err := db.GetDesiredService(ctx, "web")
			if err != nil {
				t.Fatal(err)
			}
			if !svc.Suspended {
				t.Error("the stream change started a stopped app")
			}
			if nonce, attempts, events := rwRestarts(t, db); nonce == "" || attempts != 0 || events != 0 {
				t.Errorf("want only a new nonce on a stopped app: nonce %q, %d attempts, %d events", nonce, attempts, events)
			}
		})
	}
}

func TestStreamWriteOnStoppedAppReportsFailedNonce(t *testing.T) {
	for _, c := range restartingWrites()[2:] {
		t.Run(c.name, func(t *testing.T) {
			rt, db, cookie := newRestartingWriteRouter(t)
			if err := db.UpdateServiceSuspended(context.Background(), "web", true); err != nil {
				t.Fatal(err)
			}
			rt.apps = failingRestartStore{db}
			rec := rwServe(t, rt, cookie, c)
			if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), c.stored) {
				t.Fatalf("got %d %s, want 500 saying %q", rec.Code, rec.Body.String(), c.stored)
			}
			if rwUnchanged(t, db) {
				t.Error("the answer says the change was stored, but it was not")
			}
		})
	}
}

func TestDeleteStreamWithoutLocalContainer(t *testing.T) {
	kinds := map[string]func(ctx context.Context, db *store.DB) error{
		"k8s": func(ctx context.Context, db *store.DB) error {
			return db.SetAppK8sTarget(ctx, store.AppK8sTarget{App: "web", Cluster: "c1", Namespace: "default"})
		},
		"static": func(ctx context.Context, db *store.DB) error {
			return db.SaveStaticSite(ctx, store.StaticSite{Name: "web", RootDir: "/srv/web"})
		},
	}
	for kind, set := range kinds {
		for _, locked := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/locked=%v", kind, locked), func(t *testing.T) {
				rt, db, cookie := newRestartingWriteRouter(t)
				ctx := context.Background()
				if err := set(ctx, db); err != nil {
					t.Fatal(err)
				}
				want := http.StatusNoContent
				if locked {
					want = http.StatusLocked
					if err := db.SetAppProtection(ctx, "web", "demo week", "admin"); err != nil {
						t.Fatal(err)
					}
				}
				if rec := rwServe(t, rt, cookie, restartingWrites()[3]); rec.Code != want {
					t.Fatalf("got %d %s, want %d", rec.Code, rec.Body.String(), want)
				}
				if rwUnchanged(t, db) != locked {
					t.Errorf("stream kept = %v, want %v", !locked, locked)
				}
				if nonce, attempts, events := rwRestarts(t, db); nonce != "" || attempts != 0 || events != 0 {
					t.Errorf("restarted an app without a container: nonce %q, %d attempts, %d events", nonce, attempts, events)
				}
			})
		}
	}
}

// A protected app keeps its files too: the next restart would bring a saved change live.
func TestFileWriteWithoutApplyIsRefusedOnLockedApp(t *testing.T) {
	for _, c := range restartingWrites()[:2] {
		t.Run(c.name, func(t *testing.T) {
			rt, db, cookie := newRestartingWriteRouter(t)
			if err := db.SetAppProtection(context.Background(), "web", "demo week", "admin"); err != nil {
				t.Fatal(err)
			}
			c.target = strings.Replace(c.target, "apply=restart", "", 1)
			if rec := rwServe(t, rt, cookie, c); rec.Code != http.StatusLocked {
				t.Fatalf("got %d %s, want 423", rec.Code, rec.Body.String())
			}
			if !rwUnchanged(t, db) {
				t.Error("the change was stored")
			}
			if nonce, attempts, events := rwRestarts(t, db); nonce != "" || attempts != 0 || events != 0 {
				t.Errorf("restarted: nonce %q, %d attempts, %d events", nonce, attempts, events)
			}
		})
	}
}
