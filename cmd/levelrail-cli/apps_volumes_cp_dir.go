package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	// Bounds on what a server listing may make this client walk.
	cpDirMaxDepth   = 64
	cpDirMaxEntries = 100000
	cpDirTempPrefix = ".lr-cp-"
	cpDirRetries    = 5
)

type cpDirFile struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

type cpDirIssue struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// cpDirResult is the one document a recursive copy prints.
type cpDirResult struct {
	Direction string       `json:"direction"`
	App       string       `json:"app"`
	Volume    string       `json:"volume"`
	DryRun    bool         `json:"dry_run,omitempty"`
	New       []cpDirFile  `json:"new"`
	Changed   []cpDirFile  `json:"changed"`
	SameSize  []cpDirFile  `json:"same_size"`
	Skipped   []cpDirIssue `json:"skipped"`
	Copied    []string     `json:"copied"`
	Failed    []cpDirIssue `json:"failed"`
	NotCopied []string     `json:"not_copied"`
	Bytes     int64        `json:"bytes"`
}

type cpDirItem struct {
	rel     string
	size    int64
	replace bool
}

type cpDirJob struct {
	client       *apiclient.Client
	app, volume  string
	local        string
	remote       string
	skipSameSize bool
	res          cpDirResult
	items        []cpDirItem
	entries      int
}

type cpDirOptions struct {
	app, volume, src, dst string
	yes, skipSameSize     bool
}

func runAppsVolumesCpDir(client *apiclient.Client, o cpDirOptions, jsonOut bool, of outputFlags, stdin io.Reader, stdout, stderr io.Writer) int {
	// ref: a57070d27ff3
	srcRemote, dstRemote := strings.HasPrefix(o.src, ":"), strings.HasPrefix(o.dst, ":")
	if srcRemote == dstRemote || o.src == "-" || o.dst == "-" {
		return reportError(stdout, stderr, jsonOut, newValidationError("cp -r needs one local folder and one remote path starting with ':'"))
	}
	job := &cpDirJob{client: client, app: o.app, volume: o.volume, local: o.src, skipSameSize: o.skipSameSize}
	job.res = cpDirResult{Direction: "upload", App: o.app, Volume: o.volume, New: []cpDirFile{}, Changed: []cpDirFile{}, SameSize: []cpDirFile{}, Skipped: []cpDirIssue{}, Copied: []string{}, Failed: []cpDirIssue{}, NotCopied: []string{}}
	remote := o.dst
	if srcRemote {
		job.res.Direction, job.local, remote = "download", o.dst, o.src
	}
	var err error
	if job.remote, err = cleanCpRemote(strings.TrimPrefix(remote, ":")); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	ctx := context.Background()
	if srcRemote {
		err = job.planDownload(ctx)
	} else {
		err = job.planUpload(ctx)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("plan the copy, nothing was copied: %w", err))
	}
	job.printPlan(stderr)

	if dryRunRequested {
		job.res.DryRun = true
		return job.finish(stdout, stderr, of, nil)
	}
	if len(job.items) > 0 {
		replaced := 0
		for _, it := range job.items {
			if it.replace {
				replaced++
			}
		}
		question := fmt.Sprintf("Copy %d new files and replace %d existing files", len(job.items)-replaced, replaced)
		if err := confirmAction(stdin, stderr, question, o.yes, "--yes"); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
	}
	if srcRemote {
		err = job.download(ctx)
	} else {
		err = job.upload(ctx)
	}
	return job.finish(stdout, stderr, of, err)
}

