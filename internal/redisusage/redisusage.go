// Package redisusage samples a Redis compatible server and summarises where
// its memory goes. It reads key names, types, TTLs and sizes, never values.
package redisusage

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Runner runs redis-cli commands, one per script line.
type Runner interface {
	// RedisLines returns raw output lines.
	RedisLines(ctx context.Context, script string) ([]string, error)
	// RedisValues returns one decoded value per reply element.
	RedisValues(ctx context.Context, script string) ([]string, error)
}

// Options bounds one report.
type Options struct {
	MaxKeys int
	Timeout time.Duration
	Top     int
	// Batch is how many keys one command round carries.
	Batch int
}

// Why a sample stopped early.
const (
	StoppedByKeys = "key_limit"
	StoppedByTime = "time_limit"
)

const (
	noPrefix   = "(no prefix)"
	maxKeyShow = 200
)

// Sample says how much of the keyspace the report is based on.
type Sample struct {
	KeysScanned int `json:"keys_scanned"`
	// KeysTotal is DBSIZE, -1 when the server did not answer.
	KeysTotal int64 `json:"keys_total"`
	Complete  bool  `json:"complete"`
	// StoppedBy is empty when the whole keyspace was read.
	StoppedBy     string `json:"stopped_by,omitempty"`
	MaxKeys       int    `json:"max_keys"`
	TimeoutMS     int64  `json:"timeout_ms"`
	DurationMS    int64  `json:"duration_ms"`
	MeasuredBytes int64  `json:"measured_bytes"`
	// Unmeasured counts keys whose size the server would not report.
	Unmeasured int `json:"unmeasured"`
}

// Memory is the server's own view; MaxBytes 0 means no limit.
type Memory struct {
	UsedBytes int64  `json:"used_bytes"`
	MaxBytes  int64  `json:"max_bytes"`
	Policy    string `json:"policy"`
}

// Prefix totals the sampled keys sharing the text before the first colon.
type Prefix struct {
	Prefix   string `json:"prefix"`
	Keys     int    `json:"keys"`
	Bytes    int64  `json:"bytes"`
	NoExpiry int    `json:"no_expiry"`
}

// Key is one sampled key; TTLSeconds -1 means it never expires.
type Key struct {
	Key        string `json:"key"`
	Type       string `json:"type"`
	Bytes      int64  `json:"bytes"`
	TTLSeconds int64  `json:"ttl_seconds"`
}

// NoExpiry totals the sampled keys that never expire.
type NoExpiry struct {
	Keys    int   `json:"keys"`
	Bytes   int64 `json:"bytes"`
	Largest []Key `json:"largest"`
}

// Advice is the eviction verdict; SuggestedPolicy is empty when nothing should change.
type Advice struct {
	SuggestedPolicy string `json:"suggested_policy,omitempty"`
	Reason          string `json:"reason"`
}

// Report is one memory report.
type Report struct {
	Sample   Sample   `json:"sample"`
	Memory   Memory   `json:"memory"`
	Prefixes []Prefix `json:"prefixes"`
	// OtherPrefixes, OtherKeys and OtherBytes total the prefixes past the list.
	OtherPrefixes int      `json:"other_prefixes"`
	OtherKeys     int      `json:"other_keys"`
	OtherBytes    int64    `json:"other_bytes"`
	Biggest       []Key    `json:"biggest"`
	NoExpiry      NoExpiry `json:"no_expiry"`
	Advice        Advice   `json:"advice"`
}

type collector struct {
	prefixes map[string]*Prefix
	keys     []Key
	seen     map[string]bool
}

