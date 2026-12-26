package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/agent/agentpb"
	"github.com/glincker/levelrail/internal/hostpatch"
)

type hostPatchFake struct{ ran []string }

func (f *hostPatchFake) Run(_ context.Context, _ []string, name string, args ...string) ([]byte, int, error) {
	f.ran = append(f.ran, name+" "+strings.Join(args, " "))
	if name == hostpatch.BinAptGet {
		return []byte("Inst openssl [1.0] (1.1 Ubuntu:24.04/noble-security [amd64])\n"), 0, nil
	}
	return nil, 0, nil
}

func (f *hostPatchFake) FileExists(path string) bool { return path == hostpatch.BinAptGet }

func (f *hostPatchFake) UnderSystemd() bool { return true }

func TestHostPatchAgentRefusals(t *testing.T) {
	fake := &hostPatchFake{}
	h := newHostPatcher(fake)
	h.goos, h.env = "linux", func(string) string { return "" }
	res, err := h.handle(context.Background(), hostpatch.Request{Verb: hostpatch.VerbApply, RunID: "0123456789abcdef", Fingerprint: strings.Repeat("0", 64)})
	if err != nil || res.Code != hostpatch.CodeStale {
		t.Fatalf("stale apply: code = %q, err = %v", res.Code, err)
	}
	for _, c := range fake.ran {
		if strings.HasPrefix(c, hostpatch.BinSystemdRun) {
			t.Fatalf("stale apply started an install: %s", c)
		}
	}
	if _, err := h.handle(context.Background(), hostpatch.Request{Verb: hostpatch.VerbStatus, RunID: "x; reboot"}); err == nil {
		t.Fatal("status accepted a free form run id")
	}
	h.env = func(k string) string {
		if k == EnvOSUpdates {
			return "off"
		}
		return ""
	}
	fake.ran = nil
	res, err = h.handle(context.Background(), hostpatch.Request{Verb: hostpatch.VerbPreview, Refresh: true})
	if err != nil || res.Code != hostpatch.CodeDisabled || len(fake.ran) != 0 {
		t.Fatalf("switched off: code = %q, ran = %v, err = %v", res.Code, fake.ran, err)
	}
	if _, err := executeHostPatch(context.Background(), &agentpb.HostPatchRequest{Body: []byte(`{"verb":"preview","command":"id"}`)}); err == nil {
		t.Fatal("unknown field accepted")
	}
}