// finish prints the outcome once, and picks the exit code from the first failure.
func (j *cpDirJob) finish(stdout, stderr io.Writer, of outputFlags, firstErr error) int {
	code := writeScheduledTaskResult(stdout, stderr, of, j.res, func() {
		if j.res.DryRun {
			return
		}
		_, _ = fmt.Fprintf(stdout, "copied %d files (%d bytes)\n", len(j.res.Copied), j.res.Bytes)
	})
	if len(j.res.Failed) == 0 && len(j.res.NotCopied) == 0 {
		return code
	}
	_, _ = fmt.Fprintf(stderr, "incomplete copy: %d copied, %d failed, %d not attempted\n", len(j.res.Copied), len(j.res.Failed), len(j.res.NotCopied))
	for _, p := range j.res.Copied {
		_, _ = fmt.Fprintf(stderr, "  copied      %s\n", sanitizeServerText(p))
	}
	for _, f := range j.res.Failed {
		_, _ = fmt.Fprintf(stderr, "  failed      %s: %s\n", f.Path, f.Reason)
	}
	for _, p := range j.res.NotCopied {
		_, _ = fmt.Fprintf(stderr, "  not copied  %s\n", sanitizeServerText(p))
	}
	_, _ = fmt.Fprintln(stderr, "it is safe to run the same command again")
	if firstErr != nil {
		return exitCodeForError(firstErr)
	}
	return exitValidation
}

func (j *cpDirJob) printPlan(w io.Writer) {
	_, _ = fmt.Fprintf(w, "%s of %s/%s :%s\n", j.res.Direction, j.app, j.volume, j.remote)
	var total int64
	for _, it := range j.items {
		total += it.size
	}
	for _, group := range []struct {
		label string
		files []cpDirFile
	}{{"new", j.res.New}, {"changed", j.res.Changed}, {"same size", j.res.SameSize}} {
		for _, f := range group.files {
			_, _ = fmt.Fprintf(w, "  %-9s %10d  %s\n", group.label, f.Size, sanitizeServerText(f.Path))
		}
	}
	for _, s := range j.res.Skipped {
		_, _ = fmt.Fprintf(w, "  skipped   %s: %s\n", s.Path, s.Reason)
	}
	for _, f := range j.res.Failed {
		_, _ = fmt.Fprintf(w, "  refused   %s: %s\n", f.Path, f.Reason)
	}
	_, _ = fmt.Fprintf(w, "%d new, %d changed, %d same size, %d skipped, %d refused. %d files to copy, %d bytes.\n",
		len(j.res.New), len(j.res.Changed), len(j.res.SameSize), len(j.res.Skipped), len(j.res.Failed), len(j.items), total)
	if j.res.Direction == "upload" {
		_, _ = fmt.Fprintln(w, "The app keeps running and sees files arrive one by one. New files are not executable. Nothing is deleted.")
	}
}

func (j *cpDirJob) skip(p, reason string) {
	j.res.Skipped = append(j.res.Skipped, cpDirIssue{Path: sanitizeServerText(p), Reason: reason})
}

func (j *cpDirJob) refuse(p, reason string) {
	j.res.Failed = append(j.res.Failed, cpDirIssue{Path: sanitizeServerText(p), Reason: sanitizeServerText(reason)})
}

// classify files an entry into the plan; other is nil when the far side has no such file.
func (j *cpDirJob) classify(rel string, size int64, other *int64) {
	f := cpDirFile{Path: rel, Size: size}
	switch {
	case other == nil:
		j.res.New = append(j.res.New, f)
	case *other != size:
		j.res.Changed = append(j.res.Changed, f)
	default:
		j.res.SameSize = append(j.res.SameSize, f)
		if j.skipSameSize {
			return
		}
	}
	j.items = append(j.items, cpDirItem{rel: rel, size: size, replace: other != nil})
}

// validCpName accepts one path segment that cannot move outside its folder.
func validCpName(name string) bool {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		return false
	}
	return strings.IndexFunc(name, unicode.IsControl) < 0 && filepath.IsLocal(name)
}

func cleanCpRemote(p string) (string, error) {
	p = strings.Trim(p, "/")
	if p == "" || p == "." {
		return "", nil
	}
	for _, part := range strings.Split(p, "/") {
		if !validCpName(part) {
			return "", newValidationError("remote path %q is not allowed: no '..', backslashes or control characters", sanitizeServerText(p))
		}
	}
	return p, nil
}

