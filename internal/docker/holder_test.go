package docker

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/moby/moby/api/types/container"
	dockerclient "github.com/moby/moby/client"
)

const testInstanceKey = "platform-reserved.instance"

type fakeEngine struct {
	mu      sync.Mutex
	calls   []string
	created container.CreateRequest
}

// newHolderEngine serves one holder and one ordinary stopped container.
func newHolderEngine(t *testing.T) (*Client, *fakeEngine) {
	t.Helper()
	e := &fakeEngine{}
	holder := `{"Id":"h1","Names":["/t_imghold_web_d1"],"State":"created","SizeRw":7,"ImageID":"sha256:x","Command":"` + holderEntrypoint + `","HostConfig":{"NetworkMode":"none"},"Labels":{"` + HolderLabel + `":"true","` + testInstanceKey + `":"me"}}`
	// An ordinary app container whose image carries the holder label.
	imposterLabels := `{"` + HolderLabel + `":"true","` + testInstanceKey + `":"me"}`
	imposter := `{"Id":"i1","Names":["/web-img"],"State":"exited","SizeRw":2,"Command":"nginx","HostConfig":{"NetworkMode":"bridge"},"Labels":` + imposterLabels + `}`
	plain := `{"Id":"c1","Names":["/web-abc"],"State":"exited","SizeRw":3,"Labels":{}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if strings.HasSuffix(path, "/_ping") {
			return
		}
		e.mu.Lock()
		defer e.mu.Unlock()
		e.calls = append(e.calls, r.Method+" "+path[strings.Index(path[1:], "/")+1:])
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(path, "/containers/json"):
			_, _ = io.WriteString(w, "["+holder+","+plain+","+imposter+"]")
		case strings.Contains(path, "/images/") && strings.HasSuffix(path, "/json"):
			_, _ = io.WriteString(w, `{"Id":"sha256:x","Config":{"Volumes":{"/data":{}}}}`)
		case strings.HasSuffix(path, "/containers/create"):
			_ = json.NewDecoder(r.Body).Decode(&e.created)
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, `{"Id":"h2"}`)
		case strings.HasSuffix(path, "/containers/i1/json"):
			_, _ = io.WriteString(w, `{"Id":"i1","Name":"/web-img","HostConfig":{"NetworkMode":"bridge"},"Config":{"Entrypoint":["nginx"],"Labels":`+imposterLabels+`}}`)
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case strings.HasSuffix(path, "/containers/c1/json"):
			_, _ = io.WriteString(w, `{"Id":"c1","Name":"/web-abc","State":{"Status":"exited"},"Config":{"Labels":{}}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"no"}`)
		}
	}))
	t.Cleanup(srv.Close)
	t.Setenv("DOCKER_HOST", "tcp://"+strings.TrimPrefix(srv.URL, "http://"))
	c, err := NewClient(WithInstanceLabel(testInstanceKey, "me"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c, e
}

func TestHolderNeverStarts(t *testing.T) {
	c, e := newHolderEngine(t)
	if err := c.CreateImageHolder(context.Background(), HolderSpec{Name: HolderName("t", "web", "d1"), Image: "t-rollback/web:d1", App: "web", DeployID: "d1"}); err != nil {
		t.Fatal(err)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, call := range e.calls {
		if strings.HasSuffix(call, "/start") {
			t.Fatalf("holder was started: %v", e.calls)
		}
	}
	hc := e.created.HostConfig
	if hc.NetworkMode != "none" || len(hc.Binds) != 0 || len(hc.Mounts) != 0 || len(hc.PortBindings) != 0 || hc.RestartPolicy.Name != container.RestartPolicyDisabled {
		t.Errorf("host config = %+v", hc)
	}
	if _, ok := hc.Tmpfs["/data"]; !ok {
		t.Errorf("declared volume not covered, Docker would create one: %v", hc.Tmpfs)
	}
	if e.created.Image != "t-rollback/web:d1" || e.created.Labels[HolderLabel] != holderValue {
		t.Errorf("config = %+v", e.created.Config)
	}
}

func TestSweepsKeepHolders(t *testing.T) {
	ctx := context.Background()
	names := func(c *Client) map[string]func() ([]string, error) {
		return map[string]func() ([]string, error){
			"PruneContainers": func() ([]string, error) {
				r, err := c.PruneContainers(ctx, nil)
				return r.Removed, err
			},
			"ListByPrefix": func() ([]string, error) {
				list, err := c.ListByPrefix(ctx, "")
				var out []string
				for _, s := range list {
					out = append(out, s.Name)
				}
				return out, err
			},
			"ListStoppedContainers": func() ([]string, error) {
				list, err := c.ListStoppedContainers(ctx)
				var out []string
				for _, s := range list {
					out = append(out, s.Name)
				}
				return out, err
			},
			"ListLocalContainers": func() ([]string, error) {
				list, err := c.ListLocalContainers(ctx)
				var out []string
				for _, s := range list {
					out = append(out, s.Name)
				}
				return out, err
			},
			"InspectHostContainers": func() ([]string, error) {
				list, err := c.InspectHostContainers(ctx, nil)
				var out []string
				for _, s := range list {
					out = append(out, s.Name)
				}
				return out, err
			},
		}
	}
	for _, name := range []string{"PruneContainers", "ListByPrefix", "ListStoppedContainers", "ListLocalContainers", "InspectHostContainers"} {
		t.Run(name, func(t *testing.T) {
			c, e := newHolderEngine(t)
			got, err := names(c)[name]()
			slices.Sort(got)
			if err != nil || !slices.Equal(got, []string{"web-abc", "web-img"}) {
				t.Fatalf("saw %v, %v; want web-abc and web-img", got, err)
			}
			e.mu.Lock()
			defer e.mu.Unlock()
			for _, call := range e.calls {
				if strings.Contains(call, "/h1") {
					t.Errorf("holder touched: %s", call)
				}
			}
		})
	}
	usage := aggregateDiskUsage(dockerUsageWithHolder())
	if usage.ContainersTotalBytes != 4 || usage.ContainersReclaimableBytes != 4 {
		t.Errorf("holder counted in disk usage: %+v", usage)
	}
}

func TestRemoveImageHolderRefusesOtherContainers(t *testing.T) {
	c, e := newHolderEngine(t)
	if err := c.RemoveImageHolder(context.Background(), "c1"); err == nil {
		t.Fatal("removed a container that is not a holder")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, call := range e.calls {
		if strings.HasPrefix(call, http.MethodDelete) {
			t.Fatalf("deleted: %s", call)
		}
	}
}

func dockerUsageWithHolder() dockerclient.DiskUsageResult {
	holder := container.Summary{State: "created", SizeRw: 9, Command: holderEntrypoint, Labels: map[string]string{HolderLabel: "true"}}
	holder.HostConfig.NetworkMode = holderNetworkMode
	imposter := container.Summary{State: "created", SizeRw: 4, Command: "nginx", Labels: map[string]string{HolderLabel: "true"}}
	return dockerclient.DiskUsageResult{Containers: dockerclient.ContainersDiskUsage{Items: []container.Summary{holder, imposter}}}
}

func TestImageSuppliedHolderLabelHidesNothing(t *testing.T) {
	ctx := context.Background()
	c, e := newHolderEngine(t)
	list, err := c.ListImageHolders(ctx)
	if err != nil || len(list) != 1 || list[0].ID != "h1" {
		t.Fatalf("holders = %+v, %v; want only h1", list, err)
	}
	if err := c.RemoveImageHolder(ctx, "i1"); err == nil {
		t.Fatal("removed an app container carrying an image supplied holder label")
	}
	if isHolderEvent(map[string]string{HolderLabel: "true", "name": "web-img"}) {
		t.Error("events of an app container were dropped")
	}
	if _, err := c.Create(ctx, ContainerSpec{Name: "web-new", Image: "web:1"}); err != nil {
		t.Fatal(err)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if got := e.created.Labels[HolderLabel]; got != notHolderValue {
		t.Errorf("workload holder label = %q, image labels would apply", got)
	}
	for _, call := range e.calls {
		if strings.HasPrefix(call, http.MethodDelete) {
			t.Fatalf("deleted: %s", call)
		}
	}
}

func TestHoldersDisabledWithoutInstanceID(t *testing.T) {
	ctx := context.Background()
	c, e := newHolderEngine(t)
	c.instanceLabelValue = ""
	if list, err := c.ListImageHolders(ctx); err != nil || len(list) != 0 {
		t.Fatalf("holders = %+v, %v; want none", list, err)
	}
	if err := c.RemoveImageHolder(ctx, "h1"); !errors.Is(err, ErrHoldersDisabled) {
		t.Fatalf("remove = %v", err)
	}
	if err := c.CreateImageHolder(ctx, HolderSpec{Name: "x", Image: "y"}); !errors.Is(err, ErrHoldersDisabled) {
		t.Fatalf("create = %v", err)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.calls) != 0 {
		t.Errorf("daemon was asked: %v", e.calls)
	}
}

func TestHolderNameIsCollisionFree(t *testing.T) {
	if HolderName("t", "a_b", "c") == HolderName("t", "a", "b_c") {
		t.Error("ids containing _ collide")
	}
	if HolderName("t", "a/b", "c") == HolderName("t", "a-b", "c") {
		t.Error("cleaned ids collide")
	}
}
