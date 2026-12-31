package dbviewer

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// redisQueueReads is every command the queue reader may send. None of them writes.
var redisQueueReads = map[string]bool{
	"SCAN": true, "EXISTS": true, "HEXISTS": true, "HGET": true, "HMGET": true,
	"LLEN": true, "ZCARD": true, "LINDEX": true, "ZREVRANGE": true,
}

// Replies runs read only commands in one redis-cli call and returns the decoded replies. Every
// argument is quoted, since key names and ids come from the database itself.
func (t Target) Replies(ctx context.Context, commands [][]string) ([]string, error) {
	// ref: 7556b4341105
	var script strings.Builder
	for _, c := range commands {
		if len(c) == 0 || !redisQueueReads[c[0]] {
			return nil, ErrNotAllowed
		}
		script.WriteString(c[0])
		for _, a := range c[1:] {
			script.WriteString(" " + redisQuote(a))
		}
		script.WriteByte('\n')
	}
	lines, truncated, err := t.redisLeaves(ctx, script.String())
	if err != nil {
		return nil, fmt.Errorf("redis queue read: %w", err)
	}
	if truncated {
		return nil, errors.New("redis queue read: reply larger than the viewer limits")
	}
	return lines, nil
}

// ClientList returns CLIENT LIST lines; complete is false when the output was cut off.
func (t Target) ClientList(ctx context.Context) ([]string, bool, error) {
	lines, truncated, err := t.redisRun(ctx, "CLIENT LIST\n")
	if err != nil {
		return nil, false, fmt.Errorf("redis client list: %w", err)
	}
	return lines, !truncated, nil
}
