package objectstore

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/objectstore/objectstoretest"
	"github.com/glincker/levelrail/kit/netguard"
)

func newTestClient(t *testing.T, srv *objectstoretest.Server, bucket string) *Client {
	t.Helper()
	c, err := New(Config{Endpoint: srv.URL, Region: "auto", Bucket: bucket, AccessKeyID: "k", SecretAccessKey: "s", PathStyle: true, MaxAttempts: 1})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return c
}

func TestProbe(t *testing.T) {
	t.Setenv(netguard.AllowPrivateEnv, "true")

	tests := []struct {
		name       string
		setup      func(*objectstoretest.Server)
		bucket     string
		wantOK     bool
		wantReason string
		wantSteps  int
	}{
		{name: "healthy", bucket: "b", wantOK: true, wantSteps: 3},
		{name: "put fails", setup: func(s *objectstoretest.Server) { s.FailPuts = true }, bucket: "b", wantReason: ReasonUnknown, wantSteps: 1},
		{name: "bad credentials", setup: func(s *objectstoretest.Server) { s.RejectAuth = true }, bucket: "b", wantReason: ReasonInvalidCredentials, wantSteps: 1},
		{name: "missing bucket", bucket: "other", wantReason: ReasonBucketNotFound, wantSteps: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := objectstoretest.New("b")
			defer srv.Close()
			if tt.setup != nil {
				tt.setup(srv)
			}
			res := Probe(context.Background(), newTestClient(t, srv, tt.bucket))
			if res.OK != tt.wantOK || res.Reason != tt.wantReason || len(res.Steps) != tt.wantSteps {
				t.Fatalf("got ok=%v reason=%q steps=%d msg=%q, want ok=%v reason=%q steps=%d", res.OK, res.Reason, len(res.Steps), res.Message, tt.wantOK, tt.wantReason, tt.wantSteps)
			}
			if tt.wantReason == ReasonUnknown && res.Message != unknownFailureMessage {
				t.Fatalf("message = %q, want the fixed sentence", res.Message)
			}
			if len(srv.Keys()) != 0 {
				t.Fatalf("probe left objects behind: %v", srv.Keys())
			}
		})
	}
}

func TestProbeBlocksInternalEndpoint(t *testing.T) {
	t.Setenv(netguard.AllowPrivateEnv, "false")
	srv := objectstoretest.New("b")
	defer srv.Close()
	res := Probe(context.Background(), newTestClient(t, srv, "b"))
	if res.OK || res.Reason != ReasonEndpointBlocked {
		t.Fatalf("got ok=%v reason=%q msg=%q, want endpoint_blocked", res.OK, res.Reason, res.Message)
	}
}

func TestResolve(t *testing.T) {
	tests := []struct {
		name         string
		preset       string
		endpoint     string
		region       string
		account      string
		wantEndpoint string
		wantRegion   string
		wantErr      bool
	}{
		{name: "r2 from account", preset: PresetR2, account: "abc123", wantEndpoint: "https://abc123.r2.cloudflarestorage.com", wantRegion: "auto"},
		{name: "r2 needs account", preset: PresetR2, wantErr: true},
		{name: "b2 region template", preset: PresetB2, region: "us-west-004", wantEndpoint: "https://s3.us-west-004.backblazeb2.com", wantRegion: "us-west-004"},
		{name: "b2 needs region", preset: PresetB2, wantErr: true},
		{name: "wasabi default region", preset: PresetWasabi, wantEndpoint: "https://s3.us-east-1.wasabisys.com", wantRegion: "us-east-1"},
		{name: "gcs fixed endpoint", preset: PresetGCS, wantEndpoint: "https://storage.googleapis.com", wantRegion: "auto"},
		{name: "tigris fixed endpoint", preset: PresetTigris, wantEndpoint: "https://t3.storage.dev", wantRegion: "auto"},
		{name: "oracle namespace and region", preset: PresetOracle, account: "axabc", region: "eu-frankfurt-1", wantEndpoint: "https://axabc.compat.objectstorage.eu-frankfurt-1.oraclecloud.com", wantRegion: "eu-frankfurt-1"},
		{name: "oracle needs namespace", preset: PresetOracle, region: "eu-frankfurt-1", wantErr: true},
		{name: "aws no endpoint", preset: PresetAWS, region: "eu-west-1", wantRegion: "eu-west-1"},
		{name: "minio needs endpoint", preset: PresetMinIO, wantErr: true},
		{name: "minio endpoint trimmed", preset: PresetMinIO, endpoint: "http://minio.local:9000/", wantEndpoint: "http://minio.local:9000", wantRegion: "us-east-1"},
		{name: "bad scheme", preset: PresetCustom, endpoint: "ftp://x", wantErr: true},
		{name: "embedded creds", preset: PresetCustom, endpoint: "https://user@x.com", wantErr: true},
		{name: "unknown preset", preset: "nope", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Resolve(tt.preset, tt.endpoint, tt.region, tt.account)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if err == nil && (got.Endpoint != tt.wantEndpoint || got.Region != tt.wantRegion) {
				t.Fatalf("got %+v, want endpoint %q region %q", got, tt.wantEndpoint, tt.wantRegion)
			}
		})
	}
}

func TestGCSPresetIsPathStyle(t *testing.T) {
	p, ok := PresetByID(PresetGCS)
	if !ok || !p.PathStyle || p.Provider != "custom" || p.DefaultRegion != "auto" || p.EndpointTemplate != "https://storage.googleapis.com" {
		t.Fatalf("gcs preset = %+v, ok=%v", p, ok)
	}
}

func TestTigrisPresetIsVirtualHosted(t *testing.T) {
	p, ok := PresetByID(PresetTigris)
	if !ok || p.PathStyle || p.NeedsEndpoint {
		t.Fatalf("tigris preset = %+v, ok=%v", p, ok)
	}
}

func TestClassifyUnknownLogsWithoutSecrets(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	defer slog.SetDefault(prev)

	raw := errors.New(`odd failure: Get "https://user:hunter2@host.example/b?X-Amz-Signature=deadbeef": boom`)
	reason, msg := Classify(raw)
	if reason != ReasonUnknown || msg != unknownFailureMessage {
		t.Fatalf("Classify = %q %q", reason, msg)
	}
	out := buf.String()
	if !strings.Contains(out, "boom") {
		t.Fatalf("raw error not logged: %s", out)
	}
	for _, secret := range []string{"hunter2", "deadbeef"} {
		if strings.Contains(out, secret) {
			t.Fatalf("log leaks %q: %s", secret, out)
		}
	}
}
