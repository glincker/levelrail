package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func storageBucketsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s storage buckets list [--app NAME]                  list buckets
  %[1]s storage buckets create --name N [--destination ID] [--app NAME] [--env-prefix P] [--public] [--quota-mb N] [--expire-days N] [--no-wait]
  %[1]s storage buckets update <id> [--public=true|false] [--quota-mb N] [--expire-days N]
  %[1]s storage buckets delete <id> [--purge]              remove a bucket, --purge also deletes its files
  %[1]s storage buckets bind <id> --app NAME [--env-prefix P]   inject its S3 env vars into an app at next container start
  %[1]s storage buckets unbind <id> --app NAME
  %[1]s storage buckets usage <id>                         stored size against the quota
  %[1]s storage buckets ls <id> [--prefix P] [--all]       list files, --all reads every page
  %[1]s storage buckets put <id> <key> <file>              upload a file
  %[1]s storage buckets get <id> <key> [--out FILE]        download a file
  %[1]s storage buckets put -r <id> <prefix> <folder> [--skip-same-size] [--yes]     upload a folder
  %[1]s storage buckets get -r <id> <prefix> --out <folder> [--skip-same-size] [--yes]  download a folder
  %[1]s storage buckets rm <id> <key>                      delete a file
  %[1]s storage buckets copy --from ID --to ID [--prefix P] [--overwrite] [--size-only] [--dry-run] [--yes]
  %[1]s storage buckets copy --from ID --to ID --server-side [--overwrite] [--dry-run] [--yes]
                                                           copy between buckets and check what arrived
  %[1]s storage buckets presign <id> <key> [--method GET|PUT] [--expires 15m]
  %[1]s storage buckets sweep <id>                         run the expire-after-N-days rule now
  %[1]s storage buckets unfinished [id] | remove <id>      uploads that never finished
  %[1]s storage buckets lifecycle get|set|dry-run <id> ...   expire files by prefix and age
  %[1]s storage buckets webhooks list|add|remove|deliveries <id> ...   signed object created and deleted events
  %[1]s storage buckets rotate-key <id>                    new secret key for a built-in bucket, restarts bound apps
