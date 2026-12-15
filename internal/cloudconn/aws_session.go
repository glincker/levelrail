package cloudconn

import (
	"context"

	"github.com/aws/aws-sdk-go-v2/aws"
)

// SessionConfig resolves a connection into SDK config for read-only hubs, through the same
// credential path as Check so there is one place that decides how AWS credentials load.
func (p *AWSProvider) SessionConfig(ctx context.Context, t Target) (aws.Config, string, error) {
	// ref: c28c83c9c376
	return p.session(ctx, t)
}
