package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestAppStreamRoutes_RequireAuth(t *testing.T) {
	rt, _, _ := newTimelineRouter(t)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/apps/web/streams", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
}

func TestHandleCreateAppStream_Success(t *testing.T) {
	rt, db, cookie := newTimelineRouter(t)

	before, err := db.GetDesiredService(context.Background(), "web")
	if err != nil {
		t.Fatal(err)
	}

	var got appStreamResource
	body := `{"container_port":5433,"host_port":15432}`
	if code := tlJSON(t, rt, cookie, http.MethodPost, "/api/v1/apps/web/streams", body, &got); code != http.StatusCreated {
		t.Fatalf("status = %d, want %d", code, http.StatusCreated)
	}
	if got.ID == "" || !strings.HasPrefix(got.ID, "stream_") {
		t.Errorf("ID = %q, want a stream_ prefix", got.ID)
	}
	if got.App != "web" || got.ContainerPort != 5433 || got.HostPort != 15432 || got.Protocol != "tcp" {
		t.Errorf("created stream = %+v, want app=web container_port=5433 host_port=15432 protocol=tcp", got)
	}

	// The owning service's RestartNonce was bumped so the next container
	// recreation picks up the new published port: see
	// handleCreateAppStream's own doc comment.
	after, err := db.GetDesiredService(context.Background(), "web")
	if err != nil {
		t.Fatal(err)
	}
	if after.RestartNonce == before.RestartNonce {
		t.Errorf("RestartNonce unchanged after creating a stream, want it bumped")
	}

	listed, err := db.ListAppStreamsForService(context.Background(), "web")
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].ID != got.ID {
		t.Errorf("ListAppStreamsForService() = %+v, want exactly the created stream", listed)
	}
}

func TestHandleCreateAppStream_AppNotFound(t *testing.T) {
	rt, _, cookie := newTimelineRouter(t)

	body := `{"container_port":5433,"host_port":15432}`
	if code := tlJSON(t, rt, cookie, http.MethodPost, "/api/v1/apps/missing/streams", body, nil); code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", code, http.StatusNotFound)
	}
}

func TestHandleCreateAppStream_InvalidPorts(t *testing.T) {
	rt, _, cookie := newTimelineRouter(t)

	tests := []string{
		`{"container_port":0,"host_port":15432}`,
		`{"container_port":5433,"host_port":0}`,
		`{"container_port":5433,"host_port":15432,"protocol":"udp"}`,
	}
	for _, body := range tests {
		if code := tlJSON(t, rt, cookie, http.MethodPost, "/api/v1/apps/web/streams", body, nil); code != http.StatusBadRequest {
			t.Errorf("body %q: status = %d, want %d", body, code, http.StatusBadRequest)
		}
	}
}

func TestHandleCreateAppStream_DuplicateHostPortConflict(t *testing.T) {
	rt, _, cookie := newTimelineRouter(t)

	if err := rt.apps.SaveDesiredService(context.Background(), store.DesiredService{Name: "redis", Image: "redis:7", Port: 6379}); err != nil {
		t.Fatal(err)
	}

	body := `{"container_port":5433,"host_port":15432}`
	if code := tlJSON(t, rt, cookie, http.MethodPost, "/api/v1/apps/web/streams", body, nil); code != http.StatusCreated {
		t.Fatalf("first create status = %d, want %d", code, http.StatusCreated)
	}

	collide := `{"container_port":6380,"host_port":15432}`
	if code := tlJSON(t, rt, cookie, http.MethodPost, "/api/v1/apps/redis/streams", collide, nil); code != http.StatusConflict {
		t.Fatalf("colliding host port status = %d, want %d", code, http.StatusConflict)
	}
}

