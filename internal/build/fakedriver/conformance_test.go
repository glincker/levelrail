package fakedriver_test

import (
	"context"
	"errors"
	"flag"
	"os"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/proto"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/build/driverpb"
	"github.com/glincker/levelrail/internal/build/drivertest"
	"github.com/glincker/levelrail/internal/build/fakedriver"
)

var update = flag.Bool("update", false, "rewrite the golden event stream")

const (
	testSecret   = "s3cr3t-value-0042"
	goldenPath   = "../drivertest/testdata/golden_success.jsonl"
	goldenBuild  = "golden-build"
	slowTag      = "slow:latest"
	failTag      = "fail:latest"
	okTag        = "ok:latest"
	testWaitCap  = 20 * time.Second
	stepDelay    = 15 * time.Millisecond
	teardownWait = 40 * time.Millisecond
)

func config() fakedriver.Config {
	return fakedriver.Config{ByTag: map[string]fakedriver.Scenario{
		slowTag: {Steps: fakedriver.SlowSteps(), StepDelay: stepDelay, CancelTeardown: teardownWait},
	}}
}

func dial(t *testing.T, srv *fakedriver.Server, opts ...build.GRPCDriverOption) *build.GRPCDriver {
	t.Helper()
	sock := srv.Start(t)
	ctx, cancel := context.WithTimeout(context.Background(), testWaitCap)
	defer cancel()
	d, err := build.DialGRPCDriver(ctx, sock, opts...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d
}

func refs(id string) (string, bool) { return "file:/run/secrets/" + id, true }

func TestConformanceThroughGRPCDriver(t *testing.T) {
	drivertest.Conformance(t, func(t *testing.T) drivertest.Subject {
		cfg := config()
		cfg.ByTag[failTag] = fakedriver.Scenario{
			Steps: []*driverpb.BuildEvent{
				fakedriver.StageStart("source"),
				fakedriver.StageEnd("source", "boom"),
			},
			Terminal: fakedriver.FailureFrame(driverpb.FailureCode_FAILURE_CODE_BUILD_FAILED, "boom", false),
		}
		srv := fakedriver.New(cfg)
		d := dial(t, srv, build.WithDriverSecretRefs(refs))
		ctx := t.TempDir()
		return drivertest.Subject{
			Driver:      d,
			Request:     build.Request{ContextDir: ctx, Tag: okTag, Secrets: map[string][]byte{"tok": []byte(testSecret)}},
			SlowRequest: build.Request{ContextDir: ctx, Tag: slowTag},
			FailRequest: build.Request{ContextDir: ctx, Tag: failTag},
			Secret:      testSecret,
			Working:     srv.Running,
		}
	})
}

func TestUnsupportedProtocolVersionRejected(t *testing.T) {
	srv := fakedriver.New(fakedriver.Config{ProtocolVersion: 2})
	sock := srv.Start(t)
	_, err := build.DialGRPCDriver(context.Background(), sock)
	if !errors.Is(err, build.ErrDriverProtocol) || !strings.Contains(err.Error(), "version 2") {
		t.Fatalf("want a protocol error naming version 2, got %v", err)
	}
}

func TestTerminalFrameRule(t *testing.T) {
	cases := map[string]fakedriver.Scenario{
		"no terminal":         {OmitTerminal: true},
		"duplicate terminal":  {DuplicateTerminal: true},
		"data after terminal": {ExtraAfterTerminal: true},
	}
	for name, sc := range cases {
		t.Run(name, func(t *testing.T) {
			d := dial(t, fakedriver.New(fakedriver.Config{Default: sc}))
			res, err := d.Build(context.Background(), build.Request{ContextDir: t.TempDir(), Tag: okTag}, nil)
			if res != nil || !errors.Is(err, build.ErrDriverTerminalFrame) {
				t.Fatalf("want terminal frame error, got %v and %v", res, err)
			}
		})
	}
}

func TestFailureFrameSurfacesCodeAndRetry(t *testing.T) {
	srv := fakedriver.New(fakedriver.Config{Default: fakedriver.Scenario{
		Terminal: fakedriver.FailureFrame(driverpb.FailureCode_FAILURE_CODE_RESOURCE_EXHAUSTED, "disk full", true),
	}})
	d := dial(t, srv)
	_, err := d.Build(context.Background(), build.Request{ContextDir: t.TempDir(), Tag: okTag}, nil)
	var f *build.DriverFailure
	if !errors.As(err, &f) || f.Code != "resource_exhausted" || !f.Retryable {
		t.Fatalf("want retryable resource_exhausted failure, got %v", err)
	}
}

func TestSecretsTravelOnlyByReference(t *testing.T) {
	srv := fakedriver.New(fakedriver.Config{})
	d := dial(t, srv, build.WithDriverSecretRefs(refs))
	req := build.Request{ContextDir: t.TempDir(), Tag: okTag, Secrets: map[string][]byte{"tok": []byte(testSecret)}}
	if _, err := d.Build(context.Background(), req, nil); err != nil {
		t.Fatal(err)
	}
	got := srv.Requests()
	if len(got) != 1 {
		t.Fatalf("want 1 request, got %d", len(got))
	}
	if txt := prototext.Format(got[0]); strings.Contains(txt, testSecret) || !strings.Contains(txt, "file:/run/secrets/tok") {
		t.Fatalf("request must carry the reference and never the value:\n%s", txt)
	}

	bare := dial(t, fakedriver.New(fakedriver.Config{}))
	if _, err := bare.Build(context.Background(), req, nil); !errors.Is(err, build.ErrDriverSecretRef) {
		t.Fatalf("a secret with no reference must be refused, got %v", err)
	}
}

func TestStageCacheMergedIntoEndEvent(t *testing.T) {
	d := dial(t, fakedriver.New(fakedriver.Config{}))
	var evs []build.ProgressEvent
	if _, err := d.Build(context.Background(), build.Request{ContextDir: t.TempDir(), Tag: okTag}, func(e build.ProgressEvent) { evs = append(evs, e) }); err != nil {
		t.Fatal(err)
	}
	for _, e := range evs {
		if e.Completed && e.Stage == "install" && (e.CacheState != build.CacheStateHit || !e.Cached) {
			t.Fatalf("install end should carry the hit: %+v", e)
		}
		if e.Completed && e.Stage == "build" && e.CacheState != build.CacheStateMiss {
			t.Fatalf("build end should carry the miss: %+v", e)
		}
	}
}

func TestGoldenStreamIsValidAndReplayable(t *testing.T) {
	if *update {
		events := recordStream(t)
		b, err := drivertest.MarshalGolden(events)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(goldenPath, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	golden, err := drivertest.LoadGolden(goldenPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := drivertest.ValidateStream(golden); err != nil {
		t.Fatalf("golden stream invalid: %v", err)
	}
	live := recordStream(t)
	if len(live) != len(golden) {
		t.Fatalf("live stream has %d frames, golden %d", len(live), len(golden))
	}
	for i := range live {
		if !proto.Equal(live[i], golden[i]) {
			t.Fatalf("frame %d differs from golden", i)
		}
	}
}

func TestValidateStreamRejectsBrokenStreams(t *testing.T) {
	done := fakedriver.DoneFrame("x")
	cases := map[string][]*driverpb.BuildEvent{
		"no terminal":       {fakedriver.StageStart("source"), fakedriver.StageEnd("source", "")},
		"two terminals":     {done, done},
		"event after done":  {done, fakedriver.LogLine("source", "stdout", "x")},
		"log without stage": {fakedriver.LogLine("", "stdout", "x"), done},
		"cache for unknown": {fakedriver.CacheFrame("build", driverpb.CacheState_CACHE_STATE_HIT), done},
		"unpaired start":    {fakedriver.StageStart("source"), done},
		"invented stage":    {fakedriver.StageStart("compile"), fakedriver.StageEnd("compile", ""), done},
		"out of order":      {fakedriver.StageStart("build"), fakedriver.StageStart("source"), done},
	}
	for name, evs := range cases {
		if err := drivertest.ValidateStream(evs); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

// recordStream reads the raw frames of a successful build, with the build id pinned.
func recordStream(t *testing.T) []*driverpb.BuildEvent {
	t.Helper()
	sock := fakedriver.New(fakedriver.Config{}).Start(t)
	conn, err := grpc.NewClient("unix:"+sock, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), testWaitCap)
	defer cancel()
	st, err := driverpb.NewBuildDriverClient(conn).Build(ctx, &driverpb.BuildRequest{BuildId: goldenBuild, Tag: okTag})
	if err != nil {
		t.Fatal(err)
	}
	var out []*driverpb.BuildEvent
	for {
		ev, err := st.Recv()
		if err != nil {
			break
		}
		out = append(out, ev)
	}
	return out
}
