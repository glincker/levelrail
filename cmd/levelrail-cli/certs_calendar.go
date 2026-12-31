package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"text/tabwriter"
)

func runCertsCalendar(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 58badf9838d6
	// ref: 8c14e7d0b6a3
	if len(args) > 0 {
		switch args[0] {
		case "token":
			return runCertsCalendarToken(prog, args[1:], stdout, stderr, lookupEnv)
		case "url":
			return runCertsCalendarURL(prog, args[1:], stdout, stderr, lookupEnv)
		}
	}
	_, _ = fmt.Fprintf(stderr, "Usage:\n  %s certs calendar token create|list|revoke [flags]\n  %s certs calendar url --feed-token T [flags]\n", prog, prog)
	return exitUsage
}

func runCertsCalendarToken(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) > 0 {
		switch args[0] {
		case "create":
			return runCertsCalendarTokenCreate(prog, args[1:], stdout, stderr, lookupEnv)
		case "list":
			return runCertsCalendarTokenList(prog, args[1:], stdout, stderr, lookupEnv)
		case "revoke":
			return runCertsCalendarTokenRevoke(prog, args[1:], stdout, stderr, lookupEnv)
		}
	}
	_, _ = fmt.Fprintf(stderr, "Usage:\n  %s certs calendar token create --name N [--scope names|counts]\n  %s certs calendar token list\n  %s certs calendar token revoke <id>\n", prog, prog, prog)
	return exitUsage
}

func runCertsCalendarTokenCreate(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := "certs calendar token create"
	usage := fmt.Sprintf("Usage:\n  %s %s --name N [--scope names|counts] [flags]\n\nMakes a feed token (root ability, audited). The token is shown once.\n\nFlags:\n  --name N    label for the feed\n  --scope S   names lists hosts, counts keeps titles generic (default counts)\n%s", prog, label, commonFlagsHelp)
	var name, scope string
	c, code, ok := parseCLICall(prog, label, usage, args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&name, "name", "", "label for the feed")
		fs.StringVar(&scope, "scope", "counts", "names or counts")
	})
	if !ok {
		return code
	}
	if name == "" {
		_, _ = fmt.Fprint(stderr, usage)
		return exitUsage
	}
	t, err := c.client.CreateTLSCalendarToken(context.Background(), name, scope)
	if err != nil {
		return c.fail(fmt.Errorf("create calendar token: %w", err))
	}
	return c.render(t, func() {
		_, _ = fmt.Fprintf(stdout, "id:    %s\nscope: %s\nurl:   %s\nThis is the only time the token is shown.\n", t.ID, t.Scope, c.client.TLSCalendarURL(t.Token))
	})
}

func runCertsCalendarTokenList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := "certs calendar token list"
	usage := fmt.Sprintf("Usage:\n  %s %s [flags]\n\nLists live feed tokens, never their values (root ability).\n\nFlags:\n%s", prog, label, commonFlagsHelp)
	c, code, ok := parseCLICall(prog, label, usage, args, stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	tokens, err := c.client.ListTLSCalendarTokens(context.Background())
	if err != nil {
		return c.fail(fmt.Errorf("list calendar tokens: %w", err))
	}
	return c.render(tokens, func() {
		if len(tokens) == 0 {
			_, _ = fmt.Fprintf(stdout, "no feed tokens, make one with: %s certs calendar token create --name N\n", prog)
			return
		}
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "ID\tNAME\tSCOPE\tCREATED\tLAST USED")
		for _, t := range tokens {
			used := "never"
			if t.LastUsedAt != nil {
				used = t.LastUsedAt.Format("2006-01-02 15:04")
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", t.ID, t.Name, t.Scope, t.CreatedAt.Format("2006-01-02"), used)
		}
		_ = tw.Flush()
	})
}

func runCertsCalendarTokenRevoke(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := "certs calendar token revoke"
	usage := fmt.Sprintf("Usage:\n  %s %s <id> [flags]\n\nRevokes a feed token at once (root ability, audited).\n\nFlags:\n%s", prog, label, commonFlagsHelp)
	c, code, ok := parseCLICall(prog, label, usage, args, stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	if c.fs.NArg() != 1 {
		_, _ = fmt.Fprint(stderr, usage)
		return exitUsage
	}
	if err := c.client.RevokeTLSCalendarToken(context.Background(), c.fs.Arg(0)); err != nil {
		return c.fail(fmt.Errorf("revoke calendar token: %w", err))
	}
	return c.render(map[string]string{"revoked": c.fs.Arg(0)}, func() { _, _ = fmt.Fprintln(stdout, "revoked") })
}

func runCertsCalendarURL(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := "certs calendar url"
	usage := fmt.Sprintf("Usage:\n  %s %s --token T [flags]\n\nPrints the feed URL for a feed token. Tokens are only shown when made, so this cannot look one up.\n\nFlags:\n  --feed-token T   the feed token\n%s", prog, label, commonFlagsHelp)
	var feed string
	c, code, ok := parseCLICall(prog, label, usage, args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&feed, "feed-token", "", "the feed token")
	})
	if !ok {
		return code
	}
	if feed == "" {
		_, _ = fmt.Fprint(stderr, usage)
		return exitUsage
	}
	u := c.client.TLSCalendarURL(feed)
	return c.render(map[string]string{"url": u}, func() { _, _ = fmt.Fprintln(stdout, u) })
}

func runCertsDigest(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	verb := ""
	if len(args) > 0 {
		verb = args[0]
	}
	switch verb {
	case "test":
	default:
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s certs digest test [flags]\n", prog)
		return exitUsage
	}
	label := "certs digest test"
	usage := fmt.Sprintf("Usage:\n  %s %s [flags]\n\nSends the certificate digest to the chosen channels now (root ability, audited, once a minute).\n\nFlags:\n%s", prog, label, commonFlagsHelp)
	c, code, ok := parseCLICall(prog, label, usage, args[1:], stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	res, err := c.client.TestTLSDigest(context.Background())
	if err != nil {
		return c.fail(fmt.Errorf("test digest: %w", err))
	}
	code = c.render(res, func() {
		_, _ = fmt.Fprintf(stdout, "sent to %d channels, %d failed\n", res.Sent, len(res.Failed))
	})
	return partialExit(code, len(res.Failed))
}
