package docker

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// newExternalEngine serves a stopped stack named immich that another tool created. The
// client has no instance label, so nothing but the external guard protects it.
func newExternalEngine(t *testing.T) (*Client, func() []string) {
	t.Helper()
	const labels = `{"com.docker.compose.project":"immich","com.docker.compose.service":"server"}`
	var mu sync.Mutex
	var changes []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			mu.Lock()
			changes = append(changes, r.Method+" "+r.URL.Path)
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/containers/json"):
			_, _ = io.WriteString(w, `[{"Id":"x1","Names":["/immich-server"],"State":"exited","Labels":`+labels+`}]`)
		case strings.HasSuffix(r.URL.Path, "/containers/x1/json"):
			_, _ = io.WriteString(w, `{"Id":"x1","Name":"/immich-server","State":{"Status":"exited"},"HostConfig":{},"Config":{"Labels":`+labels+`}}`)
		default:
			_, _ = io.WriteString(w, `{}`)
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv("DOCKER_HOST", "tcp://"+strings.TrimPrefix(srv.URL, "http://"))
	c, err := NewClient()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), changes...)
	}
}

func TestExternalContainersAreNeverChanged(t *testing.T) {
	c, changes := newExternalEngine(t)
	ctx := context.Background()
	c.SetExternalApps(func(context.Context) ([]ExternalApp, error) { return []ExternalApp{{Project: "immich"}}, nil })

	calls := map[string]func(context.Context) error{
		"remove":              func(ctx context.Context) error { return c.Remove(ctx, "x1", true) },
		"remove with volumes": func(ctx context.Context) error { return c.RemoveWithVolumes(ctx, "x1", true) },
		"start":               func(ctx context.Context) error { return c.Start(ctx, "x1") },
		"stop":                func(ctx context.Context) error { return c.Stop(ctx, "x1", time.Second) },
		"pause":               func(ctx context.Context) error { return c.PauseContainer(ctx, "x1") },
		"unpause":             func(ctx context.Context) error { return c.UnpauseContainer(ctx, "x1") },
		"resources":           func(ctx context.Context) error { return c.UpdateResources(ctx, "x1", Resources{}) },
		"restart policy": func(ctx context.Context) error {
			_, err := c.SyncRestartPolicy(ctx, "x1", "always")
			return err
		},
	}
	for name, call := range calls {
		if err := call(ctx); !errors.Is(err, ErrExternalContainer) {
			t.Errorf("%s: err = %v, want ErrExternalContainer", name, err)
		}
	}
	if err := c.Remove(WithExternalAccess(ctx), "x1", true); !errors.Is(err, ErrExternalContainer) {
		t.Errorf("an operator start or stop must not unlock removal: %v", err)
	}
	if res, err := c.PruneContainers(ctx, nil); err != nil || len(res.Removed) != 0 {
		t.Errorf("prune = %+v, %v", res, err)
	}
	if got, err := c.ListByPrefix(ctx, "immich-"); err != nil || len(got) != 0 {
		t.Errorf("teardown of an app named immich sees %+v, %v", got, err)
	}
	if got, err := c.ListByPrefix(ctx, ""); err != nil || len(got) != 1 {
		t.Errorf("the full list must still show it: %+v, %v", got, err)
	}

	c.SetExternalApps(func(context.Context) ([]ExternalApp, error) { return nil, errors.New("store down") })
	if err := c.Remove(ctx, "x1", true); err == nil {
		t.Error("remove must fail closed when external apps cannot be read")
	}
	if got := changes(); len(got) != 0 {
		t.Fatalf("docker was changed: %v", got)
	}

	if err := c.Start(WithExternalAccess(ctx), "x1"); err != nil {
		t.Fatalf("operator start: %v", err)
	}
	if got := changes(); len(got) != 1 {
		t.Fatalf("operator start made calls %v", got)
	}
}

func TestExternalAppMatches(t *testing.T) {
	compose := map[string]string{composeProjectLabel: "blog"}
	for _, tc := range []struct {
		app    ExternalApp
		name   string
		labels map[string]string
		want   bool
	}{
		{ExternalApp{Project: "blog"}, "/anything", compose, true},
		{ExternalApp{Project: "other"}, "/blog", compose, false},
		{ExternalApp{Container: "web"}, "/web", nil, true},
		{ExternalApp{Container: "web"}, "/web-2", nil, false},
		{ExternalApp{}, "", nil, false},
		{ExternalApp{Project: "blog"}, "/x", map[string]string{composeProjectLabel: "blog", hostInstanceLabelKey: "me"}, false},
	} {
		if got := tc.app.Matches(tc.name, tc.labels); got != tc.want {
			t.Errorf("%+v matches %q %v = %v", tc.app, tc.name, tc.labels, got)
		}
	}
}

// rangeKeyEngine has one readable container and one whose port key is a range, which the SDK cannot decode.
func rangeKeyEngine(t *testing.T, removed *[]string) *Client {
	t.Helper()
	return fakeDockerClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodDelete:
			*removed = append(*removed, r.URL.Path)
			w.WriteHeader(http.StatusNoContent)
		case strings.HasSuffix(r.URL.Path, "/containers/json"):
			_, _ = io.WriteString(w, `[{"Id":"ok1","Names":["/fine"]},{"Id":"rng","Names":["/ranged"]}]`)
		case strings.HasSuffix(r.URL.Path, "/containers/ok1/json"):
			_, _ = io.WriteString(w, `{"Id":"ok1","Name":"/fine","HostConfig":{},"Config":{}}`)
		case strings.HasSuffix(r.URL.Path, "/containers/rng/json"):
			_, _ = io.WriteString(w, `{"Id":"rng","Name":"/ranged","HostConfig":{},"Config":{"ExposedPorts":{"8000-8010/tcp":{}},"Labels":{"com.docker.compose.project":"media"}}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
}

func TestExternalGuardReadsContainersTheSDKCannotDecode(t *testing.T) {
	var removed []string
	c := rangeKeyEngine(t, &removed)
	apps := []ExternalApp{{Project: "media"}}
	c.SetExternalApps(func(context.Context) ([]ExternalApp, error) { return apps, nil })
	if err := c.guardExternal(context.Background(), "rng"); !errors.Is(err, ErrExternalContainer) {
		t.Errorf("external: err = %v, want ErrExternalContainer", err)
	}
	apps = []ExternalApp{{Project: "other"}}
	if err := c.guardExternal(context.Background(), "rng"); err != nil {
		t.Errorf("not external: err = %v", err)
	}
}

func TestHostListingNamesTheContainersItCannotDecode(t *testing.T) {
	c := rangeKeyEngine(t, new([]string))
	hosts, err := c.InspectHostContainers(context.Background(), func(string, string) bool { return true })
	var skipped *UndecodableContainersError
	if !errors.As(err, &skipped) || len(skipped.IDs) != 1 || skipped.IDs[0] != "rng" {
		t.Fatalf("err = %v, want rng reported", err)
	}
	if len(hosts) != 1 || hosts[0].Name != "fine" {
		t.Fatalf("hosts = %+v", hosts)
	}
}