// Collect samples database 0 until the scan ends or a limit in o is reached.
// errTimeout is the runner's timeout error; after a partial sample it ends the report instead of failing it.
func Collect(ctx context.Context, r Runner, o Options, errTimeout error) (Report, error) {
	// ref: e2f90fa67d66
	start := time.Now()
	out := Report{Sample: Sample{KeysTotal: -1, MaxKeys: o.MaxKeys, TimeoutMS: o.Timeout.Milliseconds()}}
	info, err := r.RedisLines(ctx, "INFO memory\n")
	if err != nil {
		return Report{}, fmt.Errorf("redis memory info: %w", err)
	}
	out.Memory = parseMemory(info)
	size, err := r.RedisValues(ctx, "DBSIZE\n")
	if err != nil {
		return Report{}, fmt.Errorf("redis dbsize: %w", err)
	}
	if len(size) > 0 {
		if n, perr := strconv.ParseInt(strings.TrimSpace(size[0]), 10, 64); perr == nil {
			out.Sample.KeysTotal = n
		}
	}

	c := &collector{prefixes: map[string]*Prefix{}, seen: map[string]bool{}}
	batch := max(1, o.Batch)
	cursor := "0"
	for {
		if time.Since(start) >= o.Timeout {
			out.Sample.StoppedBy = StoppedByTime
			break
		}
		reply, err := r.RedisValues(ctx, fmt.Sprintf("SCAN %s COUNT %d\n", cursor, batch))
		if err == nil && (len(reply) == 0 || !isCursor(reply[0])) {
			err = fmt.Errorf("unexpected SCAN reply %q", strings.Join(reply, " "))
		}
		if err == nil {
			cursor = reply[0]
			err = c.measure(ctx, r, reply[1:], o.MaxKeys, batch, &out.Sample)
		}
		if err != nil {
			if len(c.keys) > 0 && errTimeout != nil && errors.Is(err, errTimeout) {
				out.Sample.StoppedBy = StoppedByTime
				break
			}
			return Report{}, fmt.Errorf("redis scan: %w", err)
		}
		if out.Sample.StoppedBy != "" {
			break
		}
		if cursor == "0" {
			out.Sample.Complete = true
			break
		}
		if len(c.keys) >= o.MaxKeys {
			out.Sample.StoppedBy = StoppedByKeys
			break
		}
	}
	c.summarise(&out, o.Top)
	out.Advice = advise(out.Memory, out.Sample, out.NoExpiry.Keys)
	out.Sample.DurationMS = time.Since(start).Milliseconds()
	return out, nil
}

func isCursor(s string) bool {
	_, err := strconv.ParseUint(s, 10, 64)
	return err == nil
}

func (c *collector) measure(ctx context.Context, r Runner, keys []string, maxKeys, batch int, s *Sample) error {
	fresh := make([]string, 0, len(keys))
	for _, k := range keys {
		if c.seen[k] {
			continue
		}
		if len(c.keys)+len(fresh) >= maxKeys {
			s.StoppedBy = StoppedByKeys
			break
		}
		c.seen[k] = true
		fresh = append(fresh, k)
	}
	for len(fresh) > 0 {
		part := fresh[:min(batch, len(fresh))]
		fresh = fresh[len(part):]
		var script strings.Builder
		for _, k := range part {
			q := quote(k)
			fmt.Fprintf(&script, "TYPE %s\nTTL %s\nMEMORY USAGE %s\n", q, q, q)
		}
		meta, err := r.RedisValues(ctx, script.String())
		if err != nil {
			return err
		}
		for i, k := range part {
			if 3*i+2 >= len(meta) {
				break
			}
			ttl, err := strconv.ParseInt(strings.TrimSpace(meta[3*i+1]), 10, 64)
			// -2 is a key that expired between the scan and this read.
			if err != nil || ttl == -2 {
				continue
			}
			size, err := strconv.ParseInt(strings.TrimSpace(meta[3*i+2]), 10, 64)
			if err != nil {
				size = 0
				s.Unmeasured++
			}
			c.add(Key{Key: k, Type: strings.TrimSpace(meta[3*i]), Bytes: size, TTLSeconds: ttl})
			s.MeasuredBytes += size
		}
	}
	return nil
}

