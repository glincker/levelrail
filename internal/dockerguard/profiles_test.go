package dockerguard

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type profileUpstream struct {
	mu   sync.Mutex
	seen []string
	body string
}

func newProfileUpstream(t *testing.T) (*profileUpstream, string) {
	t.Helper()
	u := &profileUpstream{}
	sock := filepath.Join(shortTempDir(t), "u.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{ReadHeaderTimeout: time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		u.mu.Lock()
		u.seen = append(u.seen, r.Method+" "+r.URL.RequestURI())
		u.body = string(b)
		u.mu.Unlock()
		switch r.URL.Path {
		case "/containers/mine/json":
			_, _ = w.Write([]byte(`{"Name":"/blog","Config":{"Labels":{"levelrail.app":"blog"}}}`))
		case "/containers/blog-dapi-sbx/json":
			_, _ = w.Write([]byte(`{"Name":"/blog-dapi-sbx","Config":{"Labels":{"levelrail.app":"blog"}}}`))
		case "/containers/other-dapi-sbx/json":
			_, _ = w.Write([]byte(`{"Name":"/blog-dapi-sbx","Config":{"Labels":{"levelrail.app":"other"}}}`))
		case "/containers/theirs/json":
			_, _ = w.Write([]byte(`{"Config":{"Labels":{"levelrail.app":"other"}}}`))
		case "/exec/e1/json":
			_, _ = w.Write([]byte(`{"ContainerID":"theirs"}`))
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	})}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return u, sock
}

func newTestProfile(t *testing.T, p Profile, on bool) (*ProfileGuard, *profileUpstream) {
	t.Helper()
	u, sock := newProfileUpstream(t)
	pg, err := NewProfileGuard(sock, ProfileSpec{Profile: p, Project: "blog", LabelKey: "levelrail.app", Service: "blog", Network: "lr-app-blog"}, Policy{}, Tunables{MaxBodyBytes: 1 << 20}, func() bool { return on }, nil)
	if err != nil {
		t.Fatal(err)
	}
	return pg, u
}

func doProfile(pg *ProfileGuard, method, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	pg.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
	return rec
}

func TestProfileGuardReadOnly(t *testing.T) {
	pg, up := newTestProfile(t, ProfileReadOnly, true)
	for _, tc := range []struct {
		method, path string
		want         int
	}{
		{"GET", "/containers/mine/json", 200},
		{"GET", "/containers/mine/logs", 200},
		{"GET", "/containers/theirs/json", 403},
		{"GET", "/containers/theirs/logs", 403},
		{"GET", "/containers/ghost/logs", 403},
		{"POST", "/containers/mine/start", 403},
		{"DELETE", "/containers/mine", 403},
		{"POST", "/containers/create", 403},
		{"POST", "/containers/mine/exec", 403},
		{"GET", "/images/json", 403},
		{"GET", "/volumes", 403},
	} {
		if got := doProfile(pg, tc.method, tc.path, "").Code; got != tc.want {
			t.Errorf("%s %s = %d, want %d", tc.method, tc.path, got, tc.want)
		}
	}
	doProfile(pg, "GET", "/containers/json?filters=%7B%22status%22%3A%5B%22running%22%5D%7D", "")
	last := up.seen[len(up.seen)-1]
	if !strings.Contains(last, "levelrail.app%3Dblog") || !strings.Contains(last, "running") {
		t.Fatalf("list not scoped to the project: %s", last)
	}
}

