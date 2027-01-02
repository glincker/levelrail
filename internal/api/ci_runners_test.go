package api

import (
	"bytes"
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
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/ghrunner"
	"github.com/glincker/levelrail/internal/githubapp"
	"github.com/glincker/levelrail/internal/nodepreflight"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

type ciRunnerGitHub struct {
	*fakeGitHubAppClient
	public  bool
	head    string
	deleted chan int64
}

func (c *ciRunnerGitHub) GetRepo(context.Context, string, string, string, string) (githubapp.Repo, error) {
	return githubapp.Repo{Private: !c.public}, nil
}

func (c *ciRunnerGitHub) GetRunHeadRepo(context.Context, string, string, string, string, int64) (string, error) {
	return c.head, nil
}

func (c *ciRunnerGitHub) GenerateJITRunnerConfig(context.Context, string, string, string, string, string, []string) (githubapp.JITRunner, error) {
	return githubapp.JITRunner{ID: 5, Encoded: "jit-config-value"}, nil
}

func (c *ciRunnerGitHub) DeleteRunner(_ context.Context, _, _, _, _ string, id int64) error {
	c.deleted <- id
	return nil
}

type ciRunnerNode struct {
	docker.Runtime
	specs   chan docker.ContainerSpec
	removed chan string
	noRules bool
	// hold keeps the runner running until it is stopped; killed records removed containers.
	hold   bool
	killed chan string

	mu         sync.Mutex
	containers []docker.ContainerState
	listErr    error
}

func (n *ciRunnerNode) ListByPrefix(_ context.Context, prefix string) ([]docker.ContainerState, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.listErr != nil {
		return nil, n.listErr
	}
	var out []docker.ContainerState
	for _, c := range n.containers {
		if strings.HasPrefix(c.Name, prefix) {
			out = append(out, c)
		}
	}
	return out, nil
}

func (n *ciRunnerNode) set(listErr error, containers ...docker.ContainerState) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.listErr, n.containers = listErr, containers
}

func (n *ciRunnerNode) EnsureNetwork(context.Context, string) (string, error) { return "net", nil }

func (n *ciRunnerNode) RemoveNetwork(_ context.Context, name string) error {
	n.removed <- name
	return nil
}

func (n *ciRunnerNode) Create(context.Context, docker.ContainerSpec) (string, error) {
	return "holder", nil
}

func (n *ciRunnerNode) Start(context.Context, string) error { return nil }

func (n *ciRunnerNode) Remove(_ context.Context, id string, _ bool) error {
	if strings.HasPrefix(id, "ci-job-") {
		n.killed <- id
	}
	return nil
}

func (n *ciRunnerNode) Exec(context.Context, string, []string) (io.ReadCloser, error) {
	if n.noRules {
		return nil, errors.New("marker missing")
	}
	return io.NopCloser(strings.NewReader("")), nil
}

func (n *ciRunnerNode) RunToCompletion(ctx context.Context, spec docker.ContainerSpec, _ int) (docker.RunOutcome, error) {
	n.specs <- spec
	if n.hold {
		<-ctx.Done()
		return docker.RunOutcome{}, ctx.Err()
	}
	return docker.RunOutcome{}, nil
}

type ciRunnerNodes struct {
	NodeStore
	apps     bool
	trust    string
	facts    *store.NodeFacts
	factsErr error
}

func (s ciRunnerNodes) SaveNodeFacts(context.Context, string, store.NodeFacts, time.Time) error {
	return nil
}

// ListNodeFacts reports one interface on n1 unless a test overrides it.
func (s ciRunnerNodes) ListNodeFacts(context.Context) ([]store.NodeFactsRow, error) {
	f := store.NodeFacts{Interfaces: []store.NodeInterface{{Name: "eth0", Addresses: []string{"203.0.113.20"}}}}
	if s.facts != nil {
		f = *s.facts
	}
	return []store.NodeFactsRow{{NodeID: "n1", Facts: f}}, s.factsErr
}

func ciRunnerSession() fakeAgentDials {
	return fakeAgentDials{"n1": {RemoteIP: "198.51.100.7"}}
}

func (s ciRunnerNodes) GetNode(_ context.Context, id string) (*store.Node, error) {
	return &store.Node{ID: id, Schedulable: true, AcceptsBuildWorkloads: true, AcceptsAppWorkloads: s.apps, AgentOS: "linux", AgentArch: "amd64"}, nil
}

