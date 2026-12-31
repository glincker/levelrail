package main

import (
	"context"
	"flag"
	"fmt"
	"io"
)

// runInventory implements "inventory": apps, sites and databases as CSV or Markdown.
func runInventory(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var format string
	usage := fmt.Sprintf("Usage:\n  %s inventory [--format csv|md] [flags]   apps, sites and databases with image, domains, last deploy and backup state\n", prog)
	c, code, ok := parseCLICall(prog, "inventory", usage, args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&format, "format", "csv", "csv or md")
	})
	if !ok {
		return code
	}
	if format != "csv" && format != "md" {
		return c.invalid("--format must be csv or md")
	}
	data, err := c.client.ExportInventory(context.Background(), format)
	if err != nil {
		return c.fail(fmt.Errorf("inventory: %w", err))
	}
	if _, err := c.stdout.Write(data); err != nil {
		return c.fail(fmt.Errorf("inventory: write: %w", err))
	}
	return exitOK
}