func TestProfileGuardProject(t *testing.T) {
	pg, up := newTestProfile(t, ProfileProject, true)
	if got := doProfile(pg, "POST", "/containers/mine/start", "").Code; got != 200 {
		t.Errorf("start own = %d", got)
	}
	if got := doProfile(pg, "POST", "/containers/theirs/stop", "").Code; got != 403 {
		t.Errorf("stop foreign = %d", got)
	}
	if got := doProfile(pg, "POST", "/exec/e1/start", "{}").Code; got != 403 {
		t.Errorf("exec of foreign container = %d", got)
	}
	if got := doProfile(pg, "POST", "/containers/mine/exec", `{"Privileged":true}`).Code; got != 403 {
		t.Errorf("privileged exec = %d", got)
	}
	if got := doProfile(pg, "POST", "/containers/create", `{"Image":"x","HostConfig":{"Privileged":true}}`).Code; got != 403 {
		t.Errorf("privileged create = %d", got)
	}
	if got := doProfile(pg, "POST", "/containers/create", `{"Image":"x","HostConfig":{"Binds":["/var/run/docker.sock:/s"]}}`).Code; got != 403 {
		t.Errorf("bind create = %d", got)
	}
	if got := doProfile(pg, "POST", "/containers/create?name=blog-dapi-a", `{"Image":"x","HostConfig":{"NetworkMode":"lr-app-blog"},"Labels":{"levelrail.app":"other"}}`).Code; got != 200 {
		t.Errorf("plain create = %d", got)
	}
	if !strings.Contains(up.body, `"levelrail.app":"blog"`) {
		t.Fatalf("create label not forced to the project: %s", up.body)
	}
}

// Removal reaches only containers made through the socket: the app's own
// services share the project label but not the sandbox name prefix.
func TestProfileGuardRemoveSandboxOnly(t *testing.T) {
	pg, up := newTestProfile(t, ProfileProject, true)
	for _, tc := range []struct {
		path string
		want int
	}{
		{"/containers/mine", 403},
		{"/containers/theirs", 403},
		{"/containers/other-dapi-sbx", 403},
		{"/containers/ghost", 403},
		{"/containers/blog-dapi-sbx", 200},
	} {
		if got := doProfile(pg, "DELETE", tc.path, "").Code; got != tc.want {
			t.Errorf("DELETE %s = %d, want %d", tc.path, got, tc.want)
		}
	}
	doProfile(pg, "DELETE", "/containers/blog-dapi-sbx?force=1&link=1", "")
	if last := up.seen[len(up.seen)-1]; strings.Contains(last, "link") || !strings.Contains(last, "force=1") {
		t.Fatalf("link must be stripped and force kept: %s", last)
	}
	if got := doProfile(pg, "DELETE", "/containers/blog-dapi-sbx", `{"x":1}`).Code; got != 403 {
		t.Errorf("delete with a body = %d", got)
	}
	ro, _ := newTestProfile(t, ProfileReadOnly, true)
	if got := doProfile(ro, "DELETE", "/containers/blog-dapi-sbx", "").Code; got != 403 {
		t.Errorf("read_only delete = %d", got)
	}
}

