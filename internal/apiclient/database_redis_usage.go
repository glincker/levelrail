package apiclient

import (
	"context"

	"github.com/glincker/levelrail/internal/redisusage"
)

// RedisUsage is the sampled memory report of a Redis family database.
type RedisUsage struct {
	Database  string `json:"database"`
	Engine    string `json:"engine"`
	CheckedAt string `json:"checked_at"`
	CanFix    bool   `json:"can_fix"`
	redisusage.Report
}

// GetRedisUsage calls GET /api/v1/databases/{name}/redis/usage.
func (c *Client) GetRedisUsage(ctx context.Context, name string) (RedisUsage, error) {
	// ref: a5f5f88ea13e
	return getJSON[RedisUsage](ctx, c, "/api/v1/databases/"+PathEscape(name)+"/redis/usage")
}
