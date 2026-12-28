package backup

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	smithyhttp "github.com/aws/smithy-go/transport/http"
)

type s3Storage struct {
	client      *s3.Client
	bucket      string
	destination string
}

func (s s3Storage) DestinationID() string { return s.destination }

// StorageProvider opens a target's bucket for the storage check.
func (t *TargetTester) StorageProvider(ctx context.Context, targetID string) (StorageProvider, error) {
	// ref: dc9d1d54d9e3
	target, err := t.Store.GetBackupTarget(ctx, targetID)
	if err != nil {
		return nil, fmt.Errorf("get backup target %q: %w", targetID, err)
	}
	probe := Destination{Endpoint: target.Endpoint}
	if target.Peer || keyless(target.Endpoint) || probe.IsAzure() || probe.IsCloudDrive() || probe.IsSFTP() || probe.IsWebDAV() {
		return nil, ErrStorageCheckUnsupported
	}
	dest, err := t.resolve(ctx, targetID)
	if err != nil {
		return nil, err
	}
	client, err := newS3Client(ctx, dest)
	if err != nil {
		return nil, fmt.Errorf("backup: open %q: %w", dest.Bucket, err)
	}
	return s3Storage{client: client, bucket: dest.Bucket, destination: destinationID(dest)}, nil
}

func (s s3Storage) ListObjects(ctx context.Context, prefix, token string, limit int) ([]StoredObject, string, error) {
	in := &s3.ListObjectsV2Input{Bucket: aws.String(s.bucket), Prefix: aws.String(prefix), MaxKeys: aws.Int32(int32(limit))} //nolint:gosec // bounded page size
	if token != "" {
		in.ContinuationToken = aws.String(token)
	}
	page, err := s.client.ListObjectsV2(ctx, in)
	if err != nil {
		return nil, "", fmt.Errorf("list objects in %q: %w", s.bucket, err)
	}
	out := make([]StoredObject, 0, len(page.Contents))
	for _, o := range page.Contents {
		out = append(out, StoredObject{Key: aws.ToString(o.Key), Size: aws.ToInt64(o.Size), Modified: aws.ToTime(o.LastModified)})
	}
	next := ""
	if aws.ToBool(page.IsTruncated) {
		next = aws.ToString(page.NextContinuationToken)
	}
	return out, next, nil
}

func (s s3Storage) ListUploads(ctx context.Context, prefix string, limit int) ([]UnfinishedUpload, bool, error) {
	var out []UnfinishedUpload
	pager := s3.NewListMultipartUploadsPaginator(s.client, &s3.ListMultipartUploadsInput{Bucket: aws.String(s.bucket), Prefix: aws.String(prefix)})
	for pager.HasMorePages() {
		page, err := pager.NextPage(ctx)
		if err != nil {
			return nil, false, fmt.Errorf("list unfinished uploads in %q: %w", s.bucket, err)
		}
		for _, u := range page.Uploads {
			if len(out) >= limit {
				return out, true, nil
			}
			item := UnfinishedUpload{Key: aws.ToString(u.Key), UploadID: aws.ToString(u.UploadId), Started: aws.ToTime(u.Initiated)}
			item.Bytes = s.partBytes(ctx, item)
			out = append(out, item)
		}
	}
	return out, false, nil
}

// partBytes is best effort: a provider that refuses it reports the upload with no size.
func (s s3Storage) partBytes(ctx context.Context, u UnfinishedUpload) int64 {
	var total int64
	pager := s3.NewListPartsPaginator(s.client, &s3.ListPartsInput{Bucket: aws.String(s.bucket), Key: aws.String(u.Key), UploadId: aws.String(u.UploadID)})
	for pager.HasMorePages() {
		page, err := pager.NextPage(ctx)
		if err != nil {
			return total
		}
		for _, p := range page.Parts {
			total += aws.ToInt64(p.Size)
		}
	}
	return total
}

func (s s3Storage) OldVersions(ctx context.Context, limit int) (int, int64, bool, error) {
	var count, seen int
	var bytes int64
	in := &s3.ListObjectVersionsInput{Bucket: aws.String(s.bucket)}
	for {
		page, err := s.client.ListObjectVersions(ctx, in)
		if err != nil {
			return 0, 0, false, fmt.Errorf("list object versions in %q: %w", s.bucket, err)
		}
		for _, v := range page.Versions {
			seen++
			if !aws.ToBool(v.IsLatest) {
				count++
				bytes += aws.ToInt64(v.Size)
			}
		}
		if !aws.ToBool(page.IsTruncated) {
			return count, bytes, false, nil
		}
		if seen >= limit || ctx.Err() != nil {
			return count, bytes, true, nil
		}
		in.KeyMarker, in.VersionIdMarker = page.NextKeyMarker, page.NextVersionIdMarker
	}
}

func (s s3Storage) Protection(ctx context.Context) (StorageProtection, error) {
	var p StorageProtection
	ver, err := s.client.GetBucketVersioning(ctx, &s3.GetBucketVersioningInput{Bucket: aws.String(s.bucket)})
	if err == nil {
		p.Versioning, p.VersioningKnown = string(ver.Status), true
	}
	lock, lerr := s.client.GetObjectLockConfiguration(ctx, &s3.GetObjectLockConfigurationInput{Bucket: aws.String(s.bucket)})
	if lerr == nil && lock.ObjectLockConfiguration != nil {
		p.ObjectLock = lock.ObjectLockConfiguration.ObjectLockEnabled == s3types.ObjectLockEnabledEnabled
	}
	if err != nil {
		return p, fmt.Errorf("read versioning of %q: %w", s.bucket, err)
	}
	return p, nil
}

func (s s3Storage) Delete(ctx context.Context, key string) error {
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)})
	if err == nil {
		return nil
	}
	// Only a 4xx answer proves nothing was deleted; a timeout or a server error proves nothing.
	var answer *smithyhttp.ResponseError
	if errors.As(err, &answer) {
		if code := answer.HTTPStatusCode(); code >= http.StatusBadRequest && code < http.StatusInternalServerError && code != http.StatusRequestTimeout {
			return fmt.Errorf("%w: %q: %w", ErrStorageDeleteRefused, key, err)
		}
	}
	return fmt.Errorf("delete %q: %w", key, err)
}
