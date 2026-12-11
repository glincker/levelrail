package objectstorage

import (
	"context"
	"fmt"
	"net/http"

	"github.com/glincker/levelrail/internal/objectstore"
)

// AdminAPI is the gateway account and bucket administration the controller needs.
type AdminAPI interface {
	ListAccounts(ctx context.Context) ([]string, error)
	CreateAccount(ctx context.Context, acc objectstore.Account) error
	SetAccountSecret(ctx context.Context, acc objectstore.Account) error
	DeleteAccount(ctx context.Context, access string) error
	ListBuckets(ctx context.Context) ([]objectstore.BucketOwner, error)
	CreateBucket(ctx context.Context, name, owner string) error
	SetBucketOwner(ctx context.Context, name, owner string) error
}

// BucketAPI is the S3 surface the controller uses on one bucket.
type BucketAPI interface {
	DeleteBucketPolicy(ctx context.Context) error
	ResetACL(ctx context.Context) error
	DeleteCORS(ctx context.Context) error
	PutCORS(ctx context.Context, rules []objectstore.CORSRule) error
	DeletePrefix(ctx context.Context, prefix string) (objectstore.SweepResult, error)
	DeleteBucket(ctx context.Context) error
}

// Gateway reaches the running gateway at its loopback endpoint.
type Gateway interface {
	Healthy(ctx context.Context) error
	Admin(root objectstore.Account) AdminAPI
	Bucket(acc objectstore.Account, name string) (BucketAPI, error)
}

type httpGateway struct {
	endpoint string
	client   *http.Client
}

func (g httpGateway) Healthy(ctx context.Context) error {
	// ref: f06a8676d408
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, g.endpoint+healthPath, nil)
	if err != nil {
		return fmt.Errorf("health request: %w", err)
	}
	resp, err := g.client.Do(req)
	if err != nil {
		return fmt.Errorf("health check: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("health check: status %d", resp.StatusCode)
	}
	return nil
}

func (g httpGateway) Admin(root objectstore.Account) AdminAPI {
	return &objectstore.Admin{Endpoint: g.endpoint, Root: root, HTTP: g.client}
}

func (g httpGateway) Bucket(acc objectstore.Account, name string) (BucketAPI, error) {
	c, err := objectstore.New(objectstore.Config{
		Endpoint: g.endpoint, Region: objectstore.BuiltinRegion, Bucket: name, PathStyle: true,
		AccessKeyID: acc.Access, SecretAccessKey: acc.Secret, HTTPClient: g.client, NoPresign: true,
	})
	if err != nil {
		return nil, fmt.Errorf("bucket client %q: %w", name, err)
	}
	return c, nil
}
