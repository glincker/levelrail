package backup

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"github.com/glincker/levelrail/kit/netguard"
)

func TestSavedTargetS3ClientRefusesMetadataAddresses(t *testing.T) {
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer local.Close()

	head := func(endpoint string) error {
		dest := Destination{Endpoint: endpoint, Region: "us-east-1", Bucket: "b", AccessKeyID: "id", SecretAccessKey: "key"}
		client, err := newS3Client(context.Background(), dest)
		if err != nil {
			t.Fatalf("new client: %v", err)
		}
		_, err = client.HeadBucket(context.Background(), &s3.HeadBucketInput{Bucket: aws.String("b")},
			func(o *s3.Options) { o.RetryMaxAttempts = 1 })
		return err
	}

	for _, endpoint := range []string{"http://169.254.169.254", "http://[fe80::1]", "http://[fd00:ec2::254]", "http://0.0.0.0:9", "http://[::]:9"} {
		if err := head(endpoint); !errors.Is(err, netguard.ErrBlockedAddress) {
			t.Errorf("%s: got %v, want a refused address", endpoint, err)
		}
	}
	if err := head(local.URL); err != nil {
		t.Errorf("loopback endpoint: %v", err)
	}
}
