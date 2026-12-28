package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runNetworkDeviceSNMP implements "network-devices snmp <id>". Secrets come from the environment, never flags.
func runNetworkDeviceSNMP(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 89c29540ed35
	const label = "network-devices snmp"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	var req apiclient.DeviceSNMPSettings
	fs.StringVar(&req.Version, "set-version", "", "save settings for version 2c or 3; secrets are read from SNMP_SECRET and SNMP_PRIV_SECRET")
	fs.IntVar(&req.Port, "port", 0, "SNMP port, default 161")
	fs.StringVar(&req.Username, "username", "", "version 3 user")
	fs.StringVar(&req.AuthProtocol, "auth-protocol", "SHA256", "version 3: SHA, SHA256 or SHA512")
	fs.StringVar(&req.PrivProtocol, "priv-protocol", "AES", "version 3: AES or AES256")
	remove := fs.Bool("remove", false, "remove the device's SNMP settings")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s network-devices snmp <id> [flags]\n\nReads a device over SNMP.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	if len(args) == 0 || args[0] == "" || args[0][0] == '-' {
		fs.Usage()
		return exitUsage
	}
	id := args[0]
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args[1:], apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	var err error
	switch {
	case *remove:
		err = client.DeleteDeviceSNMP(ctx, id)
	case req.Version != "":
		req.Secret, _ = lookupEnv("SNMP_SECRET")
		req.PrivSecret, _ = lookupEnv("SNMP_PRIV_SECRET")
		err = client.SaveDeviceSNMP(ctx, id, req)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
	}
	res, err := client.GetDeviceSNMP(ctx, id)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() {
		switch {
		case !res.Configured:
			_, _ = fmt.Fprintln(stdout, "SNMP is not set up for this device")
		case res.Error != "":
			_, _ = fmt.Fprintln(stdout, res.Error)
		default:
			_, _ = fmt.Fprintf(stdout, "%s  up %ds\n", res.Name, res.UptimeSeconds)
			for _, i := range res.Interfaces {
				_, _ = fmt.Fprintf(stdout, "  %s  up=%t  in=%d out=%d\n", i.Name, i.Up, i.InBytes, i.OutBytes)
			}
			for _, s := range res.Supplies {
				_, _ = fmt.Fprintf(stdout, "  %s  %d%%\n", s.Name, s.Percent)
			}
			for _, t := range res.Temperatures {
				_, _ = fmt.Fprintf(stdout, "  %d C\n", t.Celsius)
			}
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}
