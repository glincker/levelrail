package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// adoptPoll is how often a waiting adopt looks at the job; tests shorten it.
var adoptPoll = 2 * time.Second

func providersAdoptUsage(prog string) string {
	// ref: 377f4374626c
	return fmt.Sprintf(`Usage:
  %[1]s providers adopt ACCOUNT MACHINE [--host-key SHA256:...] [--name N] [--user U] [--port P] [--role R] [--control-plane HOST:PORT] [--key-installed] [--no-wait]
  %[1]s providers adopt ACCOUNT --all|--ids a,b [--host-key a=SHA256:...,b=SHA256:...]
  %[1]s providers ssh-key                    the public adoption key of this install
  %[1]s providers adoptions [JOB] [--account ACCOUNT] [--cancel JOB]

Without --host-key the run only scans the machine and prints its host key fingerprints; compare them with the machine console and run again with the one you trust.
`, prog)
}

func splitHostKeys(v string) (single string, perMachine map[string]string, err error) {
	if v == "" {
		return "", nil, nil
	}
	if !strings.Contains(v, "=") {
		return v, nil, nil
	}
	perMachine = map[string]string{}
	for _, p := range strings.Split(v, ",") {
		id, fp, ok := strings.Cut(strings.TrimSpace(p), "=")
		if !ok || id == "" || fp == "" {
			return "", nil, newValidationError("--host-key with several machines is id=fingerprint,id=fingerprint")
		}
		perMachine[id] = fp
	}
	return "", perMachine, nil
}

func adoptItemRows(job cloudRow) []cloudRow {
	items, _ := job["items"].([]any)
	rows := make([]cloudRow, 0, len(items))
	for _, it := range items {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		row := cloudRow{"machine_id": m["machine_id"], "state": m["state"]}
		if res, ok := m["result"].(map[string]any); ok {
			row["node"], row["error"], row["next"] = res["name"], res["error"], res["next_step"]
		}
		rows = append(rows, row)
	}
	return rows
}

// pendingKeys lists the fingerprints of items that stopped for confirmation.
func pendingKeys(job cloudRow) []string {
	items, _ := job["items"].([]any)
	var out []string
	for _, it := range items {
		m, _ := it.(map[string]any)
		res, _ := m["result"].(map[string]any)
		if res == nil || res["status"] != "pending_host_key" {
			continue
		}
		keys, _ := res["host_keys"].([]any)
		for _, k := range keys {
			if km, ok := k.(map[string]any); ok {
				out = append(out, fmt.Sprintf("%v  %v  %v", m["machine_id"], km["type"], km["fingerprint"]))
			}
		}
	}
	return out
}

func waitAdoptJob(ctx context.Context, c *apiclient.Client, id string) (cloudRow, error) {
	for {
		var job cloudRow
		if err := c.PoolRequest(ctx, "GET", "/adoptions/"+url.PathEscape(id), nil, &job); err != nil {
			return nil, err
		}
		if s, _ := job["state"].(string); s != "queued" && s != "running" {
			return job, nil
		}
		select {
		case <-ctx.Done():
			return job, ctx.Err()
		case <-time.After(adoptPoll):
		}
	}
}