// retryLimited repeats a call the server rate limited, waiting as long as it asked.
func retryLimited(call func() error) error {
	for attempt := 0; ; attempt++ {
		err := call()
		var apiErr *apiError
		if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusTooManyRequests || attempt >= cpDirRetries {
			return err
		}
		time.Sleep(min(max(apiErr.RetryAfter, time.Second), time.Minute))
	}
}

// list returns one complete remote folder; a cut listing would make the plan wrong.
func (j *cpDirJob) list(ctx context.Context, dir string) (map[string]apiclient.VolumeFileEntry, []string, error) {
	var res apiclient.VolumeFileListing
	err := retryLimited(func() (err error) {
		res, err = j.client.ListVolumeFiles(ctx, j.app, j.volume, dir, 0)
		return err
	})
	if err != nil {
		return nil, nil, fmt.Errorf("list :%s: %w", dir, err)
	}
	if res.Truncated {
		return nil, nil, newValidationError("the listing of :%s was cut off, so the plan would be incomplete (raise the volume file list limit or copy a smaller folder)", sanitizeServerText(dir))
	}
	if j.entries += len(res.Entries); j.entries > cpDirMaxEntries {
		return nil, nil, newValidationError("the folder holds more than %d entries, copy a smaller folder", cpDirMaxEntries)
	}
	byName := make(map[string]apiclient.VolumeFileEntry, len(res.Entries))
	order := make([]string, 0, len(res.Entries))
	for _, e := range res.Entries {
		if _, dup := byName[e.Name]; !dup {
			order = append(order, e.Name)
		}
		byName[e.Name] = e
	}
	return byName, order, nil
}

// remoteRoot walks to the remote folder so a link or file on the way is never written through.
func (j *cpDirJob) remoteRoot(ctx context.Context) (map[string]apiclient.VolumeFileEntry, []string, bool, error) {
	entries, order, err := j.list(ctx, "")
	if err != nil {
		return nil, nil, false, err
	}
	dir := ""
	for _, part := range strings.Split(j.remote, "/") {
		if part == "" {
			break
		}
		e, ok := entries[part]
		if !ok {
			return nil, nil, false, nil
		}
		if e.Type != "dir" {
			return nil, nil, false, newValidationError(":%s is not a folder (it is a %s)", path.Join(dir, part), sanitizeServerText(e.Type))
		}
		dir = path.Join(dir, part)
		if entries, order, err = j.list(ctx, dir); err != nil {
			return nil, nil, false, err
		}
	}
	return entries, order, true, nil
}

func (j *cpDirJob) planUpload(ctx context.Context) error {
	st, err := os.Stat(j.local)
	if err != nil || !st.IsDir() {
		return newValidationError("%s is not a folder", j.local)
	}
	root, err := os.OpenRoot(j.local)
	if err != nil {
		return fmt.Errorf("open %s: %w", j.local, err)
	}
	defer func() { _ = root.Close() }()
	entries, _, _, err := j.remoteRoot(ctx)
	if err != nil {
		return err
	}
	return j.walkLocal(ctx, root, "", entries, 0)
}

// walkLocal plans one local folder against its remote listing (nil when the folder is new there).
func (j *cpDirJob) walkLocal(ctx context.Context, root *os.Root, dir string, remote map[string]apiclient.VolumeFileEntry, depth int) error {
	if depth > cpDirMaxDepth {
		return newValidationError("folders are nested deeper than %d", cpDirMaxDepth)
	}
	children, err := fs.ReadDir(root.FS(), path.Join(".", dir))
	if err != nil {
		return fmt.Errorf("read folder %s: %w", filepath.Join(j.local, dir), err)
	}
	for _, c := range children {
		rel := path.Join(dir, c.Name())
		there, exists := remote[c.Name()]
		switch {
		case !validCpName(c.Name()):
			j.skip(rel, "name has a backslash or control character")
		case c.Name() == ".git":
			j.skip(rel, ".git is left out")
		case strings.HasPrefix(c.Name(), cpDirTempPrefix):
			j.skip(rel, "leftover of an interrupted download")
		case c.Type()&fs.ModeSymlink != 0:
			j.skip(rel, "symbolic link, not followed")
		case c.IsDir():
			var sub map[string]apiclient.VolumeFileEntry
			if exists {
				if there.Type != "dir" {
					j.refuse(rel, "a "+there.Type+" is in the way in the volume")
					continue
				}
				if sub, _, err = j.list(ctx, path.Join(j.remote, rel)); err != nil {
					return err
				}
			}
			if err := j.walkLocal(ctx, root, rel, sub, depth+1); err != nil {
				return err
			}
		case !c.Type().IsRegular():
			j.skip(rel, "not a regular file")
		case exists && there.Type != "file":
			j.refuse(rel, "a "+there.Type+" is in the way in the volume")
		default:
			info, err := c.Info()
			if err != nil {
				return fmt.Errorf("stat %s: %w", rel, err)
			}
			var other *int64
			if exists {
				other = &there.Size
			}
			j.classify(rel, info.Size(), other)
		}
	}
	return nil
}

