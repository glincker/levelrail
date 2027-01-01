package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

func storageUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s storage providers                       list provider presets (aws, r2, b2, minio, wasabi, gcs, custom)
  %[1]s storage list                            list connected storage destinations
  %[1]s storage add <bucket url> --access-key-id ID --secret-access-key KEY [flags]   provider, endpoint, bucket and
      region are read from the address (s3://bucket or the https address of a known provider)
  %[1]s storage add --name N --provider P --bucket B --access-key-id ID --secret-access-key KEY [flags]
  %[1]s storage add --name N --provider P --bucket B --use-connection REF [flags]
  %[1]s storage test <id>                       write, read back and delete a probe object
  %[1]s storage delete <id> [--yes]             disconnect a destination
  %[1]s storage destinations ls|add|test|default   destination commands (add --node N for a node directory)
  %[1]s storage buckets <subcommand>            named buckets bound to apps (run "storage buckets help")
  %[1]s storage builtin status|enable|disable   object storage run by this server

Add flags:
  --provider string        aws, r2, b2, minio, wasabi, gcs, or custom (default custom)
  --account-id string      Cloudflare account id (r2)
  --region string          bucket region (aws, b2, wasabi)
  --endpoint string        endpoint URL (minio, custom; overrides the preset)
  --use-connection string  take the key from this saved connection (its ref), no copy is stored
  --virtual-hosted         use virtual-hosted addressing instead of path style
  --skip-verify            save without running the connection test first
  --node string            store on this enrolled node's confined directory instead of S3 (no credentials)
  --directory string       directory under the node's storage root (default backups)
  --quota-gb float         soft quota in GB, flagged when exceeded (0 = none)

Default:
  %[1]s storage destinations default                   show the default per data class
  %[1]s storage destinations default set <class> <id>  classes: backups, archives, artifacts, cache, dumps
  %[1]s storage destinations default clear <class>
%[2]s`, prog, commonFlagsHelp)
}

func runStorage(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, storageUsage(prog))
		return exitUsage
	}
	rest := args[1:]
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, storageUsage(prog))
		return exitOK
	case "providers":
		return runStorageProviders(prog, rest, stdout, stderr, lookupEnv)
	case "list":
		return runStorageList(prog, rest, stdout, stderr, lookupEnv)
	case "add":
		return runStorageAdd(prog, rest, stdout, stderr, lookupEnv)
	case "test":
		return runStorageTest(prog, rest, stdout, stderr, lookupEnv)
	case "delete":
		return runStorageDelete(prog, rest, stdout, stderr, lookupEnv)
	case "destinations":
		return runStorageDestinations(prog, rest, stdout, stderr, lookupEnv)
	case "builtin":
		return runStorageBuiltin(prog, rest, stdout, stderr, lookupEnv)
	case "buckets":
		return runStorageBuckets(prog, rest, stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown storage subcommand %q\n\n%s", prog, args[0], storageUsage(prog))
		return exitUsage
	}
}

func runStorageProviders(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c, code, ok := parseCLICall(prog, "storage providers", storageUsage(prog), args, stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	providers, err := c.client.ListStorageProviders(context.Background())
	if err != nil {
		return c.fail(fmt.Errorf("list storage providers: %w", err))
	}
	return c.render(providers, func() {
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "ID\tNAME\tNEEDS")
		for _, p := range providers {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", p.ID, p.Label, providerNeeds(p))
		}
		_ = tw.Flush()
	})
}

func providerNeeds(p apiclient.StorageProvider) string {
	var needs []string
	if p.NeedsAccountID {
		needs = append(needs, "account-id")
	}
	if p.NeedsRegion {
		needs = append(needs, "region")
	}
	if p.NeedsEndpoint {
		needs = append(needs, "endpoint")
	}
	if len(needs) == 0 {
		return "-"
	}
	out := needs[0]
	for _, n := range needs[1:] {
		out += ", " + n
	}
	return out
}

func runStorageList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c, code, ok := parseCLICall(prog, "storage list", storageUsage(prog), args, stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	dests, err := c.client.ListStorageDestinations(context.Background())
	if err != nil {
		return c.fail(fmt.Errorf("list storage destinations: %w", err))
	}
	return c.render(dests, func() {
		if len(dests) == 0 {
			_, _ = fmt.Fprintln(stdout, "no storage destinations")
			return
		}
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "ID\tNAME\tPROVIDER\tLOCATION\tUSED\tQUOTA\tEST COST/MO\tDEFAULT FOR")
		for _, d := range dests {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t$%.2f\t%s\n", d.ID, d.Name, d.Preset, destinationLocation(d), humanBytes(d.UsedBytes), quotaLabel(d), d.MonthlyCostUSD, joinOrDash(d.DefaultFor))
		}
		_ = tw.Flush()
	})
}

// storagePresetOf keeps the providers that have their own destination preset, the rest are custom.
func storagePresetOf(b bucketURL) string {
	switch b.preset {
	case "aws", "r2", "b2", "wasabi", "gcs", "minio":
		return b.preset
	}
	return "custom"
}

func runStorageAdd(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var req apiclient.StorageDestinationRequest
	var virtualHosted, skipVerify bool
	var node, directory string
	var quotaGB float64
	c, code, ok := parseCLICall(prog, "storage add", storageUsage(prog), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&req.Name, "name", "", "display name (required)")
		fs.StringVar(&req.Preset, "provider", "custom", "provider preset")
		fs.StringVar(&req.Bucket, "bucket", "", "bucket name (required)")
		fs.StringVar(&req.Region, "region", "", "bucket region")
		fs.StringVar(&req.Endpoint, "endpoint", "", "endpoint URL")
		fs.StringVar(&req.AccountID, "account-id", "", "Cloudflare account id")
		fs.StringVar(&req.AccessKeyID, "access-key-id", "", "access key id (required)")
		fs.StringVar(&req.SecretAccessKey, "secret-access-key", "", "secret access key (required)")
		fs.StringVar(&req.UseConnection, "use-connection", "", "take the key from this saved connection (its ref) instead of the two key flags")
		fs.BoolVar(&virtualHosted, "virtual-hosted", false, "virtual-hosted addressing")
		fs.BoolVar(&skipVerify, "skip-verify", false, "skip the connection test")
		fs.StringVar(&node, "node", "", "enrolled node id for a node directory destination")
		fs.StringVar(&directory, "directory", "", "directory under the node storage root")
		fs.Float64Var(&quotaGB, "quota-gb", 0, "soft quota in GB")
	})
	if !ok {
		return code
	}
	if len(c.fs.Args()) > 0 {
		if node != "" {
			return c.invalid("a bucket address cannot be combined with --node")
		}
		// The default provider must not read as a choice the address contradicts.
		if !flagWasSet(c.fs, "provider") {
			req.Preset = ""
		}
		if err := readBucketAddress("storage add", c.fs.Args(), storagePresetOf, c.stderr, &req.Preset, &req.Endpoint, &req.Bucket, &req.Region, &req.Name); err != nil {
			return c.fail(err)
		}
	}
	if quotaGB > 0 {
		q := int64(quotaGB * 1e9)
		req.QuotaBytes = &q
	}
	if req.UseConnection != "" && (req.AccessKeyID != "" || req.SecretAccessKey != "" || node != "") {
		return c.invalid("--use-connection cannot be combined with key flags or --node")
	}
	if node != "" {
		req.Kind, req.NodeID, req.Directory = "agent", node, directory
		if req.Name == "" {
			return c.invalid("--name is required")
		}
		req.Verify = !skipVerify
		created, err := c.client.CreateStorageDestination(context.Background(), req)
		if err != nil {
			return c.fail(fmt.Errorf("add storage destination %q: %w", req.Name, err))
		}
		return c.render(created, func() {
			_, _ = fmt.Fprintf(stdout, "storage destination %q connected (id %s, node %s)\n", created.Name, created.ID, created.NodeID)
		})
	}
	if req.Name == "" || req.Bucket == "" || (req.UseConnection == "" && (req.AccessKeyID == "" || req.SecretAccessKey == "")) {
		return c.invalid("--name, --bucket and either --use-connection or --access-key-id with --secret-access-key are required")
	}
	if virtualHosted {
		f := false
		req.PathStyle = &f
	}
	req.Verify = !skipVerify
	created, err := c.client.CreateStorageDestination(context.Background(), req)
	if err != nil {
		return c.fail(fmt.Errorf("add storage destination %q: %w", req.Name, err))
	}
	return c.render(created, func() {
		_, _ = fmt.Fprintf(stdout, "storage destination %q connected (id %s, %s)\n", created.Name, created.ID, created.Preset)
	})
}

func runStorageTest(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c, code, ok := parseCLICall(prog, "storage test", storageUsage(prog), args, stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	id, ok := requireOneArg(c.fs, stderr, prog, "storage test", "storage destination id")
	if !ok {
		return exitUsage
	}
	res, err := c.client.TestStorageDestination(context.Background(), id)
	if err != nil {
		return c.fail(fmt.Errorf("test storage destination %q: %w", id, err))
	}
	if rc := c.render(res, func() {
		for _, s := range res.Steps {
			status := "ok"
			if !s.OK {
				status = "failed: " + s.Error
			}
			_, _ = fmt.Fprintf(stdout, "%-7s %s\n", s.Name, status)
		}
		if res.OK {
			_, _ = fmt.Fprintf(stdout, "storage destination %q is working\n", id)
		} else if res.Fix != "" {
			_, _ = fmt.Fprintf(stdout, "suggested fix: %s\n", res.Fix)
		}
	}); rc != exitOK {
		return rc
	}
	if !res.OK {
		return c.fail(errors.New("connection test failed (" + res.Reason + "): " + res.Message))
	}
	return exitOK
}

func runStorageDelete(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var yes bool
	c, code, ok := parseCLICall(prog, "storage delete", storageUsage(prog), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.BoolVar(&yes, "yes", false, "delete without asking for confirmation")
	})
	if !ok {
		return code
	}
	id, ok := requireOneArg(c.fs, stderr, prog, "storage delete", "storage destination id")
	if !ok {
		return exitUsage
	}
	if err := confirmOnTerminal(os.Stdin, stderr, fmt.Sprintf("Delete storage destination %q", id), yes); err != nil {
		return c.fail(err)
	}
	if err := c.client.DeleteStorageDestination(context.Background(), id); err != nil {
		var apiErr *apiclient.APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusConflict && strings.Contains(apiErr.Message, "backup history") {
			return c.fail(fmt.Errorf("delete storage destination %q: %w\nbackups still point at it. List every one, including history of deleted apps, with \"%[3]s backups list-all --target %[4]s\"; for live resources use \"%[3]s backups list <database>\" or \"%[3]s app-volume-backups list <app> <volume>\". Remove each with \"backups delete <database> <backup-id>\" or \"app-volume-backups delete <app> <volume> <backup-id>\", then retry. Nothing was deleted", id, err, prog, id))
		}
		return c.fail(fmt.Errorf("delete storage destination %q: %w", id, err))
	}
	return c.render(map[string]bool{"deleted": true}, func() {
		_, _ = fmt.Fprintf(stdout, "storage destination %q disconnected\n", id)
	})
}
