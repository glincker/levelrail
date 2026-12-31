package dbviewer

import "context"

// RedisLines runs redis-cli with script on stdin and returns the raw output
// lines. The caller builds the script and must quote key names.
func (t Target) RedisLines(ctx context.Context, script string) ([]string, error) {
	// ref: ac3dc48cee73
	lines, _, err := t.redisRun(ctx, script)
	return lines, err
}

// RedisValues is RedisLines decoded from --no-raw output, one entry per reply element.
func (t Target) RedisValues(ctx context.Context, script string) ([]string, error) {
	values, _, err := t.redisLeaves(ctx, script)
	return values, err
}