func (j *cpDirJob) planDownload(ctx context.Context) error {
	var root *os.Root
	st, err := os.Stat(j.local)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return fmt.Errorf("open %s: %w", j.local, err)
	case !st.IsDir():
		return newValidationError("%s is not a folder", j.local)
	default:
		if root, err = os.OpenRoot(j.local); err != nil {
			return fmt.Errorf("open %s: %w", j.local, err)
		}
		defer func() { _ = root.Close() }()
	}
	entries, order, found, err := j.remoteRoot(ctx)
	if err != nil {
		return err
	}
	if !found {
		return newValidationError("no such folder in the volume: :%s", j.remote)
	}
	return j.walkRemote(ctx, root, "", entries, order, 0)
}

// localState reports the existing file at rel, or why writing there is refused.
func localState(root *os.Root, rel string) (fs.FileInfo, string) {
	if root == nil {
		return nil, ""
	}
	parts := strings.Split(rel, "/")
	for i := range parts {
		info, err := root.Lstat(path.Join(parts[:i+1]...))
		last := i == len(parts)-1
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return nil, ""
		case err != nil:
			return nil, "cannot inspect the local path: " + err.Error()
		case info.Mode()&fs.ModeSymlink != 0:
			return nil, "a local symbolic link is in the way"
		case !last && !info.IsDir():
			return nil, "a local file is in the way of a folder"
		case last && !info.Mode().IsRegular():
			return nil, "a local folder or special file is in the way"
		case last:
			return info, ""
		}
	}
	return nil, ""
}

func (j *cpDirJob) walkRemote(ctx context.Context, root *os.Root, dir string, entries map[string]apiclient.VolumeFileEntry, order []string, depth int) error {
	if depth > cpDirMaxDepth {
		return newValidationError("folders are nested deeper than %d", cpDirMaxDepth)
	}
	for _, name := range order {
		e := entries[name]
		rel := path.Join(dir, name)
		switch {
		case !validCpName(name):
			// Not joined: path.Join would resolve a hostile ".." before it is shown.
			j.refuse(dir+"/"+name, "the server sent a name that could leave the target folder")
		case e.Type == "dir":
			sub, subOrder, err := j.list(ctx, path.Join(j.remote, rel))
			if err != nil {
				return err
			}
			if err := j.walkRemote(ctx, root, rel, sub, subOrder, depth+1); err != nil {
				return err
			}
		case e.Type != "file":
			j.skip(rel, "symbolic link or special file in the volume")
		default:
			info, problem := localState(root, rel)
			if problem != "" {
				j.refuse(rel, problem)
				continue
			}
			var other *int64
			if info != nil {
				size := info.Size()
				other = &size
			}
			j.classify(rel, e.Size, other)
		}
	}
	return nil
}

// cpDirContinues is true for failures that concern one file only.
func cpDirContinues(err error) bool {
	var apiErr *apiError
	if !errors.As(err, &apiErr) {
		var local *validationError
		var pathErr *fs.PathError
		return errors.As(err, &local) || errors.As(err, &pathErr)
	}
	switch apiErr.StatusCode {
	case http.StatusBadRequest, http.StatusNotFound, http.StatusRequestEntityTooLarge:
		return true
	case http.StatusForbidden:
		// Protected files of one volume; a missing ability would refuse them all.
		return strings.Contains(apiErr.Message, "volume files")
	}
	return false
}

