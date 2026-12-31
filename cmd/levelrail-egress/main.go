// Command levelrail-egress is the plugin egress proxy as its own small program.
package main

import (
	"context"
	"io"
	"log/slog"
	"os"

	"github.com/glincker/levelrail/internal/plugin/egressproxy"
)

func main() {
	// Logs go to stderr so the denials verb keeps stdout as plain JSON.
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(context.Background(), logger, os.Args[1:], os.Stdin, os.Stdout, os.LookupEnv); err != nil {
		logger.Error("plugin-egress failed", slog.String("error", err.Error()))
		os.Exit(1)
	}
}

// run accepts a leading plugin-egress word so the server image command line works unchanged.
func run(ctx context.Context, logger *slog.Logger, args []string, in io.Reader, out io.Writer, lookup func(string) (string, bool)) error {
	if len(args) > 0 && args[0] == "plugin-egress" {
		args = args[1:]
	}
	return egressproxy.Main(ctx, logger, args, in, out, lookup)
}