func runProviderAdopt(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var o struct {
		hostKey, name, user, role, cp string
		port                          int
		all, keyInstalled, noWait     bool
		ids                           string
	}
	setup := func(fs *flag.FlagSet) {
		fs.StringVar(&o.hostKey, "host-key", "", "host key fingerprint you trust (SHA256:...), or id=fingerprint pairs for several machines")
		fs.StringVar(&o.name, "name", "", "node name, default derived from the machine name")
		fs.StringVar(&o.user, "user", "", "SSH user, default root")
		fs.IntVar(&o.port, "port", 0, "SSH port, default 22")
		fs.StringVar(&o.role, "role", "", "node role: general or build")
		fs.StringVar(&o.cp, "control-plane", "", "host:port the new agent dials, default the advertised address")
		fs.BoolVar(&o.all, "all", false, "adopt every running machine that is not a node yet")
		fs.StringVar(&o.ids, "ids", "", "comma separated machine ids")
		fs.BoolVar(&o.keyInstalled, "key-installed", false, "you already added the adoption key to the machine (for providers that cannot install it)")
		fs.BoolVar(&o.noWait, "no-wait", false, "print the job and return, follow it with providers adoptions")
	}
	return cloudCall(prog, "providers adopt", args, stdout, stderr, lookupEnv, setup, func(c *apiclient.Client, pos []string, _ outputFlags) (any, func(), error) {
		ctx := context.Background()
		if len(pos) == 0 {
			return nil, nil, newValidationError("an account ID is required")
		}
		acct := url.PathEscape(pos[0])
		single, perMachine, err := splitHostKeys(o.hostKey)
		if err != nil {
			return nil, nil, err
		}
		body := cloudRow{"username": o.user, "port": o.port, "role": o.role, "control_plane_addr": o.cp, "key_installed": o.keyInstalled}
		var job cloudRow
		switch {
		case len(pos) == 2 && !o.all && o.ids == "":
			body["name"], body["host_key"] = o.name, single
			err = c.CloudRequest(ctx, "POST", "/"+acct+"/machines/"+url.PathEscape(pos[1])+"/adopt", body, &job)
		case len(pos) == 1 && (o.all || o.ids != ""):
			ids := splitCSV(o.ids)
			if o.all {
				if ids, err = runningUnadopted(ctx, c, acct); err != nil {
					return nil, nil, err
				}
			}
			body["machine_ids"] = ids
			if perMachine != nil {
				body["host_keys"] = perMachine
			}
			err = c.CloudRequest(ctx, "POST", "/"+acct+"/machines/adopt", body, &job)
		default:
			return nil, nil, newValidationError("give ACCOUNT MACHINE, or ACCOUNT with --all or --ids")
		}
		if err != nil {
			return nil, nil, err
		}
		if !o.noWait {
			if job, err = waitAdoptJob(ctx, c, fmt.Sprint(job["id"])); err != nil {
				return nil, nil, err
			}
		}
		return job, func() {
			printCloudTable(stdout, []string{"MACHINE", "STATE", "NODE", "ERROR", "NEXT STEP"}, adoptItemRows(job), "machine_id", "state", "node", "error", "next")
			for _, line := range pendingKeys(job) {
				_, _ = fmt.Fprintln(stdout, "host key: "+line)
			}
			if len(pendingKeys(job)) > 0 {
				_, _ = fmt.Fprintln(stdout, "Compare the fingerprint with the machine console, then run again with --host-key.")
			}
		}, nil
	})
}

// runningUnadopted lists the machines --all would take.
func runningUnadopted(ctx context.Context, c *apiclient.Client, acct string) ([]string, error) {
	var list providerMachinesList
	if err := c.CloudRequest(ctx, "GET", "/"+acct+"/machines", nil, &list); err != nil {
		return nil, err
	}
	var ids []string
	for _, m := range list.Machines {
		if st, _ := m["state"].(string); st != "running" {
			continue
		}
		if _, isNode := m["node"].(map[string]any); isNode {
			continue
		}
		if amb, _ := m["ambiguous"].(bool); amb {
			continue
		}
		ids = append(ids, fmt.Sprint(m["id"]))
	}
	if len(ids) == 0 {
		return nil, newValidationError("no running machine without a node was found")
	}
	return ids, nil
}

func runProviderSSHKey(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	return cloudCall(prog, "providers ssh-key", args, stdout, stderr, lookupEnv, nil, func(c *apiclient.Client, _ []string, _ outputFlags) (any, func(), error) {
		var out cloudRow
		err := c.PoolRequest(context.Background(), "GET", "/ssh-key", nil, &out)
		return out, func() {
			_, _ = fmt.Fprintln(stdout, out["public_key"])
			_, _ = fmt.Fprintln(stdout, "fingerprint: "+fmt.Sprint(out["fingerprint"]))
		}, err
	})
}

func runProviderAdoptions(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var account, cancel string
	setup := func(fs *flag.FlagSet) {
		fs.StringVar(&account, "account", "", "only jobs of this account")
		fs.StringVar(&cancel, "cancel", "", "cancel this job")
	}
	return cloudCall(prog, "providers adoptions", args, stdout, stderr, lookupEnv, setup, func(c *apiclient.Client, pos []string, _ outputFlags) (any, func(), error) {
		ctx := context.Background()
		if cancel != "" {
			var job cloudRow
			err := c.PoolRequest(ctx, "POST", "/adoptions/"+url.PathEscape(cancel)+"/cancel", cloudRow{}, &job)
			return job, func() { _, _ = fmt.Fprintf(stdout, "%s: %v\n", cancel, job["state"]) }, err
		}
		if len(pos) == 1 {
			var job cloudRow
			err := c.PoolRequest(ctx, "GET", "/adoptions/"+url.PathEscape(pos[0]), nil, &job)
			return job, func() {
				printCloudTable(stdout, []string{"MACHINE", "STATE", "NODE", "ERROR", "NEXT STEP"}, adoptItemRows(job), "machine_id", "state", "node", "error", "next")
			}, err
		}
		path := "/adoptions"
		if account != "" {
			path += "?account=" + url.QueryEscape(account)
		}
		var rows []cloudRow
		err := c.PoolRequest(ctx, "GET", path, nil, &rows)
		return rows, func() {
			printCloudTable(stdout, []string{"JOB", "ACCOUNT", "STATE", "CREATED"}, rows, "id", "account_id", "state", "created_at")
		}, err
	})
}