// each runs the plan, stopping at the first failure that would repeat for every file.
func (j *cpDirJob) each(one func(cpDirItem) (int64, error)) error {
	var first error
	for i, it := range j.items {
		n, err := one(it)
		if err == nil {
			j.res.Copied = append(j.res.Copied, it.rel)
			j.res.Bytes += n
			continue
		}
		if first == nil {
			first = err
		}
		j.refuse(it.rel, err.Error())
		if !cpDirContinues(err) {
			for _, rest := range j.items[i+1:] {
				j.res.NotCopied = append(j.res.NotCopied, rest.rel)
			}
			break
		}
	}
	return first
}

func (j *cpDirJob) upload(ctx context.Context) error {
	root, err := os.OpenRoot(j.local)
	if err != nil {
		j.refuse(j.local, err.Error())
		return err
	}
	defer func() { _ = root.Close() }()
	return j.each(func(it cpDirItem) (int64, error) {
		var written int64
		err := retryLimited(func() error {
			info, err := root.Lstat(it.rel)
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() {
				return newValidationError("no longer a regular file")
			}
			f, err := root.Open(it.rel)
			if err != nil {
				return err
			}
			defer func() { _ = f.Close() }()
			res, err := j.client.UploadVolumeFile(ctx, j.app, j.volume, path.Join(j.remote, it.rel), f)
			written = res.Size
			return err
		})
		return written, err
	})
}

func (j *cpDirJob) download(ctx context.Context) error {
	err := os.MkdirAll(j.local, 0o755) //nolint:gosec // the operator names the target folder
	var root *os.Root
	if err == nil {
		root, err = os.OpenRoot(j.local)
	}
	if err != nil {
		j.refuse(j.local, err.Error())
		return err
	}
	defer func() { _ = root.Close() }()
	return j.each(func(it cpDirItem) (int64, error) {
		return it.size, j.downloadOne(ctx, root, it)
	})
}

type cappedWriter struct {
	w    io.Writer
	left int64
}

func (c *cappedWriter) Write(p []byte) (int, error) {
	if int64(len(p)) > c.left {
		return 0, newValidationError("the file grew while it was copied, run the command again")
	}
	n, err := c.w.Write(p)
	c.left -= int64(n)
	return n, err
}

// downloadOne writes to a temp file first, so the final name never holds part of a file.
func (j *cpDirJob) downloadOne(ctx context.Context, root *os.Root, it cpDirItem) error {
	prev, problem := localState(root, it.rel)
	switch {
	case problem != "":
		return newValidationError("%s", problem)
	case prev != nil && !it.replace:
		return newValidationError("appeared since the plan, not overwritten")
	}
	dir := path.Dir(it.rel)
	if dir != "." {
		if err := root.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return fmt.Errorf("temp name: %w", err)
	}
	tmp := path.Join(dir, cpDirTempPrefix+hex.EncodeToString(suffix[:]))
	defer func() { _ = root.Remove(tmp) }()
	err := retryLimited(func() error {
		f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
		if err != nil {
			return err
		}
		n, err := j.client.DownloadVolumeFile(ctx, j.app, j.volume, path.Join(j.remote, it.rel), &cappedWriter{w: f, left: it.size})
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err == nil && n != it.size {
			err = newValidationError("got %d of %d bytes, run the command again", n, it.size)
		}
		return err
	})
	if err != nil {
		return err
	}
	if prev != nil {
		if err := root.Chmod(tmp, prev.Mode().Perm()); err != nil {
			return err
		}
		return root.Rename(tmp, it.rel)
	}
	// Link fails on an existing name, which covers case-insensitive filesystems.
	err = root.Link(tmp, it.rel)
	if err == nil {
		return nil
	}
	if _, serr := root.Lstat(it.rel); !errors.Is(serr, fs.ErrNotExist) {
		return newValidationError("a file with this name already exists, not overwritten")
	}
	return root.Rename(tmp, it.rel)
}
