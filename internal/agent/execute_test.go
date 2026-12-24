package agent

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/agent/agentpb"
	"github.com/glincker/levelrail/internal/docker"
)

// Fully controllable fake; transport_test.go's fakeRuntime only proves delegation.
type execRuntime struct {
	inspectState             *docker.ContainerState
	inspectErr               error
	createID                 string
	createErr                error
	createSpec               docker.ContainerSpec
	startErr                 error
	startID                  string
	stopErr                  error
	stopID                   string
	stopTimeout              time.Duration
	removeErr                error
	removeID                 string
	removeForce              bool
	updateResourcesErr       error
	updateResourcesID        string
	updateResourcesResources docker.Resources
	images                   []docker.ImageInfo
	imagesErr                error
	imagesRepo               string
	containers               []docker.ContainerState
	prefixErr                error
	prefix                   string
	volumeErr                error
	volumeName               string
	events                   chan docker.Event
	eventErrs                chan error
	ensureNetworkID          string
	ensureNetworkErr         error
	ensureNetworkName        string
	removeNetworkErr         error
	removeNetworkName        string
	networks                 []docker.NetworkInfo
	networksErr              error
	networksPrefix           string
	networkConnectErr        error
	networkConnectArgs       [2]string
	networkDisconnectErr     error
	networkDisconnectArgs    [2]string
	networkDisconnectForce   bool
}

func newExecRuntime() *execRuntime {
	return &execRuntime{events: make(chan docker.Event, 4), eventErrs: make(chan error, 1)}
}

func (f *execRuntime) InspectByName(_ context.Context, name string) (*docker.ContainerState, error) {
	_ = name
	return f.inspectState, f.inspectErr
}
func (f *execRuntime) Create(_ context.Context, spec docker.ContainerSpec) (string, error) {
	f.createSpec = spec
	return f.createID, f.createErr
}
func (f *execRuntime) Start(_ context.Context, id string) error {
	f.startID = id
	return f.startErr
}
func (f *execRuntime) Events(context.Context) (<-chan docker.Event, <-chan error) {
	return f.events, f.eventErrs
}
func (f *execRuntime) ListImages(_ context.Context, repo string) ([]docker.ImageInfo, error) {
	f.imagesRepo = repo
	return f.images, f.imagesErr
}
func (f *execRuntime) ListByPrefix(_ context.Context, prefix string) ([]docker.ContainerState, error) {
	f.prefix = prefix
	return f.containers, f.prefixErr
}
func (f *execRuntime) Stop(_ context.Context, id string, timeout time.Duration) error {
	f.stopID, f.stopTimeout = id, timeout
	return f.stopErr
}
func (f *execRuntime) Remove(_ context.Context, id string, force bool) error {
	f.removeID, f.removeForce = id, force
	return f.removeErr
}
func (f *execRuntime) UpdateResources(_ context.Context, id string, resources docker.Resources) error {
	f.updateResourcesID = id
	f.updateResourcesResources = resources
	return f.updateResourcesErr
}
func (f *execRuntime) EnsureVolume(_ context.Context, name string) error {
	f.volumeName = name
	return f.volumeErr
}

// Exec is unexercised here: Execute's dispatch switch has no case for it
// yet (see grpc_transport.go's own doc comment on why), so nothing in
// this file's tests calls it. Stubbed to satisfy docker.Runtime.
func (f *execRuntime) Exec(_ context.Context, _ string, _ []string) (io.ReadCloser, error) {
	return nil, errors.New("execRuntime: Exec not implemented")
}

func (f *execRuntime) EnsureNetwork(_ context.Context, name string) (string, error) {
	f.ensureNetworkName = name
	return f.ensureNetworkID, f.ensureNetworkErr
}

func (f *execRuntime) RemoveNetwork(_ context.Context, name string) error {
	f.removeNetworkName = name
	return f.removeNetworkErr
}

func (f *execRuntime) NetworkConnect(_ context.Context, network, containerID string) error {
	f.networkConnectArgs = [2]string{network, containerID}
	return f.networkConnectErr
}

