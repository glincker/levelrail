package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

func appsDevicesUsage(prog string) string {
	// ref: db6abc5e9659
	return fmt.Sprintf(`Usage:
  %[1]s apps devices <app-name> [flags]
  %[1]s apps devices <app-name> --grant /dev/ttyUSB0 [flags]
  %[1]s apps devices <app-name> --revoke /dev/ttyUSB0 [flags]

Give an app a USB radio (/dev/ttyUSB*, /dev/ttyACM*), a video device
(/dev/video*) or a GPU render node (/dev/dri/renderD*). Only an instance
admin can grant or revoke. The container is recreated on either change.

Flags:
  --grant string          device path to give the app
  --revoke string         device path to take away
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string        control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string        named credentials profile to read
  --json                  print the result as JSON to stdout, nothing else
  -h, --help              show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}

// runAppsDevices implements "apps devices".
func runAppsDevices(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := "apps devices"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	var grant, revoke string
	fs.StringVar(&grant, "grant", "", "device path to give the app")
	fs.StringVar(&revoke, "revoke", "", "device path to take away")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsDevicesUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	name, ok := requireOneArg(fs, stderr, prog, label, "app name")
	if !ok {
		return exitUsage
	}
	grant, revoke = strings.TrimSpace(grant), strings.TrimSpace(revoke)
	if grant != "" && revoke != "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("%s: use --grant or --revoke, not both", label))
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	var res apiclient.AppDevices
	var err error
	switch {
	case grant != "":
		res, err = client.GrantAppDevice(ctx, name, grant)
	case revoke != "":
		res, err = client.RevokeAppDevice(ctx, name, revoke)
	default:
		res, err = client.ListAppDevices(ctx, name)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s %q: %w", label, name, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() {
		if len(res.Devices) == 0 {
			_, _ = fmt.Fprintf(stdout, "app %q has no granted devices\n", name)
			return
		}
		_, _ = fmt.Fprintf(stdout, "app %q devices:\n", name)
		for _, d := range res.Devices {
			state := "active"
			switch {
			case d.StillAttached:
				state = "revoked, still attached"
			case d.Reason != "":
				state = "inactive: " + d.Reason
			case !d.Active:
				state = "inactive"
			}
			_, _ = fmt.Fprintf(stdout, "  %s  %s  %s\n", d.Path, d.Class, state)
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}