%[2]s`, prog, commonFlagsHelp)
}

const bytesPerMB int64 = 1 << 20

func runStorageBuckets(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, storageBucketsUsage(prog))
		return exitUsage
	}
	rest := args[1:]
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, storageBucketsUsage(prog))
		return exitOK
	case "list":
		return runBucketsList(prog, rest, stdout, stderr, lookupEnv)
	case "create":
		return runBucketsCreate(prog, rest, stdout, stderr, lookupEnv)
	case "update":
		return runBucketsUpdate(prog, rest, stdout, stderr, lookupEnv)
	case "delete":
		return runBucketsDelete(prog, rest, stdout, stderr, lookupEnv)
	case "bind", "unbind":
		return runBucketsBind(prog, args[0], rest, stdout, stderr, lookupEnv)
	case "usage":
		return runBucketsUsage(prog, rest, stdout, stderr, lookupEnv)
	case "ls":
		return runBucketsLs(prog, rest, stdout, stderr, lookupEnv)
	case "put":
		return runBucketsPut(prog, rest, stdout, stderr, lookupEnv)
	case "get":
		return runBucketsGet(prog, rest, stdout, stderr, lookupEnv)
	case "copy":
		return runBucketsCopy(prog, rest, stdout, stderr, lookupEnv, os.Stdin)
	case "rm":
		return runBucketsRm(prog, rest, stdout, stderr, lookupEnv)
	case "presign":
		return runBucketsPresign(prog, rest, stdout, stderr, lookupEnv)
	case "sweep":
		return runBucketsSweep(prog, rest, stdout, stderr, lookupEnv)
	case "unfinished":
		return runBucketsUnfinished(prog, rest, stdout, stderr, lookupEnv)
	case "lifecycle":
		return dispatchSub(prog, "storage buckets lifecycle", storageBucketLifecycleUsage, storageBucketLifecycleSubs(), rest, stdout, stderr, lookupEnv)
	case "webhooks", "webhook":
		return dispatchSub(prog, "storage buckets webhooks", storageBucketWebhooksUsage, storageBucketWebhookSubs(), rest, stdout, stderr, lookupEnv)
	case "rotate-key":
		return runBucketsRotateKey(prog, rest, stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown storage buckets subcommand %q\n\n%s", prog, args[0], storageBucketsUsage(prog))
		return exitUsage
	}
}

func runBucketsList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var app string
	c, code, ok := parseCLICall(prog, "storage buckets list", storageBucketsUsage(prog), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&app, "app", "", "only buckets bound to this app")
	})
	if !ok {
		return code
	}
	buckets, err := c.client.ListStorageBuckets(context.Background(), app)
	if err != nil {
		return c.fail(fmt.Errorf("list buckets: %w", err))
	}
	return c.render(buckets, func() {
		if len(buckets) == 0 {
			_, _ = fmt.Fprintln(stdout, emptyNextStep("buckets", "storage buckets create --name NAME"))
			return
		}
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "ID\tNAME\tACCESS\tQUOTA\tEXPIRE\tAPPS")
		for _, b := range buckets {
			access, quota, expire := "private", "none", "never"
			if b.Public {
				access = "public"
			}
			if b.QuotaBytes > 0 {
				quota = fmt.Sprintf("%d MB", b.QuotaBytes/bytesPerMB)
			}
			if b.LifecycleDays > 0 {
				expire = fmt.Sprintf("%dd", b.LifecycleDays)
			}
			var apps []string
			for _, a := range b.Apps {
				apps = append(apps, a.AppName)
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", b.ID, b.Name, access, quota, expire, strings.Join(apps, ","))
		}
		_ = tw.Flush()
	})
}

func runBucketsCreate(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var name, dest, app, envPrefix string
	var public, noWait bool
	var quotaMB int64
	var days int
	c, code, ok := parseCLICall(prog, "storage buckets create", storageBucketsUsage(prog), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&name, "name", "", "bucket name (required)")
		fs.StringVar(&dest, "destination", "", "storage destination id (default: built-in object storage, see storage list)")
		fs.StringVar(&app, "app", "", "bind to this app right away")
		fs.StringVar(&envPrefix, "env-prefix", "", "env var prefix for the binding (default S3)")
		fs.BoolVar(&public, "public", false, "serve files without authentication")
		fs.Int64Var(&quotaMB, "quota-mb", 0, "size limit in MB, 0 for none")
		fs.IntVar(&days, "expire-days", 0, "delete files older than this many days, 0 for never")
		fs.BoolVar(&noWait, "no-wait", false, "return as soon as the bucket is recorded instead of waiting until it is ready")
	})
	if !ok {
		return code
	}
	if name == "" {
		return c.invalid("--name is required")
	}
	b, err := c.client.CreateStorageBucket(context.Background(), apiclient.CreateStorageBucketRequest{
		Name: name, TargetID: dest, AppName: app, EnvPrefix: envPrefix, Public: public, QuotaBytes: quotaMB * bytesPerMB, LifecycleDays: days,
	})
	if err != nil {
		return c.fail(fmt.Errorf("create bucket %q: %w", name, err))
	}
	confirmedReady := false
	if !noWait && b.State == bucketStatePending {
		progress := io.Writer(stderr)
		if c.jsonOut {
			progress = io.Discard
		}
		final, werr := waitBucketReady(context.Background(), c.client, b, prog, progress, isTerminal(os.Stderr), lookupEnv)
		if werr != nil {
			return c.fail(werr)
		}
		b.State, b.StateReason = final.State, final.StateReason
		confirmedReady = final.State == bucketStateReady
	}
	return c.render(b, func() {
		// Only claim readiness when the wait actually saw it.
		verb := "created"
		if confirmedReady {
			verb = "created, ready"
		}
		_, _ = fmt.Fprintf(stdout, "bucket %q %s (id %s)\n", b.Name, verb, b.ID)
		if len(b.EnvKeys) > 0 {
			_, _ = fmt.Fprintf(stdout, "bound to %s; env vars %s arrive at the next container start\n", app, strings.Join(b.EnvKeys, ", "))
		}
	})
}

func runBucketsUpdate(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var public bool
	var quotaMB int64
	var days int
	c, code, ok := parseCLICall(prog, "storage buckets update", storageBucketsUsage(prog), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.BoolVar(&public, "public", false, "serve files without authentication")
		fs.Int64Var(&quotaMB, "quota-mb", 0, "size limit in MB, 0 for none")
		fs.IntVar(&days, "expire-days", 0, "delete files older than this many days, 0 for never")
	})
	if !ok {
		return code
	}
	id, ok := requireOneArg(c.fs, stderr, prog, "storage buckets update", "bucket id")
	if !ok {
		return exitUsage
	}
	req := apiclient.UpdateStorageBucketRequest{}
	c.fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "public":
			req.Public = &public
		case "quota-mb":
			q := quotaMB * bytesPerMB
			req.QuotaBytes = &q
		case "expire-days":
			req.LifecycleDays = &days
		}
	})
	if req.Public == nil && req.QuotaBytes == nil && req.LifecycleDays == nil {
		return c.invalid("pass at least one of --public, --quota-mb, --expire-days")
	}
	b, err := c.client.UpdateStorageBucket(context.Background(), id, req)
	if err != nil {
		return c.fail(fmt.Errorf("update bucket %q: %w", id, err))
	}
	return c.render(b, func() { _, _ = fmt.Fprintf(stdout, "bucket %q updated\n", b.Name) })
}

func runBucketsDelete(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var purge bool
	c, code, ok := parseCLICall(prog, "storage buckets delete", storageBucketsUsage(prog), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.BoolVar(&purge, "purge", false, "also delete every file in the bucket")
	})
	if !ok {
		return code
	}
	id, ok := requireOneArg(c.fs, stderr, prog, "storage buckets delete", "bucket id")
	if !ok {
		return exitUsage
	}
	state, err := c.client.DeleteStorageBucket(context.Background(), id, purge)
	if err != nil {
		return c.fail(fmt.Errorf("delete bucket %q: %w", id, err))
	}
	if state != "" {
		return c.render(map[string]any{"deleted": false, "state": state}, func() {
			_, _ = fmt.Fprintf(stdout, "bucket %q is %s, not removed yet: check with \"%s storage buckets list\"\n", id, state, prog)
		})
	}
	return c.render(map[string]bool{"deleted": true}, func() { _, _ = fmt.Fprintf(stdout, "bucket %q deleted\n", id) })
}

func runBucketsBind(prog, verb string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var app, envPrefix string
	label := "storage buckets " + verb
	c, code, ok := parseCLICall(prog, label, storageBucketsUsage(prog), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&app, "app", "", "app name (required)")
		fs.StringVar(&envPrefix, "env-prefix", "", "env var prefix (default S3)")
	})
	if !ok {
		return code
	}
	id, ok := requireOneArg(c.fs, stderr, prog, label, "bucket id")
	if !ok {
		return exitUsage
	}
	if app == "" {
		return c.invalid("--app is required")
	}
	if verb == "unbind" {
		if err := c.client.UnbindAppBucket(context.Background(), app, id); err != nil {
			return c.fail(fmt.Errorf("unbind bucket %q from %q: %w", id, app, err))
		}
		return c.render(map[string]bool{"unbound": true}, func() { _, _ = fmt.Fprintf(stdout, "bucket %q unbound from %s\n", id, app) })
	}
	b, err := c.client.BindAppBucket(context.Background(), app, id, envPrefix)
	if err != nil {
		return c.fail(fmt.Errorf("bind bucket %q to %q: %w", id, app, err))
	}
	return c.render(b, func() {
		_, _ = fmt.Fprintf(stdout, "bucket %q bound to %s; env vars %s arrive at the next container start\n", b.Name, app, strings.Join(b.EnvKeys, ", "))
	})
}

func runBucketsRotateKey(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	const label = "storage buckets rotate-key"
	c, code, ok := parseCLICall(prog, label, storageBucketsUsage(prog), args, stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	id, ok := requireOneArg(c.fs, stderr, prog, label, "bucket id")
	if !ok {
		return exitUsage
	}
	b, err := c.client.RotateBucketKey(context.Background(), id)
	if err != nil {
		return c.fail(fmt.Errorf("rotate key of bucket %q: %w", id, err))
	}
	return c.render(b, func() {
		_, _ = fmt.Fprintf(stdout, "new key issued for bucket %q; bound apps pick it up when they restart\n", b.Name)
	})
}

func runBucketsUsage(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c, code, ok := parseCLICall(prog, "storage buckets usage", storageBucketsUsage(prog), args, stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	id, ok := requireOneArg(c.fs, stderr, prog, "storage buckets usage", "bucket id")
	if !ok {
		return exitUsage
	}
	u, err := c.client.BucketUsage(context.Background(), id)
	if err != nil {
		return c.fail(fmt.Errorf("bucket usage %q: %w", id, err))
	}
	return c.render(u, func() {
		quota := "no quota"
		if u.QuotaBytes > 0 {
			quota = fmt.Sprintf("of %d MB", u.QuotaBytes/bytesPerMB)
		}
		_, _ = fmt.Fprintf(stdout, "%d files, %d bytes %s\n", u.Objects, u.Bytes, quota)
	})
}

func runBucketsLs(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var prefix string
	var all bool
	c, code, ok := parseCLICall(prog, "storage buckets ls", storageBucketsUsage(prog), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&prefix, "prefix", "", "only keys starting with this")
		fs.BoolVar(&all, "all", false, "read every page, not only the first")
	})
	if !ok {
		return code
	}
	id, ok := requireOneArg(c.fs, stderr, prog, "storage buckets ls", "bucket id")
	if !ok {
		return exitUsage
	}
	page, err := listBucketPages(context.Background(), c.client, id, prefix, all)
	if err != nil {
		return c.fail(fmt.Errorf("list files in %q: %w", id, err))
	}
	return c.render(page, func() {
		tw := tabwriter.NewWriter(termWriter(stdout), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "KEY\tSIZE\tMODIFIED")
		for _, o := range page.Objects {
			_, _ = fmt.Fprintf(tw, "%s\t%d\t%s\n", o.Key, o.Size, o.LastModified.Format("2006-01-02 15:04"))
		}
		_ = tw.Flush()
		if page.Next != "" {
			_, _ = fmt.Fprintln(stdout, "more files exist, use --all or narrow with --prefix")
		}
	})
}

// listBucketPages reads the first page, or with all follows page.Next to the end.
func listBucketPages(ctx context.Context, client *apiclient.Client, id, prefix string, all bool) (apiclient.BucketObjects, error) {
	page, err := client.ListBucketObjects(ctx, id, prefix, "")
	seen := map[string]bool{}
	for pages := 1; err == nil && all && page.Next != ""; pages++ {
		if seen[page.Next] || pages >= bucketMaxPages {
			return page, newValidationError("the server listing does not end, narrow with --prefix")
		}
		seen[page.Next] = true
		var more apiclient.BucketObjects
		err = retryLimited(func() (err error) {
			more, err = client.ListBucketObjects(ctx, id, prefix, page.Next)
			return err
		})
		page.Objects, page.Next = append(page.Objects, more.Objects...), more.Next
	}
	return page, err
}

func runBucketsPut(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var recursive bool
	var o bucketDirOptions
	c, code, ok := parseCLICall(prog, "storage buckets put", storageBucketsUsage(prog), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		bindBucketDirFlags(fs, &recursive, &o)
	})
	if !ok {
		return code
	}
	if recursive {
		rest, ok := requireArgs(c.fs, stderr, prog, "storage buckets put -r", "<id> <prefix> <folder>", 3)
		if !ok {
			return exitUsage
		}
		o.bucket, o.prefix, o.dir = rest[0], rest[1], rest[2]
		return runBucketDir(c, false, o, os.Stdin)
	}
	rest, ok := requireArgs(c.fs, stderr, prog, "storage buckets put", "<id> <key> <file>", 3)
	if !ok {
		return exitUsage
	}
	data, err := os.ReadFile(rest[2]) //nolint:gosec // the operator names the file to upload
	if err != nil {
		return c.fail(fmt.Errorf("read %s: %w", rest[2], err))
	}
	uploaded, err := c.client.UploadBucketObject(context.Background(), rest[0], rest[1], data)
	if err != nil {
		return c.fail(fmt.Errorf("upload %q: %w", rest[1], err))
	}
	return c.render(uploaded, func() { _, _ = fmt.Fprintf(stdout, "uploaded %s (%d bytes)\n", uploaded.Key, uploaded.Size) })
}

func runBucketsGet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var out string
	var recursive bool
	var o bucketDirOptions
	c, code, ok := parseCLICall(prog, "storage buckets get", storageBucketsUsage(prog), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&out, "out", "", "write to this file instead of stdout, or the target folder with -r")
		bindBucketDirFlags(fs, &recursive, &o)
	})
	if !ok {
		return code
	}
	if recursive {
		rest, ok := requireArgs(c.fs, stderr, prog, "storage buckets get -r", "<id> <prefix> --out <folder>", 2)
		if !ok {
			return exitUsage
		}
		if out == "" {
			return c.invalid("--out <folder> is required with -r")
		}
		o.bucket, o.prefix, o.dir = rest[0], rest[1], out
		return runBucketDir(c, true, o, os.Stdin)
	}
	rest, ok := requireArgs(c.fs, stderr, prog, "storage buckets get", "<id> <key>", 2)
	if !ok {
		return exitUsage
	}
	data, err := c.client.DownloadBucketObject(context.Background(), rest[0], rest[1])
	if err != nil {
		return c.fail(fmt.Errorf("download %q: %w", rest[1], err))
	}
	if out == "" {
		_, _ = stdout.Write(data)
		return exitOK
	}
	if err := os.WriteFile(out, data, 0o600); err != nil {
		return c.fail(fmt.Errorf("write %s: %w", out, err))
	}
	_, _ = fmt.Fprintf(stderr, "saved %d bytes to %s\n", len(data), out)
	return exitOK
}

func bindBucketDirFlags(fs *flag.FlagSet, recursive *bool, o *bucketDirOptions) {
	fs.BoolVar(recursive, "r", false, "copy a whole folder")
	fs.BoolVar(&o.yes, "yes", false, "with -r, copy and replace without asking")
	fs.BoolVar(&o.skipSameSize, "skip-same-size", false, "with -r, leave files of the same size alone")
}

func runBucketsRm(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c, code, ok := parseCLICall(prog, "storage buckets rm", storageBucketsUsage(prog), args, stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	rest, ok := requireArgs(c.fs, stderr, prog, "storage buckets rm", "<id> <key>", 2)
	if !ok {
		return exitUsage
	}
	if err := c.client.DeleteBucketObject(context.Background(), rest[0], rest[1]); err != nil {
		return c.fail(fmt.Errorf("delete %q: %w", rest[1], err))
	}
	return c.render(map[string]bool{"deleted": true}, func() { _, _ = fmt.Fprintf(stdout, "deleted %s\n", rest[1]) })
}

func runBucketsPresign(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var method, expires string
	c, code, ok := parseCLICall(prog, "storage buckets presign", storageBucketsUsage(prog), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&method, "method", "GET", "GET to download or PUT to upload")
		fs.StringVar(&expires, "expires", "15m", "how long the URL works, up to 168h")
	})
	if !ok {
		return code
	}
	rest, ok := requireArgs(c.fs, stderr, prog, "storage buckets presign", "<id> <key>", 2)
	if !ok {
		return exitUsage
	}
	ttl, err := time.ParseDuration(expires)
	if err != nil || ttl <= 0 {
		return c.invalid("--expires must be a positive duration such as 15m or 24h")
	}
	p, err := c.client.PresignBucketObject(context.Background(), rest[0], rest[1], strings.ToUpper(method), int(ttl.Seconds()))
	if err != nil {
		return c.fail(fmt.Errorf("presign %q: %w", rest[1], err))
	}
	return c.render(p, func() { _, _ = fmt.Fprintln(stdout, p.URL) })
}

func runBucketsSweep(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c, code, ok := parseCLICall(prog, "storage buckets sweep", storageBucketsUsage(prog), args, stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	id, ok := requireOneArg(c.fs, stderr, prog, "storage buckets sweep", "bucket id")
	if !ok {
		return exitUsage
	}
	res, err := c.client.RunBucketLifecycle(context.Background(), id)
	if err != nil {
		return c.fail(fmt.Errorf("sweep bucket %q: %w", id, err))
	}
	return c.render(res, func() { _, _ = fmt.Fprintf(stdout, "removed %d files (%d bytes)\n", res.Deleted, res.Bytes) })
}

const (
	bucketStatePending = "pending"
	bucketStateReady   = "ready"
	bucketStateFailed  = "failed"
)

// bucketLister is the one client call the readiness wait needs.
type bucketLister interface {
	ListStorageBuckets(ctx context.Context, app string) ([]apiclient.StorageBucket, error)
}

// waitBucketReady polls the bucket list until the controller settles the bucket.
// The poll and timeout come from the same env keys the database wait uses.
func waitBucketReady(ctx context.Context, client bucketLister, b apiclient.StorageBucket, prog string, w io.Writer, tty bool, lookupEnv func(string) (string, bool)) (apiclient.StorageBucket, error) {
	poll := envDurationOr(lookupEnv, envProvisionPoll, provisionPollDefault)
	timeout := envDurationOr(lookupEnv, envProvisionTimeout, provisionTimeoutDefault)
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	frames := []string{"|", "/", "-", "\\"}
	for tick := 0; ; tick++ {
		items, err := client.ListStorageBuckets(ctx, "")
		if err == nil {
			for _, it := range items {
				if it.ID != b.ID {
					continue
				}
				switch it.State {
				case bucketStateReady, "":
					if tty {
						_, _ = fmt.Fprint(w, "\r\033[K")
					}
					return it, nil
				case bucketStateFailed:
					if tty {
						_, _ = fmt.Fprint(w, "\r\033[K")
					}
					return it, newValidationError("bucket %q failed to become ready: %s", b.Name, it.StateReason)
				}
			}
		}
		if tty {
			_, _ = fmt.Fprintf(w, "\r%s waiting for bucket %q to be ready", frames[tick%len(frames)], b.Name)
		} else {
			_, _ = fmt.Fprintf(w, "waiting for bucket %q to be ready\n", b.Name)
		}
		select {
		case <-ctx.Done():
			if tty {
				_, _ = fmt.Fprint(w, "\r\033[K")
			}
			return b, newValidationError("timed out after %s waiting for bucket %q to be ready; check later with \"%s storage buckets list\"", timeout, b.Name, prog)
		case <-time.After(poll):
		}
	}
}
