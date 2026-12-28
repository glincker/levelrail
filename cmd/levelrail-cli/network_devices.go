package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

func networkDevicesUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s network-devices list [flags]                                    list network devices and whether they answer
  %[1]s network-devices add --name N --address A --kind K [flags]       add a router, switch, access point or sensor
  %[1]s network-devices update <id> --name N --address A --kind K       replace a device's settings
  %[1]s network-devices delete <id> [flags]                             remove a device
  %[1]s network-devices scan [--cidr R] [flags]                         find hosts with open web ports on this server's networks
  %[1]s network-devices ports <status|open|close> [--yes] [flags]      forward web ports on the router
  %[1]s network-devices lan-address [--apply --yes] [flags]            check whether this server's address moved

Run "%[1]s network-devices <subcommand> -h" for a subcommand's own flags.
`, prog)
}

func runNetworkDevices(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, networkDevicesUsage(prog))
		return exitUsage
	}
	sub := args[0]
	if sub == "snmp" {
		return runNetworkDeviceSNMP(prog, args[1:], stdout, stderr, lookupEnv)
	}
	switch sub {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, networkDevicesUsage(prog))
		return exitOK
	case "ports":
		return runNetworkPorts(prog, args[1:], stdout, stderr, lookupEnv)
	case "lan-address":
		return runLANAddress(prog, args[1:], stdout, stderr, lookupEnv)
	case "scan":
		return runNetworkDevicesScan(prog, args[1:], stdout, stderr, lookupEnv)
	case "list", "add", "update", "delete":
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown network-devices subcommand %q\n\n", prog, sub)
		_, _ = fmt.Fprint(stderr, networkDevicesUsage(prog))
		return exitUsage
	}
	var req apiclient.NetworkDeviceRequest
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "network-devices "+sub, "print JSON to stdout and nothing else", stderr)
	if sub == "add" || sub == "update" {
		bindNetworkDeviceFlags(fs, &req)
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, code, ok := parseAPIFlags(fs, args[1:], apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return code
	}
	var id string
	if sub == "update" || sub == "delete" {
		if id, ok = requireOneArg(fs, stderr, prog, "network-devices "+sub, "id"); !ok {
			return exitUsage
		}
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()

	var data any
	var devices []apiclient.NetworkDevice
	var err error
	switch sub {
	case "list":
		devices, err = client.ListNetworkDevices(ctx)
		data = devices
	case "add", "update":
		var d apiclient.NetworkDevice
		if sub == "add" {
			d, err = client.CreateNetworkDevice(ctx, req)
		} else {
			d, err = client.UpdateNetworkDevice(ctx, id, req)
		}
		devices, data = []apiclient.NetworkDevice{d}, d
	case "delete":
		err = client.DeleteNetworkDevice(ctx, id)
		data = map[string]string{"deleted": id}
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("network-devices %s: %w", sub, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, data, func() { printNetworkDevices(stdout, sub, id, devices) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func bindNetworkDeviceFlags(fs *flag.FlagSet, req *apiclient.NetworkDeviceRequest) {
	fs.StringVar(&req.Name, "name", "", "device name (required)")
	fs.StringVar(&req.Address, "address", "", "IP address or host name, with an optional :port (required)")
	fs.StringVar(&req.Kind, "kind", "other", "router, switch, access_point, iot or other")
	fs.StringVar(&req.AdminURL, "admin-url", "", "http or https address of the device's admin page")
}

func printNetworkDevices(out io.Writer, sub, id string, devices []apiclient.NetworkDevice) {
	if sub == "delete" {
		_, _ = fmt.Fprintf(out, "removed %s\n", id)
		return
	}
	tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tNAME\tKIND\tADDRESS\tSTATUS\tCHECKED\tCERTIFICATE")
	for _, d := range devices {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", d.ID, d.Name, d.Kind, d.Address, d.Status, d.LastCheckedAt, networkDeviceCert(d))
	}
	_ = tw.Flush()
}

func networkDeviceCert(d apiclient.NetworkDevice) string {
	if d.CertExpiresAt == "" {
		return "-"
	}
	end, _, _ := strings.Cut(d.CertExpiresAt, "T")
	switch d.CertStatus {
	case "expired":
		return end + " (expired)"
	case "expiring_soon":
		return end + " (expiring soon)"
	}
	return end
}