func (s ciRunnerNodes) ListNodeBuildTrust(context.Context) (map[string]string, error) {
	return map[string]string{"n1": s.trust, "cp": s.trust}, nil
}

func TestCIRunnerWebhook(t *testing.T) {
	budget := ciRunnerEgressBudget
	ciRunnerEgressBudget = 50 * time.Millisecond
	t.Cleanup(func() { ciRunnerEgressBudget = budget })
	secrets := newFakeGitHubAppSecrets()
	client := &ciRunnerGitHub{
		fakeGitHubAppClient: &fakeGitHubAppClient{mintToken: githubapp.InstallationToken{Token: "ghs_tok"}},
		head:                "octocat/web",
		deleted:             make(chan int64, 4),
	}
	node := &ciRunnerNode{specs: make(chan docker.ContainerSpec, 4), removed: make(chan string, 8)}
	rt, db := newTestRouterWithGitHubApp(t, secrets, client)
	seedInstalledGitHubApp(t, db, secrets)
	if err := secrets.SetValue(context.Background(), store.GitHubAppSecretsKey(), "webhook_secret", appHookSecret); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"APP_CI_RUNNERS_NODE": "n1", "APP_CI_RUNNERS_REPOSITORIES": "octocat/web"}
	rt.runtimeSettings = runtimesettings.New(db, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	rt.nodes = ciRunnerNodes{trust: store.BuildTrustServer}
	rt.execRuntime = func(string) (docker.Runtime, error) { return node, nil }
	rt.nodeCerts.sessions = ciRunnerSession()

	send := func(jobID int, repo string, private bool, installation int) int {
		body, _ := json.Marshal(map[string]any{
			"action":       "queued",
			"workflow_job": map[string]any{"id": jobID, "run_id": 100 + jobID, "labels": []string{"self-hosted", "ci-runner"}},
			"repository":   map[string]any{"full_name": repo, "private": private},
			"installation": map[string]any{"id": installation},
		})
		req := httptest.NewRequest(http.MethodPost, githubHookPath, bytes.NewReader(body))
		req.Header.Set("X-GitHub-Event", "workflow_job")
		req.Header.Set("X-Hub-Signature-256", sign([]byte(appHookSecret), body))
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec.Code
	}

	if code := send(1, "octocat/web", true, 7); code != http.StatusOK {
		t.Fatalf("off by default: %d", code)
	}
	env["APP_CI_RUNNERS_ENABLED"] = "true"
	for i, refused := range []int{
		send(2, "octocat/web", false, 7),
		send(3, "octocat/other", true, 7),
		send(4, "octocat/web", true, 999),
	} {
		if refused != http.StatusOK {
			t.Fatalf("case %d: %d", i, refused)
		}
	}
	if code := send(5, "octocat/web", true, 7); code != http.StatusAccepted {
		t.Fatalf("queued: %d", code)
	}
	select {
	case <-client.deleted:
	case <-time.After(10 * time.Second):
		t.Fatal("runner never finished")
	}
	if len(node.specs) != 1 {
		t.Fatalf("containers = %d, want 1", len(node.specs))
	}
	spec := <-node.specs
	for k, v := range spec.Env {
		if v != "jit-config-value" {
			t.Errorf("container env %s holds more than the runner config", k)
		}
	}

	// The finished job's network is removed.
	select {
	case <-node.removed:
	case <-time.After(10 * time.Second):
		t.Fatal("job network kept")
	}

	good := ciRunnerNodes{trust: store.BuildTrustServer}
	job := ghrunner.Job{Action: "queued", ID: 9, RunID: 109, Repo: "octocat/web", Private: true, Labels: []string{"ci-runner"}}
	cfg, err := rt.ciRunnerConfig(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for name, deny := range map[string]func(*ciRunnerConfig){
		"apps node":            func(*ciRunnerConfig) { rt.nodes = ciRunnerNodes{apps: true, trust: store.BuildTrustServer} },
		"personal builder":     func(*ciRunnerConfig) { rt.nodes = ciRunnerNodes{trust: store.BuildTrustPersonal} },
		"unknown trust":        func(c *ciRunnerConfig) { c.node = "other" },
		"control plane by id":  func(c *ciRunnerConfig) { c.node = "local_abc" },
		"control plane alias":  func(c *ciRunnerConfig) { c.node = localNodeLabel },
		"control plane record": func(c *ciRunnerConfig) { c.node = "cp"; rt.localNodeID = "cp" },
	} {
		rt.nodes, rt.localNodeID = good, ""
		denied := cfg
		deny(&denied)
		if rt.ciRunnerRefusal(context.Background(), denied, job) == "" {
			t.Errorf("%s: allowed", name)
		}
	}
	rt.nodes, rt.localNodeID = good, ""

	// Each of these passes the webhook checks and must still start nothing.
	started := len(client.deleted) + len(node.specs)
	for name, deny := range map[string]func(){
		"public on GitHub": func() { client.public = true },
		"fork head":        func() { client.head = "mallory/web" },
		"no head":          func() { client.head = "" },
		"no egress rules":  func() { node.noRules = true },
	} {
		client.public, client.head, node.noRules = false, "octocat/web", false
		deny()
		rt.runCIRunner(context.Background(), job)
		if got := len(client.deleted) + len(node.specs); got != started {
			t.Errorf("%s: a runner started", name)
		}
	}

	// A bad signature is rejected and a replayed delivery starts nothing again.
	body := []byte(`{"action":"queued"}`)
	req := httptest.NewRequest(http.MethodPost, githubHookPath, bytes.NewReader(body))
	req.Header.Set("X-GitHub-Event", "workflow_job")
	req.Header.Set("X-Hub-Signature-256", sign([]byte("wrong"), body))
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code == http.StatusOK || rec.Code == http.StatusAccepted {
		t.Errorf("bad signature: %d", rec.Code)
	}
	client.public, client.head, node.noRules = false, "octocat/web", false
	if code := send(5, "octocat/web", true, 7); code != http.StatusOK {
		t.Errorf("replay: %d", code)
	}
}

func TestCIRunnerStopsOnForkJob(t *testing.T) {
	for name, tc := range map[string]struct {
		head  string
		runID int
		stop  bool
	}{
		"own repository": {head: "octocat/web", runID: 102},
		"fork":           {head: "mallory/web", runID: 102, stop: true},
		"unknown head":   {head: "", runID: 102, stop: true},
		"no run":         {head: "octocat/web", stop: true},
	} {
		t.Run(name, func(t *testing.T) {
			secrets := newFakeGitHubAppSecrets()
			client := &ciRunnerGitHub{
				fakeGitHubAppClient: &fakeGitHubAppClient{mintToken: githubapp.InstallationToken{Token: "ghs_tok"}},
				head:                "octocat/web",
				deleted:             make(chan int64, 4),
			}
			node := &ciRunnerNode{specs: make(chan docker.ContainerSpec, 4), removed: make(chan string, 8), killed: make(chan string, 4), hold: true}
			rt, db := newTestRouterWithGitHubApp(t, secrets, client)
			seedInstalledGitHubApp(t, db, secrets)
			if err := secrets.SetValue(context.Background(), store.GitHubAppSecretsKey(), "webhook_secret", appHookSecret); err != nil {
				t.Fatal(err)
			}
			env := map[string]string{"APP_CI_RUNNERS_ENABLED": "true", "APP_CI_RUNNERS_NODE": "n1", "APP_CI_RUNNERS_REPOSITORIES": "octocat/web"}
			rt.runtimeSettings = runtimesettings.New(db, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
			rt.nodes = ciRunnerNodes{trust: store.BuildTrustServer}
			rt.execRuntime = func(string) (docker.Runtime, error) { return node, nil }
			rt.nodeCerts.sessions = ciRunnerSession()
			send := func(action string, jobID, runID int, runner string) {
				body, _ := json.Marshal(map[string]any{
					"action":       action,
					"workflow_job": map[string]any{"id": jobID, "run_id": runID, "runner_name": runner, "labels": []string{"ci-runner"}},
					"repository":   map[string]any{"full_name": "octocat/web", "private": true},
					"installation": map[string]any{"id": 7},
				})
				req := httptest.NewRequest(http.MethodPost, githubHookPath, bytes.NewReader(body))
				req.Header.Set("X-GitHub-Event", "workflow_job")
				req.Header.Set("X-Hub-Signature-256", sign([]byte(appHookSecret), body))
				rt.Handler().ServeHTTP(httptest.NewRecorder(), req)
			}

			send("queued", 1, 101, "")
			var runner string
			select {
			case spec := <-node.specs:
				runner = spec.Name
			case <-time.After(10 * time.Second):
				t.Fatal("runner never started")
			}
			client.head = tc.head
			send("in_progress", 2, tc.runID, runner)
			if !tc.stop {
				if len(node.killed) != 0 || len(client.deleted) != 0 {
					t.Fatal("trusted job's runner was stopped")
				}
				rt.ciRunners.Stop(1)
				<-client.deleted
				return
			}
			select {
			case <-client.deleted:
			case <-time.After(10 * time.Second):
				t.Fatal("runner kept running")
			}
			if len(node.killed) == 0 || <-node.killed != runner {
				t.Fatal("runner container not removed")
			}

			// After a restart the pool is empty, the container is still removed by name.
			for len(node.killed) > 0 {
				<-node.killed
			}
			send("in_progress", 3, tc.runID, "ci-job-77-abcd")
			if len(node.killed) != 1 || <-node.killed != "ci-job-77-abcd" {
				t.Fatal("forgotten runner not removed")
			}
		})
	}
}

func TestCIRunnerRecoversLeftovers(t *testing.T) {
	poll := ciRunnerAdoptPoll
	ciRunnerAdoptPoll = 10 * time.Millisecond
	t.Cleanup(func() { ciRunnerAdoptPoll = poll })
	secrets := newFakeGitHubAppSecrets()
	client := &ciRunnerGitHub{
		fakeGitHubAppClient: &fakeGitHubAppClient{mintToken: githubapp.InstallationToken{Token: "ghs_tok"}},
		head:                "octocat/web",
		deleted:             make(chan int64, 4),
	}
	node := &ciRunnerNode{specs: make(chan docker.ContainerSpec, 4), removed: make(chan string, 8), killed: make(chan string, 8)}
	rt, db := newTestRouterWithGitHubApp(t, secrets, client)
	seedInstalledGitHubApp(t, db, secrets)
	if err := secrets.SetValue(context.Background(), store.GitHubAppSecretsKey(), "webhook_secret", appHookSecret); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"APP_CI_RUNNERS_ENABLED": "true", "APP_CI_RUNNERS_NODE": "n1", "APP_CI_RUNNERS_REPOSITORIES": "octocat/web"}
	rt.runtimeSettings = runtimesettings.New(db, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	rt.nodes = ciRunnerNodes{trust: store.BuildTrustServer}
	rt.execRuntime = func(string) (docker.Runtime, error) { return node, nil }
	rt.nodeCerts.sessions = ciRunnerSession()
	send := func() string {
		body, _ := json.Marshal(map[string]any{
			"action":       "queued",
			"workflow_job": map[string]any{"id": 1, "run_id": 101, "labels": []string{"ci-runner"}},
			"repository":   map[string]any{"full_name": "octocat/web", "private": true},
			"installation": map[string]any{"id": 7},
		})
		req := httptest.NewRequest(http.MethodPost, githubHookPath, bytes.NewReader(body))
		req.Header.Set("X-GitHub-Event", "workflow_job")
		req.Header.Set("X-Hub-Signature-256", sign([]byte(appHookSecret), body))
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec.Body.String()
	}

	node.set(errors.New("node away"))
	if got := send(); !strings.Contains(got, "could not be checked") {
		t.Fatalf("unreadable node: %q", got)
	}

	const live, dead, other = "ci-job-50-0000aaaa", "ci-job-51-0000bbbb", "ci-job-runner-app"
	node.set(nil,
		docker.ContainerState{ID: live, Name: live, Running: true},
		docker.ContainerState{ID: live + "-net", Name: live + "-net", Running: true},
		docker.ContainerState{ID: dead, Name: dead},
		docker.ContainerState{ID: dead + "-net", Name: dead + "-net", Running: true},
		docker.ContainerState{ID: other, Name: other},
	)
	if got := send(); !strings.Contains(got, "accepted") {
		t.Fatalf("redelivery: %q", got)
	}
	for _, want := range []string{dead, dead + "-net"} {
		if got := <-node.killed; got != want {
			t.Fatalf("removed %q, want %q", got, want)
		}
	}
	// The adopted runner holds the only slot.
	select {
	case <-node.specs:
		t.Fatal("limit exceeded")
	case <-time.After(100 * time.Millisecond):
	}
	node.set(nil)
	select {
	case <-node.specs:
	case <-time.After(10 * time.Second):
		t.Fatal("waiting job never started")
	}
	<-client.deleted
}

func TestCIRunnerFailedStartAllowsRedelivery(t *testing.T) {
	budget := ciRunnerEgressBudget
	ciRunnerEgressBudget = 50 * time.Millisecond
	t.Cleanup(func() { ciRunnerEgressBudget = budget })
	secrets := newFakeGitHubAppSecrets()
	client := &ciRunnerGitHub{
		fakeGitHubAppClient: &fakeGitHubAppClient{mintToken: githubapp.InstallationToken{Token: "ghs_tok"}},
		head:                "octocat/web",
		deleted:             make(chan int64, 4),
	}
	node := &ciRunnerNode{specs: make(chan docker.ContainerSpec, 4), removed: make(chan string, 8), noRules: true}
	rt, db := newTestRouterWithGitHubApp(t, secrets, client)
	seedInstalledGitHubApp(t, db, secrets)
	if err := secrets.SetValue(context.Background(), store.GitHubAppSecretsKey(), "webhook_secret", appHookSecret); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"APP_CI_RUNNERS_ENABLED": "true", "APP_CI_RUNNERS_NODE": "n1", "APP_CI_RUNNERS_REPOSITORIES": "octocat/web"}
	rt.runtimeSettings = runtimesettings.New(db, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	rt.nodes = ciRunnerNodes{trust: store.BuildTrustServer}
	rt.execRuntime = func(string) (docker.Runtime, error) { return node, nil }
	rt.nodeCerts.sessions = ciRunnerSession()

	body, _ := json.Marshal(map[string]any{
		"action":       "queued",
		"workflow_job": map[string]any{"id": 9, "run_id": 109, "labels": []string{"self-hosted", "ci-runner"}},
		"repository":   map[string]any{"full_name": "octocat/web", "private": true},
		"installation": map[string]any{"id": 7},
	})
	send := func() (int, string) {
		req := httptest.NewRequest(http.MethodPost, githubHookPath, bytes.NewReader(body))
		req.Header.Set("X-GitHub-Event", "workflow_job")
		req.Header.Set("X-Hub-Signature-256", sign([]byte(appHookSecret), body))
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	if code, out := send(); code != http.StatusAccepted {
		t.Fatalf("queued: %d %s", code, out)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		code, out := send()
		if code == http.StatusAccepted && strings.Contains(out, string(ghrunner.Accepted)) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("redelivery still ignored: %d %s", code, out)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestCIRunnerBlockList(t *testing.T) {
	rt, _ := newTestRouterWithGitHubApp(t, newFakeGitHubAppSecrets(), &fakeGitHubAppClient{})
	node := &store.Node{ID: "n1", Address: "node.example.com:9000", MeshAddress: "10.90.0.2"}
	nics := func(count, addresses int) *store.NodeFacts {
		f := &store.NodeFacts{}
		for range count {
			i := store.NodeInterface{Name: "eth"}
			for range addresses {
				i.Addresses = append(i.Addresses, "203.0.113.20")
			}
			f.Interfaces = append(f.Interfaces, i)
		}
		return f
	}

	rt.nodes, rt.nodeCerts.sessions = ciRunnerNodes{facts: &store.NodeFacts{Interfaces: []store.NodeInterface{
		{Name: "eth0", Addresses: []string{"203.0.113.20", "2001:db8::1"}},
		{Name: "eth1", Addresses: []string{"192.0.2.9"}},
	}}}, ciRunnerSession()
	got, err := rt.ciRunnerBlockList(context.Background(), node)
	want := []string{"node.example.com:9000", "10.90.0.2", "198.51.100.7", "203.0.113.20", "2001:db8::1", "192.0.2.9"}
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("block = %v, %v", got, err)
	}

	for name, tc := range map[string]struct {
		nodes    NodeStore
		sessions fakeAgentDials
	}{
		"no facts store":    {nodes: struct{ NodeStore }{}, sessions: ciRunnerSession()},
		"unreadable facts":  {nodes: ciRunnerNodes{factsErr: errors.New("db")}, sessions: ciRunnerSession()},
		"no interfaces":     {nodes: ciRunnerNodes{facts: &store.NodeFacts{}}, sessions: ciRunnerSession()},
		"interfaces capped": {nodes: ciRunnerNodes{facts: nics(nodepreflight.MaxInterfaces, 1)}, sessions: ciRunnerSession()},
		"addresses capped":  {nodes: ciRunnerNodes{facts: nics(1, nodepreflight.MaxAddresses)}, sessions: ciRunnerSession()},
		"no session":        {nodes: ciRunnerNodes{}, sessions: fakeAgentDials{}},
		"no remote address": {nodes: ciRunnerNodes{}, sessions: fakeAgentDials{"n1": {}}},
	} {
		rt.nodes, rt.nodeCerts.sessions = tc.nodes, tc.sessions
		if got, err := rt.ciRunnerBlockList(context.Background(), node); err == nil {
			t.Errorf("%s: allowed %v", name, got)
		}
	}
}
