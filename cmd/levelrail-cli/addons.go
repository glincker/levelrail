package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/addons"
	"github.com/glincker/levelrail/internal/apiclient"
)

func addonsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s addons list [flags]                       list installed add-ons
  %[1]s addons index [flags]                      show the signed index, what is available and what is installed
  %[1]s addons refresh [flags]                    refetch and re-verify the index, then apply revocations
  %[1]s addons install ID[@VERSION] [flags]       install a pack listed in the index (VERSION is needed when several are listed)
  %[1]s addons install --file PACK.json [flags]   install a signed pack file (offline, verified like an online install; --allow-downgrade permits an older version)
  %[1]s addons remove ID [flags]                  delete an installed add-on
  %[1]s addons rollback ID [flags]                switch back to the previous kept version
  %[1]s addons validate DIR|FILE.pack.json [--json]
                                                  check a manifest and its files offline, no server needed
  %[1]s addons pack sign|verify ...               sign a pack file with a key file, or verify one against a trusted root

Add-ons are off by default: turn them on with the addons.enabled setting. Managing them needs a root token.
`, prog)
}

func runAddons(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, addonsUsage(prog))
		return exitUsage
	}
	rest := args[1:]
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, addonsUsage(prog))
		return exitOK
	case "list":
		return runAddonsList(prog, rest, stdout, stderr, lookupEnv)
	case "index":
		return runAddonsIndex(prog, rest, stdout, stderr, lookupEnv)
	case "refresh":
		return runAddonsRefresh(prog, rest, stdout, stderr, lookupEnv)
	case "install":
		return runAddonsInstall(prog, rest, stdout, stderr, lookupEnv)
	case "remove":
		return runAddonsRemove(prog, rest, stdout, stderr, lookupEnv)
	case "rollback":
		return runAddonsRollback(prog, rest, stdout, stderr, lookupEnv)
	case "validate":
		return runAddonsValidate(prog, rest, stdout, stderr, lookupEnv)
	case "pack":
		return runAddonsPack(prog, rest, stdout, stderr)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown addons subcommand %q\n\n%s", prog, args[0], addonsUsage(prog))
		return exitUsage
	}
}

type addonsRun struct {
	fsArgs  []string
	client  *apiclient.Client
	jsonOut bool
	of      outputFlags
}

func newAddonsRun(prog, label string, args []string, stderr io.Writer, lookupEnv func(string) (string, bool), needClient bool) (*addonsRun, int, bool) {
	fs, tokenP, apiP, profP, jsonP, outP, qP := apiFlagSet(prog, "addons "+label, "print the result as JSON", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, addonsUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiP, profP, jsonP, outP, qP}, prog, stderr)
	if !ok {
		return nil, exitCode, false
	}
	r := &addonsRun{fsArgs: fs.Args(), jsonOut: jsonOut, of: of}
	if needClient {
		r.client = apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	}
	return r, exitOK, true
}

// addonsFail adds a hint when the server answers 404 "not found", which is how it reports add-ons being off.
func addonsFail(stdout, stderr io.Writer, jsonOut bool, what string, err error) int {
	var apiErr *apiclient.APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode == 404 && apiErr.Message == "not found" {
		err = fmt.Errorf("%s: add-ons are disabled on this server (turn on the addons.enabled setting): %w", what, err)
		return reportError(stdout, stderr, jsonOut, err)
	}
	return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", what, err))
}

func runAddonsList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	r, code, ok := newAddonsRun(prog, "list", args, stderr, lookupEnv, true)
	if !ok {
		return code
	}
	list, err := r.client.ListAddons(context.Background())
	if err != nil {
		return addonsFail(stdout, stderr, r.jsonOut, "list add-ons", err)
	}
	if list == nil {
		list = []apiclient.InstalledAddon{}
	}
	return writeScheduledTaskResult(stdout, stderr, r.of, list, func() {
		if len(list) == 0 {
			_, _ = fmt.Fprintf(stdout, "no add-ons installed\nsee what is available: %[1]s addons index\nthen install one: %[1]s addons install ID\n", prog)
			return
		}
		tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "ID\tKIND\tVERSION\tPREVIOUS")
		for _, a := range list {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", a.ID, a.Kind, a.Version, joinOrNone(a.Previous))
		}
		_ = tw.Flush()
	})
}

func runAddonsIndex(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	r, code, ok := newAddonsRun(prog, "index", args, stderr, lookupEnv, true)
	if !ok {
		return code
	}
	idx, err := r.client.AddonsIndex(context.Background())
	if err != nil {
		return addonsFail(stdout, stderr, r.jsonOut, "read add-on index", err)
	}
	return writeScheduledTaskResult(stdout, stderr, r.of, idx, func() {
		if !idx.Loaded {
			msg := "no index loaded yet (run: " + prog + " addons refresh)"
			if idx.Error != "" {
				msg = "index not usable: " + idx.Error
			}
			_, _ = fmt.Fprintln(stdout, msg)
			return
		}
		_, _ = fmt.Fprintf(stdout, "index sequence %d, generated %s\n", idx.Sequence, idx.GeneratedAt)
		tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "ID\tKIND\tVERSION\tPUBLISHER\tSTATE")
		for _, a := range idx.Addons {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", a.ID, a.Kind, a.Version, a.Publisher, addonState(a))
		}
		_ = tw.Flush()
	})
}

func addonState(a apiclient.AvailableAddon) string {
	switch {
	case a.Revoked:
		return "revoked"
	case a.Installed:
		return "installed"
	case a.InstalledVersion != "":
		return "installed " + a.InstalledVersion
	default:
		return "available"
	}
}

func runAddonsRefresh(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	r, code, ok := newAddonsRun(prog, "refresh", args, stderr, lookupEnv, true)
	if !ok {
		return code
	}
	res, err := r.client.RefreshAddons(context.Background())
	if err != nil {
		return addonsFail(stdout, stderr, r.jsonOut, "refresh add-on index", err)
	}
	return writeScheduledTaskResult(stdout, stderr, r.of, res, func() {
		_, _ = fmt.Fprintf(stdout, "index sequence %d: %d add-ons listed, %d changed by revocation\n", res.Sequence, res.Addons, res.Swept)
	})
}

// splitAddonRef splits ID[@VERSION].
func splitAddonRef(ref string) (id, version string) {
	id, version, _ = strings.Cut(ref, "@")
	return id, version
}

// takeFileFlag removes --file PATH or --file=PATH from args so the shared flag parser never sees it.
func takeFileFlag(args []string) (path string, rest []string, set, allowDowngrade bool) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--file" || a == "-file":
			set = true
			if i+1 < len(args) {
				path = args[i+1]
				i++
			}
		case a == "--allow-downgrade":
			allowDowngrade = true
		case strings.HasPrefix(a, "--file="):
			set, path = true, strings.TrimPrefix(a, "--file=")
		default:
			rest = append(rest, a)
		}
	}
	return path, rest, set, allowDowngrade
}

func runAddonsInstallFile(prog, path string, allowDowngrade bool, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	r, code, ok := newAddonsRun(prog, "install", args, stderr, lookupEnv, true)
	if !ok {
		return code
	}
	if path == "" || len(r.fsArgs) != 0 {
		_, _ = fmt.Fprintf(stderr, "%s: addons install --file takes one pack file and no ID\n\n%s", prog, addonsUsage(prog))
		return exitUsage
	}
	data, err := os.ReadFile(path) //nolint:gosec // the operator names the file
	if err != nil {
		return reportError(stdout, stderr, r.jsonOut, newValidationError("cannot read %s: %v", path, err))
	}
	in, err := r.client.InstallAddonFile(context.Background(), data, allowDowngrade)
	if err != nil {
		return addonsFail(stdout, stderr, r.jsonOut, "install add-on from file", err)
	}
	return writeScheduledTaskResult(stdout, stderr, r.of, in, func() {
		_, _ = fmt.Fprintf(stdout, "installed %s %s (%s) from file\n", in.ID, in.Version, in.Kind)
	})
}

func runAddonsInstall(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if path, rest, set, allowDowngrade := takeFileFlag(args); set {
		return runAddonsInstallFile(prog, path, allowDowngrade, rest, stdout, stderr, lookupEnv)
	}
	r, code, ok := newAddonsRun(prog, "install", args, stderr, lookupEnv, true)
	if !ok {
		return code
	}
	if len(r.fsArgs) != 1 {
		_, _ = fmt.Fprintf(stderr, "%s: addons install requires exactly one ID[@VERSION]\n\n%s", prog, addonsUsage(prog))
		return exitUsage
	}
	id, version := splitAddonRef(r.fsArgs[0])
	if id == "" {
		_, _ = fmt.Fprintf(stderr, "%s: addons install requires an add-on id\n", prog)
		return exitUsage
	}
	ctx := context.Background()
	if version == "" {
		idx, err := r.client.AddonsIndex(ctx)
		if err != nil {
			return addonsFail(stdout, stderr, r.jsonOut, "read add-on index", err)
		}
		var found []string
		for _, a := range idx.Addons {
			if a.ID == id && !a.Revoked {
				found = append(found, a.Version)
			}
		}
		switch len(found) {
		case 0:
			return reportError(stdout, stderr, r.jsonOut, newValidationError("add-on %q is not listed in the index (try: %s addons refresh)", id, prog))
		case 1:
			version = found[0]
		default:
			return reportError(stdout, stderr, r.jsonOut, newValidationError("add-on %q has several versions (%s), pick one with %s@VERSION", id, strings.Join(found, ", "), id))
		}
	}
	in, err := r.client.InstallAddon(ctx, id, version)
	if err != nil {
		return addonsFail(stdout, stderr, r.jsonOut, "install add-on", err)
	}
	return writeScheduledTaskResult(stdout, stderr, r.of, in, func() {
		_, _ = fmt.Fprintf(stdout, "installed %s %s (%s)\n", in.ID, in.Version, in.Kind)
	})
}

func runAddonsRemove(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	r, code, ok := newAddonsRun(prog, "remove", args, stderr, lookupEnv, true)
	if !ok {
		return code
	}
	if len(r.fsArgs) != 1 {
		_, _ = fmt.Fprintf(stderr, "%s: addons remove requires exactly one add-on id\n\n%s", prog, addonsUsage(prog))
		return exitUsage
	}
	id := r.fsArgs[0]
	if err := r.client.RemoveAddon(context.Background(), id); err != nil {
		return addonsFail(stdout, stderr, r.jsonOut, "remove add-on", err)
	}
	return writeScheduledTaskResult(stdout, stderr, r.of, map[string]any{"id": id, "removed": true}, func() {
		_, _ = fmt.Fprintf(stdout, "removed %s\n", id)
	})
}

func runAddonsRollback(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	r, code, ok := newAddonsRun(prog, "rollback", args, stderr, lookupEnv, true)
	if !ok {
		return code
	}
	if len(r.fsArgs) != 1 {
		_, _ = fmt.Fprintf(stderr, "%s: addons rollback requires exactly one add-on id\n\n%s", prog, addonsUsage(prog))
		return exitUsage
	}
	in, err := r.client.RollbackAddon(context.Background(), r.fsArgs[0])
	if err != nil {
		return addonsFail(stdout, stderr, r.jsonOut, "roll back add-on", err)
	}
	return writeScheduledTaskResult(stdout, stderr, r.of, in, func() {
		_, _ = fmt.Fprintf(stdout, "%s is now at %s\n", in.ID, in.Version)
	})
}

type addonValidation struct {
	OK      bool   `json:"ok"`
	Source  string `json:"source"`
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Version string `json:"version"`
	Files   int    `json:"files"`
}

func runAddonsValidate(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	r, code, ok := newAddonsRun(prog, "validate", args, stderr, lookupEnv, false)
	if !ok {
		return code
	}
	if len(r.fsArgs) != 1 {
		_, _ = fmt.Fprintf(stderr, "%s: addons validate requires exactly one directory or .pack.json file\n\n%s", prog, addonsUsage(prog))
		return exitUsage
	}
	res, err := validateAddonPath(r.fsArgs[0])
	if err != nil {
		return reportError(stdout, stderr, r.jsonOut, newValidationError("%s: %v", r.fsArgs[0], err))
	}
	return writeScheduledTaskResult(stdout, stderr, r.of, res, func() {
		_, _ = fmt.Fprintf(stdout, "ok: %s %s (%s), %d files verified\n", res.ID, res.Version, res.Kind, res.Files)
	})
}

// validateAddonPath checks the manifest and every declared file against the same rules the store applies, without signatures.
func validateAddonPath(path string) (addonValidation, error) {
	info, err := os.Stat(path)
	if err != nil {
		return addonValidation{}, err
	}
	var pkg addons.Package
	if info.IsDir() {
		pkg, err = readAddonDir(path)
	} else {
		var data []byte
		data, err = os.ReadFile(path) //nolint:gosec // operator-chosen path
		if err == nil {
			pkg, err = addons.DecodePack(data)
		}
	}
	if err != nil {
		return addonValidation{}, err
	}
	lim := addons.DefaultLimits()
	m, err := addons.ParseManifest(pkg.ManifestRaw, lim)
	if err != nil {
		return addonValidation{}, err
	}
	for _, f := range m.Files {
		data, ok := pkg.Files[f.Path]
		if !ok {
			return addonValidation{}, fmt.Errorf("declared file %q is missing", f.Path)
		}
		if err := m.VerifyFile(f, data); err != nil {
			return addonValidation{}, err
		}
	}
	if len(pkg.Files) != len(m.Files) {
		return addonValidation{}, fmt.Errorf("the pack carries %d files but the manifest declares %d", len(pkg.Files), len(m.Files))
	}
	return addonValidation{OK: true, Source: path, ID: m.ID, Kind: m.Kind, Version: m.Version, Files: len(m.Files)}, nil
}

// readAddonDir loads addon.yaml and the files it declares from a directory.
func readAddonDir(dir string) (addons.Package, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "addon.yaml")) //nolint:gosec // operator-chosen path
	if err != nil {
		return addons.Package{}, err
	}
	m, err := addons.ParseManifest(raw, addons.DefaultLimits())
	if err != nil {
		return addons.Package{}, err
	}
	pkg := addons.Package{ManifestRaw: raw, Files: map[string][]byte{}}
	for _, f := range m.Files {
		// The manifest check already refused absolute and parent paths.
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(f.Path))) //nolint:gosec // path validated by ParseManifest
		if err != nil {
			return addons.Package{}, fmt.Errorf("declared file %q: %w", f.Path, err)
		}
		pkg.Files[f.Path] = data
	}
	return pkg, nil
}
