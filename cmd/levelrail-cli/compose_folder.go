package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/sourceupload"
	"github.com/glincker/levelrail/kit/untrusted"
)

// composeFolderNames is the order the server tries when no file is named.
var composeFolderNames = []string{"compose.yaml", "compose.yml", "docker-compose.yaml", "docker-compose.yml"}

// maxNamedHeldBack keeps the skipped file note to one line; it is a message format, not a tunable.
const maxNamedHeldBack = 5

type composeFolder struct {
	dir, file, envFile string
	dryRun, yes        bool
	policy             composePolicyFlags
}

// composeFolderPlan is the --dry-run --json shape.
type composeFolderPlan struct {
	App         string   `json:"app"`
	DryRun      bool     `json:"dry_run"`
	ComposePath string   `json:"compose_path"`
	Bytes       int64    `json:"bytes"`
	Files       []string `json:"files"`
	HeldBack    []string `json:"held_back,omitempty"`
	// Preview is the server's check of the compose file.
	Preview *apiclient.ComposePreview `json:"preview,omitempty"`
}

// validate refuses flags a folder deploy cannot honor, so nothing is sent before the user knows.
func (f composeFolder) validate(profiles []string, node string) error {
	// ref: 6ad852d4b33e
	if f.dir == "" {
		return nil
	}
	if len(profiles) > 0 || node != "" {
		return newValidationError("--profile-name and --node do not work with --dir")
	}
	if st, err := os.Stat(f.dir); err != nil || !st.IsDir() {
		return newValidationError("--dir %q is not a directory", f.dir)
	}
	if f.file == "-" || filepath.IsAbs(f.file) {
		return newValidationError("with --dir, -f is a path inside that folder")
	}
	return nil
}

// plan lists the files to send. Env and key files are left out with no way to
// force them in, and so is the --env-file, whatever it is called.
func (f composeFolder) plan(ctx context.Context, maxBytes int64) (plan sourceupload.Plan, composePath string, heldBack []string, err error) {
	plan, err = sourceupload.Scan(ctx, f.dir, sourceupload.Options{MaxBytes: maxBytes})
	if err != nil {
		return plan, "", nil, uploadScanError(err, maxBytes)
	}
	heldBack = plan.SecretSkipped
	before := len(plan.Files)
	(&deployEnv{file: f.envFile}).dropEnvFile(&plan, nil)
	if len(plan.Files) < before {
		heldBack = append(heldBack, filepath.Base(f.envFile))
	}
	plan.Files = slices.DeleteFunc(plan.Files, func(e sourceupload.File) bool {
		if !sourceupload.LooksSecret(e.Path) {
			return false
		}
		plan.Total -= e.Size
		heldBack = append(heldBack, e.Path)
		return true
	})
	names := composeFolderNames
	if f.file != "" {
		names = []string{path.Clean(filepath.ToSlash(f.file))}
	}
	for _, n := range names {
		if slices.ContainsFunc(plan.Files, func(e sourceupload.File) bool { return e.Path == n }) {
			return plan, n, heldBack, nil
		}
	}
	return plan, "", nil, newValidationError("no compose file to send in %s, looked for %s; name another one with -f", f.dir, strings.Join(names, ", "))
}