func TestHandleListAppStreams(t *testing.T) {
	rt, _, cookie := newTimelineRouter(t)

	body := `{"container_port":5433,"host_port":15432}`
	if code := tlJSON(t, rt, cookie, http.MethodPost, "/api/v1/apps/web/streams", body, nil); code != http.StatusCreated {
		t.Fatalf("create status = %d, want %d", code, http.StatusCreated)
	}

	var got []appStreamResource
	if code := tlJSON(t, rt, cookie, http.MethodGet, "/api/v1/apps/web/streams", "", &got); code != http.StatusOK {
		t.Fatalf("list status = %d, want %d", code, http.StatusOK)
	}
	if len(got) != 1 || got[0].HostPort != 15432 {
		t.Fatalf("list = %+v, want exactly one stream on host port 15432", got)
	}
}

func TestHandleDeleteAppStream(t *testing.T) {
	rt, db, cookie := newTimelineRouter(t)

	var created appStreamResource
	body := `{"container_port":5433,"host_port":15432}`
	if code := tlJSON(t, rt, cookie, http.MethodPost, "/api/v1/apps/web/streams", body, &created); code != http.StatusCreated {
		t.Fatalf("create status = %d, want %d", code, http.StatusCreated)
	}

	if code := tlJSON(t, rt, cookie, http.MethodDelete, "/api/v1/apps/web/streams/"+created.ID, "", nil); code != http.StatusNoContent {
		t.Fatalf("delete status = %d, want %d", code, http.StatusNoContent)
	}

	listed, err := db.ListAppStreamsForService(context.Background(), "web")
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 0 {
		t.Errorf("ListAppStreamsForService() after delete = %+v, want none", listed)
	}

	if code := tlJSON(t, rt, cookie, http.MethodDelete, "/api/v1/apps/web/streams/"+created.ID, "", nil); code != http.StatusNotFound {
		t.Fatalf("second delete status = %d, want %d", code, http.StatusNotFound)
	}
}

// A stream ID belonging to another app must 404, not delete: the {name} segment scopes the delete.
func TestHandleDeleteAppStream_WrongApp404s(t *testing.T) {
	rt, _, cookie := newTimelineRouter(t)

	if err := rt.apps.SaveDesiredService(context.Background(), store.DesiredService{Name: "redis", Image: "redis:7", Port: 6379}); err != nil {
		t.Fatal(err)
	}

	var created appStreamResource
	body := `{"container_port":5433,"host_port":15432}`
	if code := tlJSON(t, rt, cookie, http.MethodPost, "/api/v1/apps/web/streams", body, &created); code != http.StatusCreated {
		t.Fatalf("create status = %d, want %d", code, http.StatusCreated)
	}

	if code := tlJSON(t, rt, cookie, http.MethodDelete, "/api/v1/apps/redis/streams/"+created.ID, "", nil); code != http.StatusNotFound {
		t.Fatalf("delete via wrong app status = %d, want %d", code, http.StatusNotFound)
	}
}

func TestHandleCreateAppStreamRefusesReservedPorts(t *testing.T) {
	t.Setenv(envFirewallSSHPorts, "2222")
	rt, _, cookie := newTimelineRouter(t)
	tests := []struct {
		hostPort string
		want     int
	}{
		{"80", http.StatusConflict},
		{"443", http.StatusConflict},
		{"8080", http.StatusConflict},
		{"9443", http.StatusConflict},
		{"2222", http.StatusConflict},
		{"15432", http.StatusCreated},
	}
	for _, tc := range tests {
		body := `{"container_port":5433,"host_port":` + tc.hostPort + `}`
		if code := tlJSON(t, rt, cookie, http.MethodPost, "/api/v1/apps/web/streams", body, nil); code != tc.want {
			t.Errorf("host_port %s = %d, want %d", tc.hostPort, code, tc.want)
		}
	}
}

