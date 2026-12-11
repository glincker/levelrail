package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

func storageBuiltinUsage(prog string) string {
	// ref: c43571bc8549
	return fmt.Sprintf(`Usage:
  %[1]s storage builtin status                  show built-in object storage
  %[1]s storage builtin enable                  run the built-in object gateway
  %[1]s storage builtin disable                 stop it; stored files are kept
%[2]s`, prog, commonFlagsHelp)
}

func runStorageBuiltin(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, storageBuiltinUsage(prog))
		return exitUsage
	}
	verb := args[0]
	switch verb {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, storageBuiltinUsage(prog))
		return exitOK
	case "status", "enable", "disable":
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown storage builtin subcommand %q\n\n%s", prog, verb, storageBuiltinUsage(prog))
		return exitUsage
	}
	c, code, ok := parseCLICall(prog, "storage builtin "+verb, storageBuiltinUsage(prog), args[1:], stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	var s apiclient.ObjectStorageSettings
	var err error
	if verb == "status" {
		s, err = c.client.GetObjectStorageSettings(context.Background())
	} else {
		s, err = c.client.SetObjectStorageEnabled(context.Background(), verb == "enable")
	}
	if err != nil {
		return c.fail(fmt.Errorf("built-in object storage %s: %w", verb, err))
	}
	return c.render(s, func() {
		state := "off"
		if s.Enabled {
			state = "on"
		}
		_, _ = fmt.Fprintf(stdout, "built-in object storage: %s (%s)\n", state, s.Status)
		if s.Message != "" {
			_, _ = fmt.Fprintln(stdout, s.Message)
		}
	})
}
