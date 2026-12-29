package agent

import (
	"context"
	"errors"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/agent/agentpb"
	"github.com/glincker/levelrail/internal/cloudmeta"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/nodepreflight"
)

type pingRuntime struct {
	docker.Runtime
	err error
	ver string
}

func (p pingRuntime) Ping(context.Context) error                    { return p.err }
func (p pingRuntime) ServerVersion(context.Context) (string, error) { return p.ver, nil }

func offlineCloud() cloudmeta.Config {
	d := "http://127.0.0.1:1"
	return cloudmeta.Config{Bases: cloudmeta.Bases{AWS: d, GCP: d, Azure: d, Hetzner: d, DigitalOcean: d}, Timeout: 200 * time.Millisecond}
}

func TestOnboardingPBRoundTrip(t *testing.T) {
	at := time.Unix(1700000000, 123)
	in := OnboardingReport{
		Cloud:    cloudmeta.Info{Provider: "aws", Region: "eu-west-1", Zone: "eu-west-1a", InstanceID: "i-1", Source: cloudmeta.SourceMetadata},
		Disabled: true,
		Facts: nodepreflight.Facts{
			OS: "linux", Arch: "arm64", DockerOK: true, DockerVersion: "27", WireGuardKernel: true,
			MeshEnabled: true, MeshPort: 51820, MeshPortBindable: true, DiskTotalBytes: 10, DiskFreeBytes: 4,
			AgentTime: at, Provider: "aws",
		},
	}
	out := onboardingFromPB(onboardingToPB(in))
	if out.Cloud != in.Cloud || out.Facts != in.Facts || out.Disabled != in.Disabled {
		t.Fatalf("round trip lost data:\n got %+v\nwant %+v", out, in)
	}
}

func TestOnboardingProbeReportsDockerDown(t *testing.T) {
	probe := NewOnboardingProbe(pingRuntime{err: errors.New("daemon not running")}, t.TempDir(), true, offlineCloud())
	r := probe(context.Background())
	if r.Facts.DockerOK || r.Facts.DockerError != "daemon not running" {
		t.Errorf("docker facts = %+v", r.Facts)
	}
	if r.Cloud.Found() {
		t.Errorf("an offline host must report no cloud, got %+v", r.Cloud)
	}
	if r.Facts.DiskTotalBytes == 0 || r.Facts.OS == "" || r.Facts.Arch == "" || r.Facts.AgentTime.IsZero() {
		t.Errorf("host facts missing: %+v", r.Facts)
	}
}

func TestOnboardingProbeVersionAndOverride(t *testing.T) {
	cfg := offlineCloud()
	cfg.Override = cloudmeta.Info{Provider: "home", Zone: "rack-1"}
	probe := NewOnboardingProbe(pingRuntime{ver: "27.3.1"}, t.TempDir(), false, cfg)
	r := probe(context.Background())
	if !r.Facts.DockerOK || r.Facts.DockerVersion != "27.3.1" {
		t.Errorf("docker facts = %+v", r.Facts)
	}
	if r.Cloud.Provider != "home" || r.Cloud.Zone != "rack-1" || r.Cloud.Source != cloudmeta.SourceEnv {
		t.Errorf("cloud = %+v", r.Cloud)
	}
}

func TestUDPPortFreeSeesAHeldPort(t *testing.T) {
	pc, err := net.ListenPacket("udp", ":0")
	if err != nil {
		t.Skip("cannot bind udp here")
	}
	defer func() { _ = pc.Close() }()
	port := pc.LocalAddr().(*net.UDPAddr).Port
	if udpPortFree(port) {
		t.Error("udpPortFree reported a held port as free")
	}
}

func TestOnboardingLoopSendsImmediatelyThenOnTick(t *testing.T) {
	var mu sync.Mutex
	var got []*agentpb.OnboardingReport
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	probe := func(context.Context) OnboardingReport {
		return OnboardingReport{Facts: nodepreflight.Facts{OS: "linux"}}
	}
	go func() {
		defer close(done)
		onboardingLoop(ctx, probe, 20*time.Millisecond, func(m *agentpb.AgentMessage) error {
			mu.Lock()
			defer mu.Unlock()
			got = append(got, m.GetOnboarding())
			return nil
		})
	}()
	deadline := time.After(2 * time.Second)
	for {
		mu.Lock()
		n := len(got)
		mu.Unlock()
		if n >= 3 {
			break
		}
		select {
		case <-deadline:
			t.Fatalf("only %d reports", n)
		case <-time.After(5 * time.Millisecond):
		}
	}
	cancel()
	<-done
	if got[0].GetOs() != "linux" {
		t.Errorf("first report = %+v", got[0])
	}
}

func TestOnboardingLoopStopsWhenSendFails(t *testing.T) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		onboardingLoop(context.Background(), func(context.Context) OnboardingReport { return OnboardingReport{} }, time.Hour,
			func(*agentpb.AgentMessage) error { return errors.New("stream closed") })
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("loop kept running after the stream closed")
	}
}

