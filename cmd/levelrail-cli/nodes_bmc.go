package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/redfish"
)

// runNodesBMC implements "nodes bmc <node>".
func runNodesBMC(prog string, args []string, stdin io.Reader, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 9a172d63c8c8
	label := "nodes bmc"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	connect := fs.String("connect", "", "BMC https URL to connect; the password is read from stdin")
	user := fs.String("user", "", "BMC user name, with --connect")
	fingerprint := fs.String("fingerprint", "", "SHA-256 certificate fingerprint to trust")
	disconnect := fs.Bool("disconnect", false, "forget the controller")
	power := fs.String("power", "", "on or cycle; needs --confirm")
	confirm := fs.String("confirm", "", "node name, to confirm --power")
	otp := fs.String("otp", "", "authenticator code, needed by --power")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s nodes bmc <node> [flags]\n\nShows the management controller of a node over Redfish.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	node := ""
	if len(args) > 0 && args[0] != "" && args[0][0] != '-' {
		node, args = args[0], args[1:]
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if node == "" {
		fs.Usage()
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	fail := func(err error) int { return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err)) }
	done := func(msg string) int {
		return writeScheduledTaskResult(stdout, stderr, of, map[string]string{"result": msg}, func() { _, _ = fmt.Fprintln(stdout, msg) })
	}
	switch {
	case *disconnect:
		if err := client.DisconnectNodeBMC(ctx, node); err != nil {
			return fail(err)
		}
		return done("disconnected")
	case *power != "":
		if err := stepUpHint(client.PowerNodeBMC(apiclient.WithStepUpOTP(ctx, *otp), node, *power, *confirm)); err != nil {
			return fail(err)
		}
		return done("power " + *power + " sent")
	case *connect != "":
		b, err := io.ReadAll(io.LimitReader(stdin, 4096))
		if err != nil {
			return fail(err)
		}
		cfg := redfish.Config{URL: *connect, Username: *user, Password: strings.TrimRight(string(b), "\r\n"), Fingerprint: *fingerprint}
		if err := client.ConnectNodeBMC(ctx, node, cfg); err != nil {
			return fail(err)
		}
	}
	res, err := client.GetNodeBMC(ctx, node)
	if err != nil {
		return fail(err)
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		if res.Status == nil {
			_, _ = fmt.Fprintln(stdout, "no management controller connected")
			return
		}
		_, _ = fmt.Fprintf(stdout, "%s power %s health %s\n", res.Status.Model, res.Status.Power, res.Status.Health)
		for _, s := range res.Status.Sensors {
			if s.Reading != nil {
				_, _ = fmt.Fprintf(stdout, "  %s %s %.0f %s\n", s.Kind, s.Name, *s.Reading, s.Health)
			}
		}
		for _, e := range res.Status.Events {
			_, _ = fmt.Fprintf(stdout, "  %s %s %s\n", e.Created, e.Severity, e.Message)
		}
	})
}
