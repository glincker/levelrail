package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runDatabasesRedis(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) > 0 && args[0] == "write" {
		return runDatabasesRedisWrite(prog, args[1:], stdout, stderr, lookupEnv)
	}
	if len(args) == 0 || (args[0] != "info" && args[0] != "slowlog" && args[0] != "clients") {
		_, _ = fmt.Fprintf(stderr, "usage: %s databases redis info|slowlog|clients <name> [--json] | write <name> delete|expire|persist|set <key> --yes\n", prog)
		return 2
	}
	sub := args[0]
	c, code, ok := parseDBAccess(prog, "databases redis "+sub, "databases redis "+sub+" <name> [flags]", args[1:], 1, "a database name", stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	name := c.rest[0]
	ctx := context.Background()
	switch sub {
	case "info":
		v, err := c.client.GetRedisInfo(ctx, name)
		if err != nil {
			return c.fail(fmt.Errorf("redis info of database %q: %w", name, err))
		}
		return c.result(v, func() { printRedisInfo(stdout, v) })
	case "slowlog":
		v, err := c.client.GetRedisSlowlog(ctx, name)
		if err != nil {
			return c.fail(fmt.Errorf("redis slowlog of database %q: %w", name, err))
		}
		return c.result(v, func() { printRedisSlowlog(stdout, v) })
	case "clients":
		v, err := c.client.GetRedisClients(ctx, name)
		if err != nil {
			return c.fail(fmt.Errorf("redis clients of database %q: %w", name, err))
		}
		return c.result(v, func() { printRedisClients(stdout, v) })
	}
	return 2
}

func runDatabasesRedisWrite(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var yes bool
	var ttl int64
	var value, valueFile, expected, expectedFile string
	var flags *flag.FlagSet
	c, code, ok := parseDBAccess(prog, "databases redis write", "databases redis write <name> delete|expire|persist|set <key> --yes [flags]", args, 3, "a database name, an action and a key", stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		flags = fs
		fs.BoolVar(&yes, "yes", false, "confirm the change to live data (required)")
		fs.Int64Var(&ttl, "ttl-seconds", 0, "expiry for the expire action")
		fs.StringVar(&value, "value", "", "new text value for set")
		fs.StringVar(&valueFile, "value-file", "", "read the new value for set from a file, or - for stdin")
		fs.StringVar(&expected, "expected", "", "current value you expect; set is refused when it differs")
		fs.StringVar(&expectedFile, "expected-file", "", "read the expected current value from a file, or - for stdin")
	})
	if !ok {
		return code
	}
	name, action, key := c.rest[0], c.rest[1], c.rest[2]
	switch action {
	case "delete", "persist":
	case "expire":
		if ttl <= 0 {
			return c.fail(newValidationError("expire needs --ttl-seconds above 0"))
		}
	case "set":
		// A forgotten flag must not blank a live key; --value "" is the way to ask for that.
		if flagWasSet(flags, "value") == flagWasSet(flags, "value-file") {
			return c.fail(newValidationError("set needs exactly one of --value or --value-file"))
		}
		if flagWasSet(flags, "expected") && flagWasSet(flags, "expected-file") {
			return c.fail(newValidationError("use --expected or --expected-file, not both"))
		}
		if valueFile == "-" && expectedFile == "-" {
			return c.fail(newValidationError("only one of --value-file and --expected-file can read stdin"))
		}
	default:
		return c.fail(newValidationError("action must be delete, expire, persist or set"))
	}
	if !yes {
		return c.fail(newValidationError("nothing was changed: add --yes to %s key %q in database %q", action, key, name))
	}
	if action == "set" {
		var err error
		if flagWasSet(flags, "value-file") {
			if value, err = readRedisValueFile("value-file", valueFile); err != nil {
				return c.fail(err)
			}
		}
		if flagWasSet(flags, "expected-file") {
			if expected, err = readRedisValueFile("expected-file", expectedFile); err != nil {
				return c.fail(err)
			}
		}
	}
	v, err := c.client.WriteRedisKey(context.Background(), name, apiclient.RedisWriteRequest{
		Action: action, Key: key, TTLSeconds: ttl, Value: value, Expected: expected, Confirm: name,
	})
	if err != nil {
		return c.fail(fmt.Errorf("redis %s in database %q: %w", action, name, err))
	}
	return c.result(v, func() {
		_, _ = fmt.Fprintf(stdout, "%s: %s %s\n", safeTerminalText(name), safeTerminalText(v.Action), safeTerminalText(v.Key))
	})
}

func readRedisValueFile(flagName, path string) (string, error) {
	var b []byte
	var err error
	if path == "-" {
		b, err = io.ReadAll(os.Stdin)
	} else {
		b, err = os.ReadFile(path) //nolint:gosec // the operator names their own file
	}
	if err != nil {
		return "", fmt.Errorf("read --%s: %w", flagName, err)
	}
	return string(b), nil
}

func printRedisInfo(out io.Writer, v apiclient.RedisInfo) {
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	for _, s := range v.Sections {
		_, _ = fmt.Fprintf(tw, "\n[%s]\n", safeTerminalText(s.Name))
		for _, f := range s.Fields {
			_, _ = fmt.Fprintf(tw, "%s\t%s\n", safeTerminalText(f.Key), safeTerminalText(f.Value))
		}
	}
	_ = tw.Flush()
}

func printRedisSlowlog(out io.Writer, v apiclient.RedisSlowlog) {
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tTIME\tMICROSECONDS\tCOMMAND\tARGS\tCLIENT")
	for _, e := range v.Entries {
		_, _ = fmt.Fprintf(tw, "%d\t%d\t%d\t%s\t%d\t%s\n", e.ID, e.Time, e.DurationUS, safeTerminalText(e.Command), e.ArgCount, safeTerminalText(e.Client))
	}
	_ = tw.Flush()
}

func printRedisClients(out io.Writer, v apiclient.RedisClients) {
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tADDR\tAGE\tIDLE\tFLAGS\tDB\tCMD\tUSER")
	for _, cl := range v.Clients {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%d\t%d\t%s\t%s\t%s\t%s\n", safeTerminalText(cl.ID), safeTerminalText(cl.Addr), cl.Age, cl.Idle, safeTerminalText(cl.Flags), safeTerminalText(cl.DB), safeTerminalText(cl.Cmd), safeTerminalText(cl.User))
	}
	_ = tw.Flush()
}