// run packs and deploys the folder. done is true when there is nothing left to report but code.
func (f composeFolder) run(prog string, cmd composeCmd, wf *stackWaitFlags, variables map[string]string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) (res apiclient.ComposeStackDeploy, code int, done bool) {
	fail := func(err error) (apiclient.ComposeStackDeploy, int, bool) {
		return apiclient.ComposeStackDeploy{}, reportError(stdout, stderr, cmd.json, err), true
	}
	ctx, app := f.policy.context(context.Background()), cmd.args[0]
	maxBytes, err := uploadMaxBytes(lookupEnv)
	if err != nil {
		return fail(err)
	}
	plan, composePath, heldBack, err := f.plan(ctx, maxBytes)
	if err != nil {
		return fail(err)
	}
	if !cmd.json {
		_, _ = fmt.Fprintf(stderr, "compose deploy: %s as app %q (%s)\n  %d files, %s to upload; env and key files are never sent\n", plan.Root, app, composePath, len(plan.Files), humanBytes(plan.Total))
		if n := len(heldBack); n > 0 {
			more := ""
			if n > maxNamedHeldBack {
				more = fmt.Sprintf(", and %d more", n-maxNamedHeldBack)
			}
			_, _ = fmt.Fprintf(stderr, "  held back: %s%s; pass values with --env-file\n", strings.Join(heldBack[:min(n, maxNamedHeldBack)], ", "), more)
		}
	}
	if f.dryRun {
		out := composeFolderPlan{App: app, DryRun: true, ComposePath: composePath, Bytes: plan.Total, HeldBack: heldBack}
		for _, e := range plan.Files {
			out.Files = append(out.Files, e.Path)
		}
		data, err := os.ReadFile(filepath.Join(plan.Root, filepath.FromSlash(composePath))) //nolint:gosec // a file the scan listed inside --dir
		if err != nil {
			return fail(fmt.Errorf("read %s: %w", composePath, err))
		}
		preview, err := cmd.client.PreviewCompose(context.Background(), data, nil, app, nil)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "  no preview from the server: %v\n", err)
		} else {
			out.Preview = &preview
		}
		code = renderCompose(stdout, stderr, cmd, out, func() {
			for _, p := range out.Files {
				_, _ = fmt.Fprintln(stdout, p)
			}
			for _, e := range preview.Errors {
				_, _ = fmt.Fprintf(stdout, "error: %s\n", e)
			}
			printComposeVerdict(stdout, preview)
		})
		if code == exitOK && out.Preview != nil && (!preview.Valid || preview.Verdict == "blocked") {
			code = exitValidation
		}
		return res, code, true
	}
	if !cmd.json && !f.yes && !ciMode && isTerminal(stdinSource) && !confirmUp(stdinSource, stderr) {
		_, _ = fmt.Fprintln(stderr, "cancelled, nothing uploaded")
		return res, exitUsage, true
	}
	if err := wf.snapshot(cmd.client, app); err != nil {
		return fail(err)
	}
	archive, size, hash, cleanup, err := packComposeFolder(ctx, plan)
	if err != nil {
		return fail(err)
	}
	defer cleanup()
	if size > maxBytes {
		return fail(newValidationError("the compressed folder is %s, over the %s upload limit; raise %s or trim the folder", humanBytes(size), humanBytes(maxBytes), envUploadMaxBytes))
	}
	send := apiclient.ComposeFolderDeploy{ComposePath: composePath, Variables: variables, Archive: archive, Size: size, Hash: hash}
	if !cmd.json {
		var lastStep int64
		send.Progress = func(sent int64) {
			if step := sent * 4 / size; step > lastStep {
				lastStep = step
				_, _ = fmt.Fprintf(stderr, "  uploading %d%% (%s of %s)\n", step*25, humanBytes(sent), humanBytes(size))
			}
		}
		send.Log = func(line string) { _, _ = fmt.Fprintln(stderr, untrusted.Clean(line)) }
	}
	res, err = cmd.client.DeployComposeFolder(ctx, app, send)
	if err != nil && canAskEnv(stdinSource, f.yes, cmd.json) {
		if found := f.offerDotEnv(app, err, stdinSource, stderr); found != nil {
			if _, serr := archive.Seek(0, io.SeekStart); serr != nil {
				return fail(fmt.Errorf("rewind the upload: %w", serr))
			}
			send.Variables = found
			res, err = cmd.client.DeployComposeFolder(ctx, app, send)
		}
	}
	if err != nil {
		printMissingVariables(stderr, fmt.Sprintf("%s compose deploy %s --dir %s", prog, app, f.dir), err)
		return fail(fmt.Errorf("deploy compose folder as %q: %w", app, err))
	}
	return res, exitOK, false
}

// offerDotEnv offers the folder's own values for the variables a refused deploy named.
// It returns nil when there is nothing to send again; values are never printed.
func (f composeFolder) offerDotEnv(app string, err error, stdin io.Reader, stderr io.Writer) map[string]string {
	var apiErr *apiclient.APIError
	if !errors.As(err, &apiErr) || len(apiErr.MissingVariables) == 0 {
		return nil
	}
	missing := make([]neededEnv, 0, len(apiErr.MissingVariables))
	for _, v := range apiErr.MissingVariables {
		missing = append(missing, neededEnv{Key: v.Name})
	}
	// With --env-file the operator already chose where values come from, so nothing is found.
	d := &deployEnv{file: f.envFile, target: deployEnvTarget{dir: f.dir}}
	path, values, found, _ := d.fromDotEnv(missing)
	if len(found) == 0 {
		return nil
	}
	names := make([]string, len(found))
	out := make(map[string]string, len(found))
	for i, n := range found {
		names[i], out[n.Key] = n.Key, values[n.Key]
	}
	if !confirmDotEnv(path, app, names, bufio.NewReader(stdin), stderr) {
		return nil
	}
	return out
}

// packComposeFolder writes the plan to a private temp file, rewound and hashed.
func packComposeFolder(ctx context.Context, plan sourceupload.Plan) (f *os.File, size int64, hash string, cleanup func(), err error) {
	f, err = os.CreateTemp("", "compose-*.tar.gz")
	if err != nil {
		return nil, 0, "", nil, fmt.Errorf("create temp archive: %w", err)
	}
	cleanup = func() {
		_ = f.Close()
		_ = os.Remove(f.Name())
	}
	h := sha256.New()
	if err = plan.WriteArchive(ctx, io.MultiWriter(f, h)); err == nil {
		if size, err = f.Seek(0, io.SeekCurrent); err == nil {
			_, err = f.Seek(0, io.SeekStart)
		}
	}
	if err != nil {
		cleanup()
		return nil, 0, "", nil, fmt.Errorf("pack folder: %w", err)
	}
	return f, size, hex.EncodeToString(h.Sum(nil)), cleanup, nil
}
