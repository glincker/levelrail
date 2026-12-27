package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestPortSuggestionNextFree(t *testing.T) {
	tests := []struct {
		name string
		want int
		busy []int
		got  int
	}{
		{"free port is itself", 15432, nil, 15432},
		{"skips a run of taken ports", 15432, []int{15432, 15433}, 15434},
		{"none left", 65535, []int{65535}, 0},
	}
	for _, tc := range tests {
		busy := map[int]bool{}
		for _, p := range tc.busy {
			busy[p] = true
		}
		if got := nextFreePort(tc.want, busy); got != tc.got {
			t.Errorf("%s: nextFreePort(%d) = %d, want %d", tc.name, tc.want, got, tc.got)
		}
	}
}

func TestPortSuggestionOnRefusals(t *testing.T) {
	prev := hostListeningPorts
	hostListeningPorts = func() []int { return nil }
	t.Cleanup(func() { hostListeningPorts = prev })
	rt, db, cookie := newTimelineRouter(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "other", Image: "i:1", Port: 80, PublishedPorts: []store.PublishedPort{
		{ContainerPort: 25, HostPort: 15432}, {ContainerPort: 53, HostPort: 15433, Protocol: "udp"},
	}}); err != nil {
		t.Fatal(err)
	}
	seedRedisDatabaseForTest(t, db)
	for _, c := range []struct{ method, path, body string }{
		{http.MethodPost, "/api/v1/apps/web/streams", `{"container_port":9,"host_port":15432}`},
		{http.MethodPut, "/api/v1/databases/main/public-access", `{"port":15432}`},
		{http.MethodPut, "/api/v1/apps/web", `{"image":"nginx:1","port":80,"published_ports":[{"container_port":25,"host_port":15432}]}`},
	} {
		rec := apiDo(t, rt, cookie, c.method, c.path, c.body)
		var got portTakenResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("%s: decode %q: %v", c.path, rec.Body.String(), err)
		}
		if rec.Code != http.StatusConflict || got.SuggestedPort != 15434 {
			t.Errorf("%s = %d %s, want 409 suggesting 15434", c.path, rec.Code, rec.Body.String())
		}
	}
}
