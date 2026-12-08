package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/url"

	"github.com/glincker/levelrail/internal/apiclient"
)

// providerMachinesList is the response of GET .../machines.
type providerMachinesList struct {
	Machines  []cloudRow `json:"machines"`
	FetchedAt string     `json:"fetched_at"`
	Cached    bool       `json:"cached"`
}

var (
	machineColumns = []string{"ID", "NAME", "REGION", "STATE", "SIZE", "IPV4", "IPV6", "OS", "NODE"}
	machineKeys    = []string{"id", "name", "region", "state", "size", "ipv4", "ipv6", "os", "node_cell"}
)

// machineNodeCell names the node behind a machine, or flags an ambiguous address match.
func machineNodeCell(m cloudRow) string {
	// ref: 8d7177e615f2
	if n, ok := m["node"].(map[string]any); ok {
		name, _ := n["name"].(string)
		by, _ := m["matched_by"].(string)
		return fmt.Sprintf("%s (%s)", name, by)
	}
	if amb, _ := m["ambiguous"].(bool); amb {
		return "ambiguous"
	}
	return "-"
}

func runProviderMachines(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var refresh bool
	setup := func(fs *flag.FlagSet) {
		fs.BoolVar(&refresh, "refresh", false, "ask the provider again instead of using the cached listing")
	}
	return cloudCall(prog, "providers machines", args, stdout, stderr, lookupEnv, setup, func(c *apiclient.Client, pos []string, _ outputFlags) (any, func(), error) {
		if len(pos) == 2 {
			var m cloudRow
			err := c.GetProviderMachine(context.Background(), pos[0], pos[1], &m)
			return m, func() {
				m["node_cell"] = machineNodeCell(m)
				printCloudTable(stdout, machineColumns, []cloudRow{m}, machineKeys...)
			}, err
		}
		if len(pos) != 1 {
			return nil, nil, newValidationError("usage: providers machines ACCOUNT [MACHINE]")
		}
		var out providerMachinesList
		err := c.ListProviderMachines(context.Background(), pos[0], refresh, &out)
		return out, func() {
			rows := make([]cloudRow, 0, len(out.Machines))
			for _, m := range out.Machines {
				m["node_cell"] = machineNodeCell(m)
				rows = append(rows, m)
			}
			printCloudTable(stdout, machineColumns, rows, machineKeys...)
		}, err
	})
}

// providerPowerActions maps the CLI verb to the API action.
var providerPowerActions = map[string]string{"start": "start", "stop": "stop", "restart": "reboot"}

func runProviderPower(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var confirm string
	setup := func(fs *flag.FlagSet) {
		fs.StringVar(&confirm, "confirm", "", "node name, required to stop or restart a machine that backs a node")
	}
	return cloudCall(prog, "providers power", args, stdout, stderr, lookupEnv, setup, func(c *apiclient.Client, pos []string, _ outputFlags) (any, func(), error) {
		if len(pos) != 3 {
			return nil, nil, newValidationError("usage: providers power ACCOUNT MACHINE start|stop|restart [--confirm NODE]")
		}
		action, ok := providerPowerActions[pos[2]]
		if !ok {
			return nil, nil, newValidationError("the action must be start, stop or restart")
		}
		body := cloudRow{"action": action}
		if confirm != "" {
			body["confirm"] = confirm
		}
		var out cloudRow
		err := c.CloudRequest(context.Background(), "POST", "/"+url.PathEscape(pos[0])+"/instances/"+url.PathEscape(pos[1])+"/actions", body, &out)
		return out, func() { _, _ = fmt.Fprintf(stdout, "%s %s: %s accepted\n", pos[0], pos[1], pos[2]) }, err
	})
}

func runProviderFirewall(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var sync bool
	var firewallID string
	setup := func(fs *flag.FlagSet) {
		fs.BoolVar(&sync, "sync", false, "make the rules this install owns match what a node needs")
		fs.StringVar(&firewallID, "firewall", "", "ID of the existing firewall attached to the machine (with --sync)")
	}
	return cloudCall(prog, "providers firewall", args, stdout, stderr, lookupEnv, setup, func(c *apiclient.Client, pos []string, _ outputFlags) (any, func(), error) {
		if len(pos) != 2 {
			return nil, nil, newValidationError("usage: providers firewall ACCOUNT MACHINE [--sync --firewall ID]")
		}
		var out cloudRow
		var err error
		if sync {
			if firewallID == "" {
				return nil, nil, newValidationError("--sync needs --firewall with the ID of the firewall attached to the machine")
			}
			err = c.SyncProviderFirewall(context.Background(), pos[0], pos[1], cloudRow{"firewall_id": firewallID}, &out)
		} else {
			err = c.GetProviderFirewall(context.Background(), pos[0], pos[1], &out)
		}
		return out, func() {
			id, _ := out["firewall_id"].(string)
			in, _ := out["in_sync"].(bool)
			_, _ = fmt.Fprintf(stdout, "firewall %q, owned rules in sync: %t\n", id, in)
		}, err
	})
}
