package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runDatabasesRedisUsage runs "databases redis-usage <name>".
func runDatabasesRedisUsage(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 9d9cda6b6656
	c, code, ok := parseDBAccess(prog, "databases redis-usage", "databases redis-usage <name> [flags]", args, 1, "a database name", stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	name := c.rest[0]
	v, err := c.client.GetRedisUsage(context.Background(), name)
	if err != nil {
		return c.fail(fmt.Errorf("redis usage of database %q: %w", name, err))
	}
	return c.result(v, func() { printRedisUsage(stdout, prog, v) })
}

func printRedisUsage(out io.Writer, prog string, v apiclient.RedisUsage) {
	s := v.Sample
	total := "an unknown number of"
	if s.KeysTotal >= 0 {
		total = fmt.Sprint(s.KeysTotal)
	}
	scope := "every key"
	if !s.Complete {
		scope = "a sample, stopped at the " + map[string]string{"key_limit": "key limit", "time_limit": "time limit"}[s.StoppedBy]
	}
	_, _ = fmt.Fprintf(out, "Read %d of %s keys in database 0 (%s): %s measured.\n", s.KeysScanned, total, scope, humanBytes(s.MeasuredBytes))
	limit := "no limit"
	if v.Memory.MaxBytes > 0 {
		limit = humanBytes(v.Memory.MaxBytes)
	}
	_, _ = fmt.Fprintf(out, "Server: %s used, maxmemory %s, policy %s.\n", humanBytes(v.Memory.UsedBytes), limit, safeTerminalText(v.Memory.Policy))
	if s.Unmeasured > 0 {
		_, _ = fmt.Fprintf(out, "%d keys had no size reported and count as 0.\n", s.Unmeasured)
	}

	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprint(tw, "\nPREFIX\tKEYS\tSIZE\tNO EXPIRY\n")
	for _, p := range v.Prefixes {
		_, _ = fmt.Fprintf(tw, "%s\t%d\t%s\t%d\n", safeTerminalText(p.Prefix), p.Keys, humanBytes(p.Bytes), p.NoExpiry)
	}
	if v.OtherPrefixes > 0 {
		_, _ = fmt.Fprintf(tw, "(%d more)\t%d\t%s\t\n", v.OtherPrefixes, v.OtherKeys, humanBytes(v.OtherBytes))
	}
	_, _ = fmt.Fprint(tw, "\nBIGGEST KEY\tTYPE\tSIZE\tTTL SECONDS\n")
	for _, k := range v.Biggest {
		ttl := "never"
		if k.TTLSeconds >= 0 {
			ttl = fmt.Sprint(k.TTLSeconds)
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", safeTerminalText(k.Key), safeTerminalText(k.Type), humanBytes(k.Bytes), ttl)
	}
	_, _ = fmt.Fprintf(tw, "\nKEYS WITHOUT EXPIRY (%d, %s)\tSIZE\n", v.NoExpiry.Keys, humanBytes(v.NoExpiry.Bytes))
	for _, k := range v.NoExpiry.Largest {
		_, _ = fmt.Fprintf(tw, "%s\t%s\n", safeTerminalText(k.Key), humanBytes(k.Bytes))
	}
	_ = tw.Flush()

	_, _ = fmt.Fprintf(out, "\nEviction: %s.\n", safeTerminalText(v.Advice.Reason))
	switch {
	case v.Advice.SuggestedPolicy == "":
	case v.CanFix:
		_, _ = fmt.Fprintf(out, "To switch (the second command restarts the database):\n  %[1]s databases params set %[2]s maxmemory-policy=%[3]s\n  %[1]s databases params apply %[2]s --yes\n",
			prog, safeTerminalText(v.Database), safeTerminalText(v.Advice.SuggestedPolicy))
	default:
		_, _ = fmt.Fprintf(out, "Suggested policy: %s. Levelrail cannot change it for engine %s.\n", safeTerminalText(v.Advice.SuggestedPolicy), safeTerminalText(v.Engine))
	}
}
