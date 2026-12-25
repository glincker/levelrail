package objectstore

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"
)

var (
	// ErrUnfinishedUnsupported means the provider does not answer the multipart calls.
	ErrUnfinishedUnsupported = errors.New("objectstore: unfinished uploads are not supported here")
	// ErrUnfinishedDenied means the storage credential may not do this.
	ErrUnfinishedDenied = errors.New("objectstore: the storage credential may not do this")
	// ErrUploadGone means the upload finished or was removed already.
	ErrUploadGone = errors.New("objectstore: the upload no longer exists")
)

// UnfinishedUpload is a multipart upload that was never completed; its parts are charged.
type UnfinishedUpload struct {
	Key      string
	UploadID string
	Started  time.Time
	// Bytes and LastPart are meaningful only when PartsKnown is true.
	Bytes      int64
	LastPart   time.Time
	PartsKnown bool
}

// LastActivity is when the upload last received data, so a long running one does not look abandoned.
func (u UnfinishedUpload) LastActivity() time.Time {
	// ref: 96e671d5f35d
	if u.LastPart.After(u.Started) {
		return u.LastPart
	}
	return u.Started
}

// unfinishedPartCalls bounds how many ListParts requests run at once.
const unfinishedPartCalls = 4

// ListUnfinished returns up to limit unfinished uploads whose key starts with prefix, oldest first.
func (c *Client) ListUnfinished(ctx context.Context, prefix string, limit int) ([]UnfinishedUpload, bool, error) {
	var out []UnfinishedUpload
	truncated := false
	stalled, err := c.eachUnfinished(ctx, prefix, func(u UnfinishedUpload) bool {
		if len(out) >= limit {
			truncated = true
			return false
		}
		out = append(out, u)
		return true
	})
	if err != nil {
		return nil, false, err
	}
	var wg sync.WaitGroup
	slots := make(chan struct{}, unfinishedPartCalls)
	for i := range out {
		slots <- struct{}{}
		wg.Add(1)
		go func(u *UnfinishedUpload) {
			defer func() { <-slots; wg.Done() }()
			_ = c.readParts(ctx, u)
		}(&out[i])
	}
	wg.Wait()
	slices.SortStableFunc(out, func(a, b UnfinishedUpload) int { return a.Started.Compare(b.Started) })
	return out, truncated || stalled, nil
}

// FindUnfinished reads one upload and its parts again from the provider, returning ErrUploadGone when it
// is not listed. PartsKnown is false when the parts could not be read.
func (c *Client) FindUnfinished(ctx context.Context, key, uploadID string) (UnfinishedUpload, error) {
	var found *UnfinishedUpload
	_, err := c.eachUnfinished(ctx, key, func(u UnfinishedUpload) bool {
		if u.Key == key && u.UploadID == uploadID {
			found = &u
			return false
		}
		return true
	})
	if err != nil {
		return UnfinishedUpload{}, err
	}
	if found == nil {
		return UnfinishedUpload{}, ErrUploadGone
	}
	if err := c.readParts(ctx, found); errors.Is(err, ErrUploadGone) {
		return UnfinishedUpload{}, err
	}
	return *found, nil
}

// AbortUnfinished removes one unfinished upload and its parts.
func (c *Client) AbortUnfinished(ctx context.Context, key, uploadID string) error {
	_, err := c.s3.AbortMultipartUpload(ctx, &s3.AbortMultipartUploadInput{Bucket: aws.String(c.bucket), Key: aws.String(key), UploadId: aws.String(uploadID)})
	if err != nil {
		return fmt.Errorf("objectstore: abort upload of %q: %w", key, unfinishedError(err))
	}
	return nil
}

// eachUnfinished reports stalled when a truncated page does not move the markers on.
func (c *Client) eachUnfinished(ctx context.Context, prefix string, visit func(UnfinishedUpload) bool) (stalled bool, err error) {
	in := &s3.ListMultipartUploadsInput{Bucket: aws.String(c.bucket), Prefix: aws.String(prefix)}
	for {
		page, err := c.s3.ListMultipartUploads(ctx, in)
		if err != nil {
			return false, fmt.Errorf("objectstore: list unfinished uploads under %q: %w", prefix, unfinishedError(err))
		}
		for _, u := range page.Uploads {
			key := aws.ToString(u.Key)
			// A provider that ignores the prefix must not expose a neighbor's uploads.
			if !strings.HasPrefix(key, prefix) {
				continue
			}
			if !visit(UnfinishedUpload{Key: key, UploadID: aws.ToString(u.UploadId), Started: aws.ToTime(u.Initiated)}) {
				return false, nil
			}
		}
		if !aws.ToBool(page.IsTruncated) {
			return false, nil
		}
		nextKey, nextID := aws.ToString(page.NextKeyMarker), aws.ToString(page.NextUploadIdMarker)
		if (nextKey == "" && nextID == "") || (nextKey == aws.ToString(in.KeyMarker) && nextID == aws.ToString(in.UploadIdMarker)) {
			return true, nil
		}
		in.KeyMarker, in.UploadIdMarker = page.NextKeyMarker, page.NextUploadIdMarker
	}
}

// readParts fills size and newest part time; on any failure they stay unknown.
func (c *Client) readParts(ctx context.Context, u *UnfinishedUpload) error {
	in := &s3.ListPartsInput{Bucket: aws.String(c.bucket), Key: aws.String(u.Key), UploadId: aws.String(u.UploadID)}
	var total int64
	var newest time.Time
	for {
		page, err := c.s3.ListParts(ctx, in)
		if err != nil {
			return unfinishedError(err)
		}
		for _, p := range page.Parts {
			total += aws.ToInt64(p.Size)
			if at := aws.ToTime(p.LastModified); at.After(newest) {
				newest = at
			}
		}
		if !aws.ToBool(page.IsTruncated) {
			u.Bytes, u.LastPart, u.PartsKnown = total, newest, true
			return nil
		}
		next := aws.ToString(page.NextPartNumberMarker)
		if next == "" || next == aws.ToString(in.PartNumberMarker) {
			return errors.New("objectstore: the part listing does not advance")
		}
		in.PartNumberMarker = page.NextPartNumberMarker
	}
}

func unfinishedError(err error) error {
	code, status := "", 0
	var api smithy.APIError
	if errors.As(err, &api) {
		code = api.ErrorCode()
	}
	var resp *smithyhttp.ResponseError
	if errors.As(err, &resp) {
		status = resp.HTTPStatusCode()
	}
	switch {
	case code == "NotImplemented" || code == "MethodNotAllowed" || code == "UnsupportedOperation" ||
		status == http.StatusNotImplemented || status == http.StatusMethodNotAllowed:
		return fmt.Errorf("%w: %w", ErrUnfinishedUnsupported, err)
	case code == "NoSuchUpload":
		return fmt.Errorf("%w: %w", ErrUploadGone, err)
	case code == "AccessDenied" || status == http.StatusForbidden || status == http.StatusUnauthorized:
		return fmt.Errorf("%w: %w", ErrUnfinishedDenied, err)
	}
	return err
}
