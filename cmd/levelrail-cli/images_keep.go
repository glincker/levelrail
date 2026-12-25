package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runImagesUpstream(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: e42e66de5217
	var check bool
	c, code, ok := parseImagesCall(prog, "images upstream", args, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.BoolVar(&check, "check", false, "ask the registries now instead of showing the last answers")
	})
	if !ok {
		return code
	}
	if !check && len(c.rest) > 0 {
		return usageError(stderr, prog, "images upstream takes app names only with --check")
	}
	var res apiclient.ImageUpstreamReport
	var err error
	if check {
		res, err = c.client.CheckImageUpstream(bg(), c.rest)
	} else {
		res, err = c.client.GetImageUpstream(bg())
	}
	if err != nil {
		return reportError(stdout, stderr, c.jsonO, fmt.Errorf("image upstream: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, c.of, res, func() {
		_, _ = fmt.Fprintf(stdout, "%d of %d outside images are gone from their registry, %d of them without a kept copy.\n", res.Gone, res.Total, res.GoneWithoutCopy)
		if res.Total == 0 {
			return
		}
		tw := tabwriter.NewWriter(stdout, 0, 8, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "APP\tIMAGE\tSOURCE\tSTATE\tKEPT")
		for _, e := range res.Images {
			kept := "no"
			if e.KeptID != "" {
				kept = "yes"
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", e.App, e.Image, e.Source, e.State, kept)
		}
		_ = tw.Flush()
		if res.Skipped > 0 {
			_, _ = fmt.Fprintf(stdout, "%d were not asked again (checked recently or the registry limited requests).\n", res.Skipped)
		}
	})
}

func runImagesKeep(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var all, dry, yes bool
	var registry, namespace string
	c, code, ok := parseImagesCall(prog, "images keep", args, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.BoolVar(&all, "all", false, "keep the image of every app that runs an outside image")
		fs.StringVar(&registry, "registry", "", "saved registry login ID to copy into (default: the built-in registry)")
		fs.StringVar(&namespace, "namespace", "", "path in that registry to put copies under")
		fs.BoolVar(&dry, "dry-run", false, "show what would be copied and copy nothing")
		fs.BoolVar(&yes, "yes", false, "copy the images; without it only the plan is shown")
	})
	if !ok {
		return code
	}
	apps := c.rest
	if all == (len(apps) > 0) {
		return usageError(stderr, prog, "images keep takes app names or --all")
	}
	req := apiclient.ImageKeepRequest{Apps: apps, All: all, RegistryID: registry, Namespace: namespace, DryRun: true}
	res, err := c.client.KeepImages(bg(), req)
	if err == nil && yes && !dry {
		req.DryRun, req.PlanHash = false, res.PlanHash
		res, err = runImageKeepAndWait(c.client, req)
	}
	if err != nil {
		return reportError(stdout, stderr, c.jsonO, fmt.Errorf("keep images: %w", err))
	}
	exit := writeScheduledTaskResult(stdout, stderr, c.of, res, func() {
		printImageKeep(stdout, res)
		if res.DryRun && !dry {
			_, _ = fmt.Fprintln(stdout, "Run again with --yes to copy them.")
		}
	})
	if exit == exitOK && res.Failed > 0 {
		return exitCheckFailed
	}
	return exit
}

func runImageKeepAndWait(client *apiclient.Client, req apiclient.ImageKeepRequest) (apiclient.ImageKeepResponse, error) {
	res, err := client.KeepImages(bg(), req)
	for err == nil && res.State == "running" {
		time.Sleep(opWaitPollInterval)
		if res, err = client.GetImageKeepJob(bg()); err != nil {
			return res, fmt.Errorf("the copy was started but its progress could not be read, see \"images kept\": %w", err)
		}
	}
	return res, err
}

func printImageKeep(w io.Writer, res apiclient.ImageKeepResponse) {
	tw := tabwriter.NewWriter(w, 0, 8, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "APP\tIMAGE\tSIZE\tSTATUS\tNOTE")
	for _, it := range res.Items {
		size := "unknown"
		if it.SizeKnown {
			size = humanBytes(it.SizeBytes)
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", it.App, it.Image, size, it.Status, it.Reason)
	}
	_ = tw.Flush()
	if res.DryRun {
		_, _ = fmt.Fprintf(w, "Copies go to %s. Known size to copy: %s.\n", res.Registry, humanBytes(res.TotalBytes))
	} else {
		_, _ = fmt.Fprintf(w, "%d kept, %d failed.\n", res.Kept, res.Failed)
	}
	for _, warning := range res.Warnings {
		_, _ = fmt.Fprintln(w, warning)
	}
}

func runImagesKept(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) > 0 && args[0] == "rm" {
		return runImagesKeptRemove(prog, args[1:], stdout, stderr, lookupEnv)
	}
	c, code, ok := parseImagesCall(prog, "images kept", args, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	if len(c.rest) > 0 {
		return usageError(stderr, prog, "images kept takes no arguments, or rm <id>")
	}
	res, err := c.client.ListKeptImages(bg())
	if err != nil {
		return reportError(stdout, stderr, c.jsonO, fmt.Errorf("kept images: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, c.of, res, func() {
		if len(res.Images) == 0 {
			_, _ = fmt.Fprintln(stdout, "no kept images")
			return
		}
		tw := tabwriter.NewWriter(stdout, 0, 8, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "ID\tSOURCE\tCOPY\tSIZE\tAPPS")
		for _, k := range res.Images {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", k.ID, k.Source, k.CopyRef, humanBytes(k.SizeBytes), keptUsers(k))
		}
		_ = tw.Flush()
	})
}

func keptUsers(k apiclient.KeptImage) string {
	users := strings.Join(k.UsedBy, ",")
	if k.UsedByOthers {
		users = strings.TrimPrefix(users+",others", ",")
	}
	if users == "" {
		return "-"
	}
	return users
}

func runImagesKeptRemove(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var dry, yes bool
	c, code, ok := parseImagesCall(prog, "images kept rm", args, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.BoolVar(&dry, "dry-run", false, "show what would be removed and remove nothing")
		fs.BoolVar(&yes, "yes", false, "remove the copy; without it only the plan is shown")
	})
	if !ok {
		return code
	}
	if len(c.rest) != 1 {
		return usageError(stderr, prog, "images kept rm takes one kept image ID")
	}
	res, err := c.client.RemoveKeptImage(bg(), c.rest[0], true, "")
	if err == nil && yes && !dry {
		if res.Blocked {
			err = errors.New("an app runs this image or may roll back to it: " + keptUsers(res.Image))
		} else {
			res, err = c.client.RemoveKeptImage(bg(), c.rest[0], false, res.PlanHash)
		}
	}
	if err != nil {
		return reportError(stdout, stderr, c.jsonO, fmt.Errorf("remove kept image: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, c.of, res, func() {
		_, _ = fmt.Fprintf(stdout, "%s (copy of %s, %s), apps: %s\n", res.Image.CopyRef, res.Image.Source, humanBytes(res.Image.SizeBytes), keptUsers(res.Image))
		switch {
		case res.Removed && res.CopyRemains:
			_, _ = fmt.Fprintln(stdout, "Forgotten. The image stays in the registry, delete it there.")
		case res.Removed:
			_, _ = fmt.Fprintln(stdout, "Removed.")
		case res.Blocked:
			_, _ = fmt.Fprintln(stdout, "It cannot be removed while an app needs it.")
		case !dry:
			_, _ = fmt.Fprintln(stdout, "Run again with --yes to remove it.")
		}
	})
}
