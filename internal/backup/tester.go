package backup

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	smithyhttp "github.com/aws/smithy-go/transport/http"
)

// Tester probes a Destination for a lightweight, non-destructive
// connectivity and credential check, the test-connection counterpart
// Uploader/Deleter above establish for real backup/prune work.
type Tester interface {
	Test(ctx context.Context, dest Destination) error
}

// ErrNotS3Endpoint means the endpoint answered with success but not as an S3 API.
var ErrNotS3Endpoint = errors.New("the endpoint did not answer like an S3 API")

// S3Tester is the real Tester, covering AWS/R2/custom endpoints the same
// way S3Uploader does, reusing newS3Client rather than building its own
// client.
type S3Tester struct{}

// Test checks dest.Bucket with HeadBucket and a one-key listing, without
// reading or writing any object.
func (S3Tester) Test(ctx context.Context, dest Destination) error {
	client, err := newS3Client(ctx, dest)
	if err != nil {
		return fmt.Errorf("backup: test %q: %w", dest.Bucket, err)
	}

	if _, err := client.HeadBucket(ctx, &s3.HeadBucketInput{
		Bucket: aws.String(dest.Bucket),
	}); err != nil {
		return fmt.Errorf("backup: test %q: %w", dest.Bucket, err)
	}

	// HEAD has no body, so a web console or proxy answering 200 passes it.
	out, err := client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
		Bucket: aws.String(dest.Bucket), MaxKeys: aws.Int32(1),
	})
	if err != nil {
		var respErr *smithyhttp.ResponseError
		if errors.As(err, &respErr) {
			switch status := respErr.HTTPStatusCode(); {
			case status == http.StatusForbidden:
				return nil
			case status < http.StatusMultipleChoices:
				return fmt.Errorf("backup: test %q: %w", dest.Bucket, ErrNotS3Endpoint)
			}
		}
		return fmt.Errorf("backup: test %q: %w", dest.Bucket, err)
	}
	if out.Name == nil && out.KeyCount == nil {
		return fmt.Errorf("backup: test %q: %w", dest.Bucket, ErrNotS3Endpoint)
	}
	return nil
}