func (c *collector) add(k Key) {
	name := noPrefix
	if i := strings.IndexByte(k.Key, ':'); i > 0 {
		name = clip(k.Key[:i]) + ":*"
	}
	p := c.prefixes[name]
	if p == nil {
		p = &Prefix{Prefix: name}
		c.prefixes[name] = p
	}
	p.Keys++
	p.Bytes += k.Bytes
	if k.TTLSeconds == -1 {
		p.NoExpiry++
	}
	k.Key = clip(k.Key)
	c.keys = append(c.keys, k)
}

func (c *collector) summarise(out *Report, top int) {
	out.Sample.KeysScanned = len(c.keys)
	sort.Slice(c.keys, func(i, j int) bool {
		if c.keys[i].Bytes != c.keys[j].Bytes {
			return c.keys[i].Bytes > c.keys[j].Bytes
		}
		return c.keys[i].Key < c.keys[j].Key
	})
	out.Biggest = append([]Key{}, c.keys[:min(top, len(c.keys))]...)
	out.NoExpiry.Largest = []Key{}
	for _, k := range c.keys {
		if k.TTLSeconds != -1 {
			continue
		}
		out.NoExpiry.Keys++
		out.NoExpiry.Bytes += k.Bytes
		if len(out.NoExpiry.Largest) < top {
			out.NoExpiry.Largest = append(out.NoExpiry.Largest, k)
		}
	}
	all := make([]Prefix, 0, len(c.prefixes))
	for _, p := range c.prefixes {
		all = append(all, *p)
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].Bytes != all[j].Bytes {
			return all[i].Bytes > all[j].Bytes
		}
		return all[i].Prefix < all[j].Prefix
	})
	out.Prefixes = all[:min(top, len(all))]
	for _, p := range all[len(out.Prefixes):] {
		out.OtherPrefixes++
		out.OtherKeys += p.Keys
		out.OtherBytes += p.Bytes
	}
}

func advise(m Memory, s Sample, noExpiry int) Advice {
	switch {
	case m.Policy == "":
		return Advice{Reason: "the server did not report its eviction policy"}
	case m.MaxBytes <= 0:
		return Advice{Reason: "no maxmemory limit is set, so nothing is evicted and the policy has no effect; set maxmemory to bound this database"}
	case m.Policy == "noeviction":
		if s.KeysScanned > 0 && noExpiry == 0 {
			return Advice{SuggestedPolicy: "volatile-lru", Reason: "writes fail once maxmemory is reached; every sampled key expires, so evicting the least recently used of them is safe for a cache"}
		}
		return Advice{SuggestedPolicy: "allkeys-lru", Reason: "writes fail once maxmemory is reached; allkeys-lru keeps accepting writes but can delete any key, so use it only if this data can be rebuilt"}
	case strings.HasPrefix(m.Policy, "volatile-") && s.KeysScanned > 0 && noExpiry == s.KeysScanned:
		return Advice{SuggestedPolicy: "allkeys-lru", Reason: m.Policy + " only evicts keys with an expiry and no sampled key has one, so writes will fail when full; allkeys-lru can delete any key, so use it only if this data can be rebuilt"}
	default:
		return Advice{Reason: m.Policy + " evicts keys when maxmemory is reached; no change suggested"}
	}
}

func parseMemory(lines []string) Memory {
	var m Memory
	for _, l := range lines {
		k, v, ok := strings.Cut(strings.TrimSpace(l), ":")
		if !ok {
			continue
		}
		switch k {
		case "used_memory":
			m.UsedBytes, _ = strconv.ParseInt(v, 10, 64)
		case "maxmemory":
			m.MaxBytes, _ = strconv.ParseInt(v, 10, 64)
		case "maxmemory_policy":
			m.Policy = v
		}
	}
	return m
}

func clip(s string) string {
	if len(s) <= maxKeyShow {
		return s
	}
	return strings.ToValidUTF8(s[:maxKeyShow], "") + "..."
}

// quote renders a key as one double quoted redis-cli argument.
func quote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '"' || c == '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case c < 0x20 || c >= 0x7f:
			fmt.Fprintf(&b, `\x%02x`, c)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('"')
	return b.String()
}