func (f *execRuntime) NetworkDisconnect(_ context.Context, network, containerID string, force bool) error {
	f.networkDisconnectArgs = [2]string{network, containerID}
	f.networkDisconnectForce = force
	return f.networkDisconnectErr
}

func (f *execRuntime) ListNetworksByPrefix(_ context.Context, prefix string) ([]docker.NetworkInfo, error) {
	f.networksPrefix = prefix
	return f.networks, f.networksErr
}

// ExecWithInput is unexercised here for the same reason Exec above is:
// Execute's dispatch switch has no case for either. Stubbed to satisfy
// docker.Runtime.
func (f *execRuntime) ExecWithInput(_ context.Context, _ string, _ []string, _ io.Reader) (io.ReadCloser, error) {
	return nil, errors.New("execRuntime: ExecWithInput not implemented")
}

func TestExecute_InspectByName_Found(t *testing.T) {
	rt := newExecRuntime()
	rt.inspectState = &docker.ContainerState{ID: "abc", Name: "web-1", Running: true}

	resp := Execute(context.Background(), rt, &agentpb.AgentRequest{
		RequestId: "r1",
		Op:        &agentpb.AgentRequest_InspectByName{InspectByName: &agentpb.InspectByNameRequest{Name: "web-1"}},
	}, nil)

	if resp.RequestId != "r1" {
		t.Errorf("RequestId = %q, want r1", resp.RequestId)
	}
	if resp.Error != "" {
		t.Fatalf("Error = %q, want empty", resp.Error)
	}
	got := resp.GetInspectByName()
	if got == nil || !got.Found || got.State.GetName() != "web-1" {
		t.Errorf("got = %+v, want Found=true State.Name=web-1", got)
	}
}

func TestExecute_InspectByName_NotFound(t *testing.T) {
	rt := newExecRuntime() // inspectState stays nil, no error: "not found, not an error"

	resp := Execute(context.Background(), rt, &agentpb.AgentRequest{
		RequestId: "r1",
		Op:        &agentpb.AgentRequest_InspectByName{InspectByName: &agentpb.InspectByNameRequest{Name: "ghost"}},
	}, nil)

	got := resp.GetInspectByName()
	if got == nil || got.Found {
		t.Errorf("got = %+v, want Found=false", got)
	}
}

func TestExecute_InspectByName_Error(t *testing.T) {
	rt := newExecRuntime()
	rt.inspectErr = errors.New("daemon unreachable")

	resp := Execute(context.Background(), rt, &agentpb.AgentRequest{
		RequestId: "r1",
		Op:        &agentpb.AgentRequest_InspectByName{InspectByName: &agentpb.InspectByNameRequest{Name: "web-1"}},
	}, nil)

	if resp.Error != "daemon unreachable" {
		t.Errorf("Error = %q, want %q", resp.Error, "daemon unreachable")
	}
	if resp.GetResult() != nil {
		t.Errorf("Result = %v, want nil on error", resp.GetResult())
	}
}

func TestExecute_Create(t *testing.T) {
	rt := newExecRuntime()
	rt.createID = "container-123"

	resp := Execute(context.Background(), rt, &agentpb.AgentRequest{
		RequestId: "r1",
		Op: &agentpb.AgentRequest_Create{Create: &agentpb.CreateRequest{
			Spec: &agentpb.ContainerSpec{Name: "web", Image: "img:v1", Env: map[string]string{"K": "V"}},
		}},
	}, nil)

	if resp.Error != "" {
		t.Fatalf("Error = %q", resp.Error)
	}
	if resp.GetCreate().GetId() != "container-123" {
		t.Errorf("Create().Id = %q, want container-123", resp.GetCreate().GetId())
	}
	if rt.createSpec.Name != "web" || rt.createSpec.Image != "img:v1" || rt.createSpec.Env["K"] != "V" {
		t.Errorf("createSpec = %+v, want the request's spec translated through", rt.createSpec)
	}
}

func TestExecute_Start(t *testing.T) {
	rt := newExecRuntime()
	resp := Execute(context.Background(), rt, &agentpb.AgentRequest{
		RequestId: "r1",
		Op:        &agentpb.AgentRequest_Start{Start: &agentpb.StartRequest{Id: "container-123"}},
	}, nil)
	if resp.Error != "" || resp.GetEmpty() == nil {
		t.Errorf("resp = %+v, want Error empty and Empty result set", resp)
	}
	if rt.startID != "container-123" {
		t.Errorf("startID = %q, want container-123", rt.startID)
	}
}

