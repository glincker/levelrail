package cloudcontract

import (
	"context"
	"encoding/base64"
	"fmt"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/glincker/levelrail/internal/plugin/fakecloud"
	"github.com/glincker/levelrail/internal/plugin/pluginpb"
)

const goodCred = "tok-kit-GOOD-7421" //nolint:gosec // fake value

func TestKitPassesOnTheReferencePlugin(t *testing.T) {
	svc := fakecloud.New(fakecloud.Config{})
	tg := Target{Client: Dial(t, svc), Credential: []byte(goodCred), BadCredential: []byte(fakecloud.FaultBadCredential), CreateCalls: svc.CreateCalls}
	Run(t, tg)
}

// broken is the reference plugin with one deliberate contract violation.
type broken struct {
	*fakecloud.Service
	fault string
	seq   int
}

func (b *broken) ValidateCredential(ctx context.Context, in *pluginpb.ValidateCredentialRequest) (*pluginpb.ValidateCredentialResponse, error) {
	r, err := b.Service.ValidateCredential(ctx, in)
	if b.fault == "echo" && r != nil {
		r.Detail = "rejected " + base64.StdEncoding.EncodeToString(in.GetCredential())
	}
	return r, err
}

func (b *broken) CreateServer(ctx context.Context, in *pluginpb.CreateCloudServerRequest) (*pluginpb.CreateCloudServerResponse, error) {
	if b.fault == "dup" {
		b.seq++
		in.ProvisionId += fmt.Sprintf("-%d", b.seq)
	}
	return b.Service.CreateServer(ctx, in)
}

func (b *broken) DeleteServer(ctx context.Context, in *pluginpb.DeleteCloudServerRequest) (*pluginpb.DeleteCloudServerResponse, error) {
	if b.fault == "delete" {
		if g, _ := b.Service.GetServer(ctx, &pluginpb.GetCloudServerRequest{Credential: in.GetCredential(), ServerId: in.GetServerId()}); g.GetState() == pluginpb.CloudServerState_CLOUD_SERVER_STATE_GONE {
			return nil, status.Error(codes.Internal, "already deleted")
		}
	}
	return b.Service.DeleteServer(ctx, in)
}

func (b *broken) ListSizes(ctx context.Context, in *pluginpb.ListCloudSizesRequest) (*pluginpb.ListCloudSizesResponse, error) {
	r, err := b.Service.ListSizes(ctx, in)
	if b.fault == "price" && r != nil {
		r.Sizes[0].MonthlyPrice = 4.3800005
	}
	return r, err
}

func (b *broken) GetServer(ctx context.Context, in *pluginpb.GetCloudServerRequest) (*pluginpb.GetCloudServerResponse, error) {
	r, err := b.Service.GetServer(ctx, in)
	if b.fault == "leakerr" && err == nil {
		return nil, status.Error(codes.Internal, "failed with token "+string(in.GetCredential()))
	}
	return r, err
}

func TestKitCatchesEachViolation(t *testing.T) {
	cases := map[string]string{
		"echo": "validate_rejects_bad_credential_and_never_echoes_it", "dup": "create_idempotent_by_host_tag",
		"delete": "get_and_delete_idempotent", "price": "prices_are_integer_micros_with_currency", "leakerr": "errors_never_contain_the_credential",
	}
	for fault, check := range cases {
		t.Run(fault, func(t *testing.T) {
			tg := Target{Client: Dial(t, &broken{Service: fakecloud.New(fakecloud.Config{}), fault: fault}), Credential: []byte(goodCred), BadCredential: []byte(fakecloud.FaultBadCredential)}
			for _, c := range Checks() {
				err := c.Run(context.Background(), tg)
				if c.Name == check && err == nil {
					t.Fatalf("%s passed a plugin with fault %q", c.Name, fault)
				}
			}
		})
	}
}