func TestHandleCreateAppStreamRefusesHeldPorts(t *testing.T) {
	prev := hostListeningPorts
	hostListeningPorts = func() []int { return nil }
	t.Cleanup(func() { hostListeningPorts = prev })
	rt, db, cookie := newTimelineRouter(t)
	ctx := context.Background()
	pin := 15433
	for _, s := range []store.DesiredService{
		{Name: "pinned", Image: "i:1", Port: 80, HostPort: &pin},
		{Name: "published", Image: "i:1", Port: 80, PublishedPorts: []store.PublishedPort{{ContainerPort: 25, HostPort: 15434}}},
	} {
		if err := db.SaveDesiredService(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	seedRedisDatabaseForTest(t, db)
	if _, err := db.SetDatabasePublicAccess(ctx, "main", true, 15432, "private"); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveAppStream(ctx, store.AppStream{ID: "s1", ServiceName: "pinned", HostPort: 15435, ContainerPort: 9, Protocol: "tcp"}); err != nil {
		t.Fatal(err)
	}
	for port, holder := range map[string]string{"15432": "database main", "15433": "app pinned", "15434": "app published", "15435": "stream pinned"} {
		rec := apiDo(t, rt, cookie, http.MethodPost, "/api/v1/apps/web/streams", `{"container_port":9,"host_port":`+port+`}`)
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), holder) {
			t.Errorf("host_port %s = %d %s, want 409 naming %s", port, rec.Code, rec.Body.String(), holder)
		}
	}
}

func TestHandleCreateAppStreamHidesUnreadableHolder(t *testing.T) {
	prev := hostListeningPorts
	hostListeningPorts = func() []int { return nil }
	t.Cleanup(func() { hostListeningPorts = prev })
	f := newTeamFixture(t)
	if err := f.db.SaveAppStream(context.Background(), store.AppStream{ID: "s1", ServiceName: appB, HostPort: 15434, ContainerPort: 9, Protocol: "tcp"}); err != nil {
		t.Fatal(err)
	}
	rec := apiDo(t, f.rt, f.cookies[store.TeamRoleOwner], http.MethodPost, "/api/v1/apps/"+appA+"/streams", `{"container_port":9,"host_port":15434}`)
	if rec.Code != http.StatusConflict || strings.Contains(rec.Body.String(), appB) {
		t.Errorf("create = %d %s, want 409 without %s", rec.Code, rec.Body.String(), appB)
	}
}

type slowStreamList struct{ AppStreamStore }

// The delay widens the gap between check and save that the port lock has to cover.
func (s slowStreamList) ListAllAppStreams(ctx context.Context) ([]store.AppStream, error) {
	out, err := s.AppStreamStore.ListAllAppStreams(ctx)
	time.Sleep(50 * time.Millisecond)
	return out, err
}

func TestHandleCreateAppStreamConcurrentSamePort(t *testing.T) {
	rt, db, cookie := newTimelineRouter(t)
	if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: "redis", Image: "redis:7", Port: 6379}); err != nil {
		t.Fatal(err)
	}
	rt.appStreams = slowStreamList{rt.appStreams}
	codes := make(chan int, 2)
	for _, app := range []string{"web", "redis"} {
		req := authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/"+app+"/streams", `{"container_port":9,"host_port":15432}`)
		go func() { codes <- serve(rt, req).Code }()
	}
	got := []int{<-codes, <-codes}
	slices.Sort(got)
	if !slices.Equal(got, []int{http.StatusCreated, http.StatusConflict}) {
		t.Errorf("codes = %v, want one 201 and one 409", got)
	}
}

type lockProbeNudger struct {
	rt   *Router
	free []bool
}

func (n *lockProbeNudger) Nudge() {
	ok := n.rt.publishedPortsMu.TryLock()
	if ok {
		n.rt.publishedPortsMu.Unlock()
	}
	n.free = append(n.free, ok)
}

func TestHandleCreateAppStreamUnlocksBeforeRestart(t *testing.T) {
	rt, _, cookie := newTimelineRouter(t)
	probe := &lockProbeNudger{rt: rt}
	rt.reconcileNudger = probe
	if code := tlJSON(t, rt, cookie, http.MethodPost, "/api/v1/apps/web/streams", `{"container_port":9,"host_port":15432}`, nil); code != http.StatusCreated {
		t.Fatalf("status = %d, want %d", code, http.StatusCreated)
	}
	if len(probe.free) == 0 || slices.Contains(probe.free, false) {
		t.Errorf("lock free at restart = %v, want all true", probe.free)
	}
}