func TestExecute_Stop_PositiveTimeout(t *testing.T) {
	rt := newExecRuntime()
	Execute(context.Background(), rt, &agentpb.AgentRequest{
		RequestId: "r1",
		Op:        &agentpb.AgentRequest_Stop{Stop: &agentpb.StopRequest{Id: "c1", TimeoutMs: 5000}},
	}, nil)
	if rt.stopTimeout != 5*time.Second {
		t.Errorf("stopTimeout = %v, want 5s", rt.stopTimeout)
	}
}

func TestExecute_Stop_NegativeTimeoutMeansIndefinite(t *testing.T) {
	rt := newExecRuntime()
	Execute(context.Background(), rt, &agentpb.AgentRequest{
		RequestId: "r1",
		Op:        &agentpb.AgentRequest_Stop{Stop: &agentpb.StopRequest{Id: "c1", TimeoutMs: -1}},
	}, nil)
	if rt.stopTimeout != -1 {
		t.Errorf("stopTimeout = %v, want -1 (wait indefinitely)", rt.stopTimeout)
	}
}

func TestExecute_Remove(t *testing.T) {
	rt := newExecRuntime()
	Execute(context.Background(), rt, &agentpb.AgentRequest{
		RequestId: "r1",
		Op:        &agentpb.AgentRequest_Remove{Remove: &agentpb.RemoveRequest{Id: "c1", Force: true}},
	}, nil)
	if rt.removeID != "c1" || !rt.removeForce {
		t.Errorf("removeID=%q removeForce=%v, want c1/true", rt.removeID, rt.removeForce)
	}
}

func TestExecute_UpdateResources(t *testing.T) {
	rt := newExecRuntime()
	resp := Execute(context.Background(), rt, &agentpb.AgentRequest{
		RequestId: "r1",
		Op: &agentpb.AgentRequest_UpdateResources{UpdateResources: &agentpb.UpdateResourcesRequest{
			Id: "c1",
			Resources: &agentpb.Resources{
				MemoryBytes:     512 << 20,
				NanoCpus:        500_000_000,
				SwapMemoryBytes: 1 << 30,
				CpusetCpus:      "0-1",
			},
		}},
	}, nil)
	if resp.Error != "" || resp.GetEmpty() == nil {
		t.Errorf("resp = %+v, want Error empty and Empty result set", resp)
	}
	want := docker.Resources{MemoryBytes: 512 << 20, NanoCPUs: 500_000_000, SwapMemoryBytes: 1 << 30, CPUSetCPUs: "0-1"}
	if rt.updateResourcesID != "c1" || rt.updateResourcesResources != want {
		t.Errorf("updateResourcesID=%q resources=%+v, want c1/%+v", rt.updateResourcesID, rt.updateResourcesResources, want)
	}
}

func TestExecute_UpdateResources_RuntimeError(t *testing.T) {
	rt := newExecRuntime()
	rt.updateResourcesErr = errors.New("update failed")
	resp := Execute(context.Background(), rt, &agentpb.AgentRequest{
		RequestId: "r1",
		Op: &agentpb.AgentRequest_UpdateResources{UpdateResources: &agentpb.UpdateResourcesRequest{
			Id: "c1", Resources: &agentpb.Resources{MemoryBytes: 256 << 20},
		}},
	}, nil)
	if resp.Error != "update failed" {
		t.Errorf("resp.Error = %q, want %q", resp.Error, "update failed")
	}
}

func TestExecute_ListImages(t *testing.T) {
	rt := newExecRuntime()
	rt.images = []docker.ImageInfo{{Tag: "levelrail/web:v1"}, {Tag: "levelrail/web:v2"}}

	resp := Execute(context.Background(), rt, &agentpb.AgentRequest{
		RequestId: "r1",
		Op:        &agentpb.AgentRequest_ListImages{ListImages: &agentpb.ListImagesRequest{Repo: "levelrail/web"}},
	}, nil)

	if rt.imagesRepo != "levelrail/web" {
		t.Errorf("imagesRepo = %q, want levelrail/web", rt.imagesRepo)
	}
	got := resp.GetListImages().GetImages()
	if len(got) != 2 || got[0].Tag != "levelrail/web:v1" {
		t.Errorf("got = %+v, want 2 images", got)
	}
}