func TestOnboardingStoreKeepsLatest(t *testing.T) {
	st := NewOnboardingStore()
	now := time.Now()
	st.SetNodeOnboarding("n1", OnboardingReport{Facts: nodepreflight.Facts{Arch: "amd64"}}, now)
	st.SetNodeOnboarding("n1", OnboardingReport{Facts: nodepreflight.Facts{Arch: "arm64"}}, now.Add(time.Second))
	got, ok := st.Get("n1")
	if !ok || got.Report.Facts.Arch != "arm64" || len(st.Snapshot()) != 1 {
		t.Fatalf("got %+v ok=%v", got, ok)
	}
	if _, ok := st.Get("missing"); ok {
		t.Error("unknown node returned a report")
	}
	if got.Stale(now.Add(time.Minute)) || !got.Stale(now.Add(time.Hour)) {
		t.Error("staleness window is wrong")
	}
}

func TestOnboardingIntervalFromEnv(t *testing.T) {
	look := func(v string) func(string) (string, bool) {
		return func(string) (string, bool) { return v, v != "" }
	}
	if OnboardingIntervalFromEnv(look("")) != defaultOnboardingInterval ||
		OnboardingIntervalFromEnv(look("bogus")) != defaultOnboardingInterval ||
		OnboardingIntervalFromEnv(look("15s")) != 15*time.Second {
		t.Error("interval parsing is wrong")
	}
}

func TestOnboardingPBHostFactsRoundTripAndBounds(t *testing.T) {
	in := OnboardingReport{Facts: nodepreflight.Facts{
		Platform: nodepreflight.HostPlatform{Kind: nodepreflight.PlatformSynology, Version: "7.2.2-72806", Confidence: nodepreflight.ConfidenceConfirmed, Source: nodepreflight.SourceVersionFile},
		Docker:   &nodepreflight.DockerCapabilities{NoCPUShares: true, PidsLimit: true, CgroupVersion: "1", StorageDriver: "btrfs", RootDir: "/volume1/@docker"},
	}}
	got := onboardingFromPB(onboardingToPB(in)).Facts
	if got.Platform != in.Facts.Platform || got.Docker == nil || *got.Docker != *in.Facts.Docker {
		t.Fatalf("got %+v %+v", got.Platform, got.Docker)
	}
	old := onboardingFromPB(&agentpb.OnboardingReport{HostPlatform: "admin"}).Facts
	if old.Docker != nil || old.Platform.Kind != "" {
		t.Errorf("old or hostile agent: %+v %+v", old.Platform, old.Docker)
	}
}

func TestOnboardingOSFactsRoundTripAndScrubbed(t *testing.T) {
	files := map[string]string{
		"/etc/os-release":            "ID=ubuntu\nVERSION_ID=\"20.04\"\nPRETTY_NAME=\"Ubuntu 20.04 LTS\"\n",
		"/proc/sys/kernel/osrelease": "5.4.0-200-generic\n",
	}
	var f nodepreflight.Facts
	read := func(n string) ([]byte, error) {
		if v, ok := files[n]; ok {
			return []byte(v), nil
		}
		return nil, os.ErrNotExist
	}
	readOSFacts(read, &f)
	got := onboardingFromPB(onboardingToPB(OnboardingReport{Facts: f})).Facts
	if got.OSID != "ubuntu" || got.OSVersion != "20.04" || got.OSName != "Ubuntu 20.04 LTS" || got.Kernel != "5.4.0-200-generic" {
		t.Errorf("got %+v", got)
	}
	hostile := onboardingFromPB(&agentpb.OnboardingReport{OsName: "a\x1b\n" + strings.Repeat("b", 500)}).Facts.OSName
	if len(hostile) > 128 || strings.ContainsAny(hostile, "\x1b\n") {
		t.Errorf("not scrubbed: %q", hostile)
	}
	files["/.dockerenv"] = ""
	var boxed nodepreflight.Facts
	readOSFacts(read, &boxed)
	if boxed.OSID != "" || boxed.Kernel == "" {
		t.Errorf("container must not report its image as the server: %+v", boxed)
	}
}

func TestOnboardingPBEngineRuntimeRoundTripAndBounds(t *testing.T) {
	want := nodepreflight.EngineRuntime{Runc: "1.1.12-0ubuntu3", Containerd: "v1.7.2", OS: "Ubuntu 24.04", Engine: "docker"}
	got := onboardingFromPB(onboardingToPB(OnboardingReport{Facts: nodepreflight.Facts{Runtime: want}})).Facts.Runtime
	if got != want {
		t.Errorf("got %+v", got)
	}
	bad := onboardingFromPB(&agentpb.OnboardingReport{
		RuncVersion: "1.1.1\n" + strings.Repeat("x", 10), ContainerdVersion: "1.2.3" + strings.Repeat("a", 100),
		OciRuntime: "crun; rm -rf", EngineKind: "other",
	}).Facts.Runtime
	if bad != (nodepreflight.EngineRuntime{}) {
		t.Errorf("hostile fields kept: %+v", bad)
	}
	if old := onboardingFromPB(&agentpb.OnboardingReport{}).Facts.Runtime; old != (nodepreflight.EngineRuntime{}) {
		t.Errorf("old agent: %+v", old)
	}
}
