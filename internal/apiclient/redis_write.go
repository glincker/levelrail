package apiclient

import (
	"context"
	"net/http"
)

// RedisWriteRequest changes one key; Confirm must equal the database name.
type RedisWriteRequest struct {
	// Action is delete, expire, persist or set.
	Action     string `json:"action"`
	Key        string `json:"key"`
	TTLSeconds int64  `json:"ttl_seconds,omitempty"`
	Value      string `json:"value,omitempty"`
	// Expected is the value the caller last saw; set is refused when it differs.
	Expected string `json:"expected,omitempty"`
	Confirm  string `json:"confirm"`
}

// RedisWriteResult repeats what was changed.
type RedisWriteResult struct {
	Action string `json:"action"`
	Key    string `json:"key"`
}

// WriteRedisKey changes one Redis key of a managed database.
func (c *Client) WriteRedisKey(ctx context.Context, name string, req RedisWriteRequest) (RedisWriteResult, error) {
	// ref: 1c787757e00c
	var out RedisWriteResult
	err := c.do(ctx, http.MethodPost, "/api/v1/databases/"+PathEscape(name)+"/redis/write", req, &out)
	return out, err
}
