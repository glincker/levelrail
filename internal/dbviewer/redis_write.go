package dbviewer

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Redis write actions the key browser offers.
const (
	RedisWriteDelete  = "delete"
	RedisWriteExpire  = "expire"
	RedisWritePersist = "persist"
	RedisWriteSet     = "set"
)

// ErrRedisValueChanged means the stored value is not the one the caller edited.
var ErrRedisValueChanged = errors.New("the stored value is different from the one you edited; reload the key and try again")

// RedisWrite is one change to one existing key.
type RedisWrite struct {
	Action     string
	Key        string
	TTLSeconds int64
	Value      string
	// Expected is the value the caller saw. A value that was cut or is not
	// text never matches it, so it cannot be saved back damaged.
	Expected string
}

// redisSetScript compares and sets in one step and keeps the expiry. GET
// fails on any other type, so an edit never replaces a list or a hash.
const redisSetScript = `local v=redis.call('GET',KEYS[1]) if v==false then return 0 end if v~=ARGV[1] then return -1 end redis.call('SET',KEYS[1],ARGV[2],'KEEPTTL') return 1`

func (w RedisWrite) script(maxValue int) (string, error) {
	if w.Key == "" {
		return "", &QueryError{Message: "key is required"}
	}
	q := redisQuote(w.Key)
	switch w.Action {
	case RedisWriteDelete:
		return "UNLINK " + q + "\n", nil
	case RedisWriteExpire:
		if w.TTLSeconds < 1 {
			return "", &QueryError{Message: "ttl_seconds must be a positive integer"}
		}
		return "EXPIRE " + q + " " + strconv.FormatInt(w.TTLSeconds, 10) + "\n", nil
	case RedisWritePersist:
		// PERSIST answers 0 for a key without an expiry too, so EXISTS decides.
		return "PERSIST " + q + "\nEXISTS " + q + "\n", nil
	case RedisWriteSet:
		if len(w.Value) > maxValue {
			return "", &QueryError{Message: fmt.Sprintf("value is larger than %d bytes", maxValue)}
		}
		return "EVAL " + redisQuote(redisSetScript) + " 1 " + q + " " + redisQuote(w.Expected) + " " + redisQuote(w.Value) + "\n", nil
	}
	return "", &QueryError{Message: "action must be delete, expire, persist or set"}
}

// WriteKey applies one change with a fixed command. Key and values travel on
// stdin, never in the process arguments.
func (t Target) WriteKey(ctx context.Context, w RedisWrite) error {
	script, err := w.script(t.Limits.MaxCellBytes)
	if err != nil {
		return err
	}
	lines, _, err := t.redisRun(ctx, script, "--no-raw")
	if err != nil {
		return err
	}
	last := ""
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if msg, ok := strings.CutPrefix(l, "(error) "); ok {
			return &QueryError{Message: msg}
		}
		if l != "" {
			last = l
		}
	}
	switch last {
	case "(integer) 1":
		return nil
	case "(integer) 0":
		return ErrNotFound
	case "(integer) -1":
		return ErrRedisValueChanged
	}
	return &QueryError{Message: "the database did not confirm the change: " + truncateCell(last, 200)}
}