func TestExecute_ListByPrefix(t *testing.T) {
	rt := newExecRuntime()
	rt.containers = []docker.ContainerState{{ID: "a", Name: "web-a"}, {ID: "b", Name: "web-b"}}

	resp := Execute(context.Background(), rt, &agentpb.AgentRequest{
		RequestId: "r1",
		Op:        &agentpb.AgentRequest_ListByPrefix{ListByPrefix: &agentpb.ListByPrefixRequest{Prefix: "web-"}},
	}, nil)

	got := resp.GetListByPrefix().GetContainers()
	if len(got) != 2 || got[0].Name != "web-a" || got[1].Name != "web-b" {
		t.Errorf("got = %+v, want [web-a web-b]", got)
	}
}

func TestExecute_EnsureVolume(t *testing.T) {
	rt := newExecRuntime()
	resp := Execute(context.Background(), rt, &agentpb.AgentRequest{
		RequestId: "r1",
		Op:        &agentpb.AgentRequest_EnsureVolume{EnsureVolume: &agentpb.EnsureVolumeRequest{Name: "db-data"}},
	}, nil)
	if rt.volumeName != "db-data" || resp.GetEmpty() == nil {
		t.Errorf("volumeName=%q resp=%+v, want db-data and an Empty result", rt.volumeName, resp)
	}
}

