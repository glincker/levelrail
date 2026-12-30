package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/sourcemap"
)

func sourceMapsUsage(prog string) string {
	// ref: d04576e5bef4
	return fmt.Sprintf(`Usage:
  %[1]s apps errors sourcemaps upload <app> <dir-or-file> --release R [flags]
  %[1]s apps errors sourcemaps list <app> [--release R] [flags]
  %[1]s apps errors sourcemaps delete <app> --release R [flags]

Upload takes one .map file, or every .js map under a directory. R must equal the
release your Sentry SDK sends. sourcesContent is removed before upload.

Flags:
  --release string   release name
%[2]s`, prog, commonFlagsHelp)
}

func runErrorsSourceMaps(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		_, _ = fmt.Fprint(stdout, sourceMapsUsage(prog))
		if len(args) == 0 {
			return exitUsage
		}
		return exitOK
	}
	verb := args[0]
	if verb != "upload" && verb != "list" && verb != "delete" {
		_, _ = fmt.Fprintf(stderr, "%s: unknown apps errors sourcemaps subcommand %q\n\n%s", prog, verb, sourceMapsUsage(prog))
		return exitUsage
	}
	label := "apps errors sourcemaps " + verb
	var release string
	c, code, ok := parseCLICall(prog, label, sourceMapsUsage(prog), args[1:], stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&release, "release", "", "release name")
	})
	if !ok {
		return code
	}
	want := 1
	if verb == "upload" {
		want = 2
	}
	if c.fs.NArg() != want {
		_, _ = fmt.Fprintf(stderr, "%s: wrong number of arguments for %s\n\n%s", prog, label, sourceMapsUsage(prog))
		return exitUsage
	}
	app := c.fs.Arg(0)
	if release == "" && verb != "list" {
		return c.invalid("%s needs --release", label)
	}
	ctx := context.Background()
	switch verb {
	case "upload":
		return uploadSourceMaps(ctx, c, app, c.fs.Arg(1), release)
	case "delete":
		res, err := c.client.DeleteSourceMaps(ctx, app, release)
		if err != nil {
			return c.fail(fmt.Errorf("delete source maps of %q: %w", app, err))
		}
		return c.render(res, func() {
			_, _ = fmt.Fprintf(c.stdout, "deleted %d source maps of release %s\n", res.Deleted, res.Release)
		})
	}
	maps, err := c.client.ListSourceMaps(ctx, app, release)
	if err != nil {
		return c.fail(fmt.Errorf("list source maps of %q: %w", app, err))
	}
	return c.render(maps, func() {
		if len(maps) == 0 {
			_, _ = fmt.Fprintln(c.stdout, "no source maps uploaded")
			return
		}
		tw := tabwriter.NewWriter(termWriter(c.stdout), 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "RELEASE\tFILE\tBYTES\tUPLOADED")
		for _, m := range maps {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%d\t%s\n", m.Release, m.File, m.SizeBytes, time.Unix(0, m.UploadedNs).UTC().Format(time.RFC3339))
		}
		_ = tw.Flush()
	})
}

// sourceMapPaths returns the one file given, or every script map under a directory.
func sourceMapPaths(path string) ([]string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return []string{path}, nil
	}
	var out []string
	err = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// A symlink could point outside the directory being uploaded.
		if name := d.Name(); !d.IsDir() && d.Type()&fs.ModeSymlink == 0 && strings.HasSuffix(name, ".map") && !strings.HasSuffix(name, ".css.map") {
			out = append(out, p)
		}
		return nil
	})
	if err == nil && len(out) == 0 {
		err = fmt.Errorf("no .map files under %s", path)
	}
	return out, err
}

// minifiedName is the script a map belongs to: its name without .map, else the map's own "file".
func minifiedName(path string, data []byte) string {
	name := strings.TrimSuffix(filepath.Base(path), ".map")
	if filepath.Ext(name) != "" {
		return name
	}
	var doc struct {
		File string `json:"file"`
	}
	if json.Unmarshal(data, &doc) == nil && sourcemap.Basename(doc.File) != "" {
		return sourcemap.Basename(doc.File)
	}
	return name
}

// readSourceMap loads a map and drops its source contents before it leaves this machine.
func readSourceMap(path string) (file string, data []byte, err error) {
	raw, err := os.ReadFile(path) //nolint:gosec // the operator names the files to upload
	if err != nil {
		return "", nil, err
	}
	data, err = sourcemap.Strip(raw)
	if err != nil {
		return "", nil, fmt.Errorf("%s: %w", path, err)
	}
	return minifiedName(path, data), data, nil
}

func uploadSourceMaps(ctx context.Context, c cliCall, app, path, release string) int {
	paths, err := sourceMapPaths(path)
	if err != nil {
		return c.invalid("%s", err)
	}
	// Maps are matched by file name alone, so check names before anything is sent.
	byName := map[string]string{}
	var names []string
	for _, p := range paths {
		file, _, err := readSourceMap(p)
		if err != nil {
			return c.invalid("%s", err)
		}
		if other, dup := byName[file]; dup {
			return c.invalid("%s and %s are both maps for %s; upload one of them", other, p, file)
		}
		byName[file] = p
		names = append(names, file)
	}
	slices.Sort(names)
	uploaded := make([]apiclient.SourceMapUpload, 0, len(names))
	for _, name := range names {
		_, data, err := readSourceMap(byName[name])
		if err != nil {
			return c.invalid("%s", err)
		}
		res, err := c.client.UploadSourceMap(ctx, app, release, name, data)
		if err != nil {
			return c.fail(fmt.Errorf("upload source map for %s (%d of %d uploaded): %w", name, len(uploaded), len(names), err))
		}
		uploaded = append(uploaded, res)
	}
	return c.render(uploaded, func() {
		for _, u := range uploaded {
			_, _ = fmt.Fprintf(c.stdout, "uploaded %s (%d bytes) for release %s\n", u.File, u.SizeBytes, u.Release)
			if len(u.PrunedReleases) > 0 {
				_, _ = fmt.Fprintf(c.stdout, "removed the oldest releases: %s\n", strings.Join(u.PrunedReleases, ", "))
			}
		}
	})
}