func TestProfileGuardGrantHardening(t *testing.T) {
	pg, _ := newTestProfile(t, ProfileProject, true)
	const named = "/containers/create?name=blog-dapi-x"
	for _, tc := range []struct {
		name, path, body string
		want             int
	}{
		{"own name and network", named, `{"Image":"x","HostConfig":{"NetworkMode":"lr-app-blog"},"NetworkingConfig":{"EndpointsConfig":{"lr-app-blog":{}}}}`, 200},
		{"tmpfs mount", named, `{"Image":"x","HostConfig":{"NetworkMode":"lr-app-blog","Mounts":[{"Type":"tmpfs","Target":"/t"}]}}`, 200},
		{"string command", named, `{"Image":"x","Cmd":"date","HostConfig":{"NetworkMode":"lr-app-blog"}}`, 200},
		{"string forbidden capability", named, `{"Image":"x","HostConfig":{"NetworkMode":"lr-app-blog","CapAdd":"SYS_ADMIN"}}`, 403},
		{"squatted name", "/containers/create?name=levelrail-web", `{"Image":"x"}`, 403},
		{"no name", "/containers/create", `{"Image":"x"}`, 403},
		{"two names", "/containers/create?name=blog-dapi-a&name=web", `{"Image":"x"}`, 403},
		{"reserved label", named, `{"Image":"x","Labels":{"platform-reserved.read-only-rootfs":"0"}}`, 403},
		{"reserved label case", named, `{"Image":"x","Labels":{"Platform-Reserved.app":"y"}}`, 403},
		{"container netns", named, `{"Image":"x","HostConfig":{"NetworkMode":"container:abc"}}`, 403},
		{"default bridge by omission", named, `{"Image":"x"}`, 403},
		{"explicit bridge", named, `{"Image":"x","HostConfig":{"NetworkMode":"bridge"}}`, 403},
		{"explicit default", named, `{"Image":"x","HostConfig":{"NetworkMode":"default"}}`, 403},
		{"bridge endpoint", named, `{"Image":"x","HostConfig":{"NetworkMode":"lr-app-blog"},"NetworkingConfig":{"EndpointsConfig":{"bridge":{}}}}`, 403},
		{"links to a neighbour", named, `{"Image":"x","HostConfig":{"NetworkMode":"lr-app-blog","Links":["other-sbx:o"]}}`, 403},
		{"alternate runtime", named, `{"Image":"x","HostConfig":{"NetworkMode":"lr-app-blog","Runtime":"runc-evil"}}`, 403},
		{"foreign network mode", named, `{"Image":"x","HostConfig":{"NetworkMode":"lr-app-other"}}`, 403},
		{"foreign endpoint", named, `{"Image":"x","NetworkingConfig":{"EndpointsConfig":{"lr-app-other":{}}}}`, 403},
		{"bind", named, `{"Image":"x","HostConfig":{"Binds":["/srv:/srv"]}}`, 403},
		{"volume mount", named, `{"Image":"x","HostConfig":{"Mounts":[{"Type":"volume","Source":"v","Target":"/v"}]}}`, 403},
		{"bind mount", named, `{"Image":"x","HostConfig":{"Mounts":[{"Type":"bind","Source":"/etc","Target":"/e"}]}}`, 403},
		{"port bindings", named, `{"Image":"x","HostConfig":{"PortBindings":{"80/tcp":[{"HostPort":"80"}]}}}`, 403},
		{"publish all", named, `{"Image":"x","HostConfig":{"PublishAllPorts":true}}`, 403},
		{"start with body", "/containers/mine/start", `{"x":1}`, 403},
		{"old api version", "/v1.23/containers/mine/start", "", 403},
		{"odd api version", "/v2.0/containers/mine/start", "", 403},
		{"min api version", "/v1.24/containers/mine/start", "", 200},
	} {
		if got := doProfile(pg, "POST", tc.path, tc.body).Code; got != tc.want {
			t.Errorf("%s = %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestProfileSpecProjectNeedsServiceAndNetwork(t *testing.T) {
	spec := ProfileSpec{Profile: ProfileProject, Project: "blog", LabelKey: "k"}
	if spec.Validate() == nil {
		t.Fatal("project profile accepted without service and network")
	}
}

func TestProfileGuardOffDeniesEverything(t *testing.T) {
	pg, _ := newTestProfile(t, ProfileReadOnly, false)
	if got := doProfile(pg, "GET", "/_ping", "").Code; got != 403 {
		t.Fatalf("ping while off = %d", got)
	}
}

func TestProfileSpecNeedsProject(t *testing.T) {
	if _, err := NewProfileGuard("/x", ProfileSpec{Profile: ProfileReadOnly}, Policy{}, Tunables{}, nil, nil); err == nil {
		t.Fatal("unscoped spec accepted")
	}
}

func TestPolicyGrantSocketDirExemption(t *testing.T) {
	p := Policy{SensitivePaths: []string{"/data/lr"}, GrantSocketDir: "/data/lr/dockerapi"}
	if p.sensitiveHostPath("/data/lr/dockerapi/ab.sock") {
		t.Fatal("grant socket treated as sensitive")
	}
	if !p.sensitiveHostPath("/data/lr/secret") {
		t.Fatal("data dir no longer protected")
	}
}
