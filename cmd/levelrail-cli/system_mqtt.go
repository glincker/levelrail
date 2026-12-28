package main

import (
	"context"
	"fmt"
	"io"
	"strings"
)

// runSystemMQTT implements "system mqtt".
func runSystemMQTT(prog string, args []string, stdin io.Reader, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: e71e102ab9d9
	label := "system mqtt"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	publish := fs.Bool("publish", false, "publish state once now")
	passwordStdin := fs.Bool("password-stdin", false, "read the broker password from stdin and store it")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s system mqtt [flags]\n\nShows what is published over MQTT for Home Assistant. Configure it with the\nmqtt.* runtime settings.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	if *passwordStdin {
		b, err := io.ReadAll(io.LimitReader(stdin, 4096))
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: read password: %w", label, err))
		}
		if err := client.SetMQTTPassword(ctx, strings.TrimRight(string(b), "\r\n")); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
		}
	}
	if *publish {
		if _, err := client.PublishMQTT(ctx); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
		}
	}
	res, err := client.GetMQTT(ctx)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		_, _ = fmt.Fprintf(stdout, "mqtt: enabled=%t broker=%s entities=%d\n", res.Enabled, res.Broker, res.Entities)
		if res.Error != "" {
			_, _ = fmt.Fprintf(stdout, "  error: %s\n", res.Error)
		}
		for _, s := range res.States {
			_, _ = fmt.Fprintf(stdout, "  %s %s\n", s.Topic, s.Payload)
		}
	})
}