func TestExecute_Networks(t *testing.T) {
	tests := []struct {
		name    string
		setup   func(*execRuntime)
		req     *agentpb.AgentRequest
		wantErr string
		check   func(*testing.T, *execRuntime, *agentpb.AgentResponse)
	}{
		{
			name:  "ensure network",
			setup: func(rt *execRuntime) { rt.ensureNetworkID = "net-abc" },
			req: &agentpb.AgentRequest{Op: &agentpb.AgentRequest_EnsureNetwork{
				EnsureNetwork: &agentpb.EnsureNetworkRequest{Name: "levelrail-app-web"},
			}},
			check: func(t *testing.T, rt *execRuntime, resp *agentpb.AgentResponse) {
				if rt.ensureNetworkName != "levelrail-app-web" {
					t.Errorf("ensureNetworkName = %q, want levelrail-app-web", rt.ensureNetworkName)
				}
				if got := resp.GetEnsureNetwork().GetId(); got != "net-abc" {
					t.Errorf("EnsureNetwork().Id = %q, want net-abc", got)
				}
			},
		},
		{
			name:  "ensure network error",
			setup: func(rt *execRuntime) { rt.ensureNetworkErr = errors.New("network create refused") },
			req: &agentpb.AgentRequest{Op: &agentpb.AgentRequest_EnsureNetwork{
				EnsureNetwork: &agentpb.EnsureNetworkRequest{Name: "levelrail-app-web"},
			}},
			wantErr: "network create refused",
		},
		{
			name:  "remove network",
			setup: func(*execRuntime) {},
			req: &agentpb.AgentRequest{Op: &agentpb.AgentRequest_RemoveNetwork{
				RemoveNetwork: &agentpb.RemoveNetworkRequest{Name: "levelrail-app-old"},
			}},
			check: func(t *testing.T, rt *execRuntime, resp *agentpb.AgentResponse) {
				if rt.removeNetworkName != "levelrail-app-old" {
					t.Errorf("removeNetworkName = %q, want levelrail-app-old", rt.removeNetworkName)
				}
				if resp.GetEmpty() == nil {
					t.Error("RemoveNetwork response has no Empty result")
				}
			},
		},
		{
			name:  "remove network error",
			setup: func(rt *execRuntime) { rt.removeNetworkErr = errors.New("network still in use") },
			req: &agentpb.AgentRequest{Op: &agentpb.AgentRequest_RemoveNetwork{
				RemoveNetwork: &agentpb.RemoveNetworkRequest{Name: "levelrail-app-old"},
			}},
			wantErr: "network still in use",
		},
		{
			name:  "network connect",
			setup: func(*execRuntime) {},
			req: &agentpb.AgentRequest{Op: &agentpb.AgentRequest_NetworkConnect{
				NetworkConnect: &agentpb.NetworkConnectRequest{Network: "levelrail-app-web", ContainerId: "db-main"},
			}},
			check: func(t *testing.T, rt *execRuntime, resp *agentpb.AgentResponse) {
				if rt.networkConnectArgs != [2]string{"levelrail-app-web", "db-main"} {
					t.Errorf("networkConnectArgs = %v, want [levelrail-app-web db-main]", rt.networkConnectArgs)
				}
				if resp.GetEmpty() == nil {
					t.Error("NetworkConnect response has no Empty result")
				}
			},
		},
		{
			name:  "network connect error",
			setup: func(rt *execRuntime) { rt.networkConnectErr = errors.New("network connect refused") },
			req: &agentpb.AgentRequest{Op: &agentpb.AgentRequest_NetworkConnect{
				NetworkConnect: &agentpb.NetworkConnectRequest{Network: "levelrail-app-web", ContainerId: "db-main"},
			}},
			wantErr: "network connect refused",
		},
		{
			name:  "network disconnect",
			setup: func(*execRuntime) {},
			req: &agentpb.AgentRequest{Op: &agentpb.AgentRequest_NetworkDisconnect{
				NetworkDisconnect: &agentpb.NetworkDisconnectRequest{Network: "levelrail-app-old", ContainerId: "db-main", Force: true},
			}},
			check: func(t *testing.T, rt *execRuntime, resp *agentpb.AgentResponse) {
				if rt.networkDisconnectArgs != [2]string{"levelrail-app-old", "db-main"} || !rt.networkDisconnectForce {
					t.Errorf("networkDisconnectArgs = %v force=%v, want [levelrail-app-old db-main] true", rt.networkDisconnectArgs, rt.networkDisconnectForce)
				}
				if resp.GetEmpty() == nil {
					t.Error("NetworkDisconnect response has no Empty result")
				}
			},
		},
		{
			name:  "network disconnect error",
			setup: func(rt *execRuntime) { rt.networkDisconnectErr = errors.New("network disconnect refused") },
			req: &agentpb.AgentRequest{Op: &agentpb.AgentRequest_NetworkDisconnect{
				NetworkDisconnect: &agentpb.NetworkDisconnectRequest{Network: "levelrail-app-old", ContainerId: "db-main"},
			}},
			wantErr: "network disconnect refused",
		},
		{
			name: "list networks by prefix",
			setup: func(rt *execRuntime) {
				rt.networks = []docker.NetworkInfo{{ID: "n1", Name: "levelrail-app-a"}, {ID: "n2", Name: "levelrail-app-b"}}
			},
			req: &agentpb.AgentRequest{Op: &agentpb.AgentRequest_ListNetworksByPrefix{
				ListNetworksByPrefix: &agentpb.ListNetworksByPrefixRequest{Prefix: "levelrail-app-"},
			}},
			check: func(t *testing.T, rt *execRuntime, resp *agentpb.AgentResponse) {
				if rt.networksPrefix != "levelrail-app-" {
					t.Errorf("networksPrefix = %q, want levelrail-app-", rt.networksPrefix)
				}
				got := resp.GetListNetworksByPrefix().GetNetworks()
				if len(got) != 2 || got[0].GetId() != "n1" || got[1].GetName() != "levelrail-app-b" {
					t.Errorf("networks = %+v, want n1/levelrail-app-a and n2/levelrail-app-b", got)
				}
			},
		},
		{
			name:  "list networks by prefix error",
			setup: func(rt *execRuntime) { rt.networksErr = errors.New("daemon unreachable") },
			req: &agentpb.AgentRequest{Op: &agentpb.AgentRequest_ListNetworksByPrefix{
				ListNetworksByPrefix: &agentpb.ListNetworksByPrefixRequest{Prefix: "levelrail-app-"},
			}},
			wantErr: "daemon unreachable",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rt := newExecRuntime()
			tc.setup(rt)
			tc.req.RequestId = "r1"

			resp := Execute(context.Background(), rt, tc.req, nil)

			if resp.GetRequestId() != "r1" {
				t.Errorf("RequestId = %q, want r1", resp.GetRequestId())
			}
			if tc.wantErr != "" {
				if resp.GetError() != tc.wantErr {
					t.Fatalf("Error = %q, want %q", resp.GetError(), tc.wantErr)
				}
				if resp.GetResult() != nil {
					t.Errorf("Result = %v, want nil on error", resp.GetResult())
				}
				return
			}
			if resp.GetError() != "" {
				t.Fatalf("Error = %q, want empty", resp.GetError())
			}
			tc.check(t, rt, resp)
		})
	}
}

func TestExecute_UnknownOp_ReturnsError(t *testing.T) {
	resp := Execute(context.Background(), newExecRuntime(), &agentpb.AgentRequest{RequestId: "r1"}, nil)
	if resp.Error == "" {
		t.Error("Error is empty, want a message for a request with no op set")
	}
}

func TestExecute_WatchEvents_RelaysUntilContextCancelled(t *testing.T) {
	rt := newExecRuntime()
	ctx, cancel := context.WithCancel(context.Background())

	got := make(chan *agentpb.ProxiedEvent, 4)
	resp := Execute(ctx, rt, &agentpb.AgentRequest{
		RequestId: "r1",
		Op:        &agentpb.AgentRequest_WatchEvents{WatchEvents: &agentpb.WatchEventsRequest{WatchId: "w1"}},
	}, func(ev *agentpb.ProxiedEvent) { got <- ev })

	if resp.Error != "" || resp.GetEmpty() == nil {
		t.Fatalf("resp = %+v, want an immediate Empty acknowledgment", resp)
	}

	rt.events <- docker.Event{Action: docker.EventStart, ContainerName: "web-1", Time: time.Now()}

	select {
	case ev := <-got:
		if ev.WatchId != "w1" || ev.Action != "start" || ev.ContainerName != "web-1" {
			t.Errorf("relayed event = %+v, want WatchId=w1 Action=start ContainerName=web-1", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for the relayed event")
	}

	cancel()
	// Draining the events channel after cancel must not panic or hang;
	// relayEvents' own select on ctx.Done() is what's actually under
	// test here.
	select {
	case rt.events <- docker.Event{Action: docker.EventDie, ContainerName: "web-1"}:
	default:
	}
}

// aliasExecRuntime adds the optional alias support docker.Client has.
type aliasExecRuntime struct {
	*execRuntime
	networks map[string][]docker.ContainerNetworkDetail
	aliases  []string
}

func (f *aliasExecRuntime) ContainerNetworks(_ context.Context, id string) ([]docker.ContainerNetworkDetail, error) {
	return f.networks[id], nil
}

func (f *aliasExecRuntime) NetworkAliases(context.Context, string, string) ([]string, error) {
	return nil, errors.New("unused")
}

func (f *aliasExecRuntime) NetworkConnectAliased(_ context.Context, network, id string, aliases []string) error {
	f.networkConnectArgs, f.aliases = [2]string{network, id}, aliases
	return nil
}

func TestExecute_NetworkAliasesUnsupportedRuntime(t *testing.T) {
	rt := newExecRuntime()
	for _, req := range []*agentpb.AgentRequest{
		{Op: &agentpb.AgentRequest_ContainerNetworks{ContainerNetworks: &agentpb.ContainerNetworksRequest{ContainerId: "c1"}}},
		{Op: &agentpb.AgentRequest_NetworkConnect{NetworkConnect: &agentpb.NetworkConnectRequest{Network: "n", ContainerId: "c1", Aliases: []string{"web"}}}},
	} {
		if resp := Execute(context.Background(), rt, req, nil); resp.GetError() != ErrNetworkAliasesUnsupported.Error() {
			t.Errorf("%T: error = %q, want unsupported", req.GetOp(), resp.GetError())
		}
	}
	if rt.networkConnectArgs != [2]string{} {
		t.Errorf("connected %v without the aliases it was asked for", rt.networkConnectArgs)
	}
}
