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
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// Server side bound on an object key.
const bucketKeyMaxLen = 1024

// Bounds a listing that keeps handing out new tokens without new keys.
var bucketMaxPages = 10000

// bucketSeen is the state of a file a replacement was planned against.
type bucketSeen struct {
	size int64
	at   time.Time
}

func (s bucketSeen) same(size int64, at time.Time) bool { return s.size == size && s.at.Equal(at) }

type bucketDirOptions struct {
	bucket, prefix, dir string
	yes, skipSameSize   bool
}

type bucketDirResult struct {
	Bucket   string   `json:"bucket"`
	Prefix   string   `json:"prefix"`
	Warnings []string `json:"warnings"`
	// These shadow the volume fields of cpDirResult so they are left out of the document.
	App    string `json:"app,omitempty"`
	Volume string `json:"volume,omitempty"`
	cpDirResult
}

// bucketDir adds bucket access to the plan, result and run loop of the volume folder copy.
type bucketDir struct {
	cpDirJob
	o        bucketDirOptions
	keyBase  string
	old      map[string]bucketSeen
	warnings []string
}

func runBucketDir(c cliCall, download bool, o bucketDirOptions, stdin io.Reader) int {
	// ref: 2395243bb82c
	prefix, err := cleanCpRemote(o.prefix)
	if err != nil {
		return c.fail(err)
	}
	b := &bucketDir{o: o, old: map[string]bucketSeen{}, warnings: []string{}}
	b.cpDirJob = cpDirJob{client: c.client, app: "bucket", volume: o.bucket, remote: prefix, local: o.dir, skipSameSize: o.skipSameSize}
	b.res = cpDirResult{Direction: "upload", New: []cpDirFile{}, Changed: []cpDirFile{}, SameSize: []cpDirFile{}, Skipped: []cpDirIssue{}, Copied: []string{}, Failed: []cpDirIssue{}, NotCopied: []string{}}
	if prefix != "" {
		b.keyBase = prefix + "/"
	}
	ctx := context.Background()
	if download {
		b.res.Direction = "download"
		err = b.planDownload(ctx)
	} else {
		err = b.planUpload(ctx)
	}
	if err != nil {
		return c.fail(fmt.Errorf("plan the copy, nothing was copied: %w", err))
	}
	b.showPlan(c.stderr)

	if dryRunRequested {
		b.res.DryRun = true
		return b.report(c, nil)
	}
	if len(b.items) > 0 {
		question := fmt.Sprintf("Copy %d new files and replace %d existing files", len(b.items)-len(b.old), len(b.old))
		if err := confirmAction(stdin, c.stderr, question, o.yes, "--yes"); err != nil {
			return c.fail(err)
		}
	}
	if download {
		err = b.download(ctx)
	} else {
		err = b.upload(ctx)
	}
	return b.report(c, err)
}

// report lets finish write the failure summary and exit code, then prints the bucket document.
func (b *bucketDir) report(c cliCall, firstErr error) int {
	code := b.finish(io.Discard, c.stderr, c.of, firstErr)
	doc := bucketDirResult{Bucket: b.o.bucket, Prefix: b.remote, Warnings: b.warnings, cpDirResult: b.res}
	written := writeScheduledTaskResult(c.stdout, c.stderr, c.of, doc, func() {
		if !b.res.DryRun {
			_, _ = fmt.Fprintf(c.stdout, "copied %d files (%d bytes)\n", len(b.res.Copied), b.res.Bytes)
		}
	})
	if code == exitOK {
		return written
	}
	return code
}

func (b *bucketDir) showPlan(w io.Writer) {
	direction := b.res.Direction
	// A different label keeps printPlan from adding its note about apps.
	b.res.Direction = "bucket " + direction
	b.printPlan(w)
	b.res.Direction = direction
	for _, warning := range b.warnings {
		_, _ = fmt.Fprintf(w, "warning: %s\n", warning)
	}
	_, _ = fmt.Fprintln(w, "Files are copied one at a time. Nothing is deleted on either side.")
}

func (b *bucketDir) warn(format string, args ...any) {
	b.warnings = append(b.warnings, sanitizeServerText(fmt.Sprintf(format, args...)))
}

// add files one entry into the plan and remembers what a replacement was compared with.
func (b *bucketDir) add(rel string, size int64, other *bucketSeen) {
	var otherSize *int64
	if other != nil {
		otherSize = &other.size
	}
	before := len(b.items)
	b.classify(rel, size, otherSize)
	if len(b.items) > before && other != nil {
		b.old[rel] = *other
	}
}

// objects reads every page under the prefix; a cut listing would make the plan wrong.
func (b *bucketDir) objects(ctx context.Context) (map[string]bucketSeen, error) {
	out := map[string]bucketSeen{}
	token, seen := "", map[string]bool{}
	for pages := 1; ; pages++ {
		var page apiclient.BucketObjects
		err := retryLimited(func() (err error) {
			page, err = b.client.ListBucketObjects(ctx, b.o.bucket, b.keyBase, token)
			return err
		})
		if err != nil {
			return nil, fmt.Errorf("list the bucket: %w", err)
		}
		for _, o := range page.Objects {
			out[o.Key] = bucketSeen{size: o.Size, at: o.LastModified}
		}
		if len(out) > cpDirMaxEntries {
			return nil, newValidationError("the prefix holds more than %d files, copy a smaller prefix", cpDirMaxEntries)
		}
		if page.Next == "" {
			return out, nil
		}
		if seen[page.Next] || pages >= bucketMaxPages {
			return nil, newValidationError("the server listing does not end, so the plan would be incomplete")
		}
		seen[page.Next], token = true, page.Next
	}
}

func sensitiveUploadName(name string) bool {
	n := strings.ToLower(name)
	switch n {
	case ".env", ".npmrc", ".netrc", "credentials", "id_rsa", "id_ecdsa", "id_ed25519":
		return true
	}
	return strings.HasPrefix(n, ".env.") || slices.Contains([]string{".pem", ".key", ".p12", ".pfx"}, path.Ext(n))
}

func (b *bucketDir) planUpload(ctx context.Context) error {
	st, err := os.Stat(b.local)
	if err != nil || !st.IsDir() {
		return newValidationError("%s is not a folder", b.local)
	}
	root, err := os.OpenRoot(b.local)
	if err != nil {
		return fmt.Errorf("open %s: %w", b.local, err)
	}
	defer func() { _ = root.Close() }()
	there, err := b.objects(ctx)
	if err != nil {
		return err
	}
	folders := map[string]bool{}
	for key := range there {
		for dir := path.Dir(strings.TrimPrefix(key, b.keyBase)); dir != "." && dir != "/"; dir = path.Dir(dir) {
			folders[dir] = true
		}
	}
	entries := 0
	err = fs.WalkDir(root.FS(), ".", func(rel string, d fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("read %s: %w", filepath.Join(b.local, rel), err)
		}
		if rel == "." {
			return nil
		}
		if entries++; entries > cpDirMaxEntries {
			return newValidationError("the folder holds more than %d entries, copy a smaller folder", cpDirMaxEntries)
		}
		if strings.Count(rel, "/") >= cpDirMaxDepth {
			return newValidationError("folders are nested deeper than %d", cpDirMaxDepth)
		}
		reason := ""
		switch name := d.Name(); {
		case !validCpName(name):
			reason = "name has a backslash or control character"
		case name == ".git":
			reason = ".git is left out"
		case strings.HasPrefix(name, cpDirTempPrefix):
			reason = "leftover of an interrupted download"
		case d.Type()&fs.ModeSymlink != 0:
			reason = "symbolic link, not followed"
		case d.IsDir():
			return nil
		case !d.Type().IsRegular():
			reason = "not a regular file"
		case strings.Contains(rel, "..") || len(b.keyBase+rel) > bucketKeyMaxLen:
			reason = "the server refuses keys with '..' or longer than 1024 bytes"
		}
		if reason != "" {
			b.skip(rel, reason)
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		var other *bucketSeen
		if cur, exists := there[b.keyBase+rel]; exists {
			other = &cur
		}
		if folders[rel] {
			b.refuse(rel, "the bucket has a folder with this name")
			return nil
		}
		for dir := path.Dir(rel); dir != "."; dir = path.Dir(dir) {
			if _, file := there[b.keyBase+dir]; file {
				b.refuse(rel, "the bucket has a file where a folder is needed")
				return nil
			}
		}
		info, err := d.Info()
		if err != nil {
			return fmt.Errorf("stat %s: %w", rel, err)
		}
		if sensitiveUploadName(d.Name()) {
			b.warn("%s looks like a file with secrets", rel)
		}
		b.add(rel, info.Size(), other)
		return nil
	})
	if err != nil {
		return err
	}
	b.bucketWarnings(ctx)
	return nil
}

// bucketWarnings says what an upload sets off; a check that fails is reported, not assumed fine.
func (b *bucketDir) bucketWarnings(ctx context.Context) {
	found := false
	buckets, err := b.client.ListStorageBuckets(ctx, "")
	for _, bucket := range buckets {
		if bucket.ID != b.o.bucket {
			continue
		}
		found = true
		if bucket.Public {
			b.warn("this bucket is public: anyone can read what is uploaded")
		}
	}
	if err != nil || !found {
		b.warn("could not check whether this bucket is public")
	}
	hooks, err := b.client.ListBucketWebhooks(ctx, b.o.bucket)
	switch {
	case err != nil:
		b.warn("could not check webhooks")
	case len(hooks) > 0:
		b.warn("this bucket has webhooks: they fire once for each uploaded file")
	}
	usage, err := b.client.BucketUsage(ctx, b.o.bucket)
	if err != nil {
		b.warn("could not check the bucket quota")
		return
	}
	if usage.QuotaBytes <= 0 {
		return
	}
	// The server counts the file being replaced until the new one is stored.
	used := usage.Bytes
	for _, it := range b.items {
		if used+it.size > usage.QuotaBytes {
			b.warn("%s does not fit the quota of %d bytes: the copy stops when the bucket is full", it.rel, usage.QuotaBytes)
			return
		}
		used += it.size - b.old[it.rel].size
	}
}

func (b *bucketDir) upload(ctx context.Context) error {
	root, err := os.OpenRoot(b.local)
	if err != nil {
		b.refuse(b.local, err.Error())
		return err
	}
	defer func() { _ = root.Close() }()
	// Listed again so a file that changed while the question was open is not replaced.
	now, err := b.objects(ctx)
	if err != nil {
		b.refuse(b.remote, err.Error())
		return err
	}
	return b.each(func(it cpDirItem) (int64, error) {
		cur, exists := now[b.keyBase+it.rel]
		if exists != it.replace || (exists && !b.old[it.rel].same(cur.size, cur.at)) {
			return 0, newValidationError("changed in the bucket since the plan, not overwritten")
		}
		var size int64
		err := retryLimited(func() (err error) {
			size, err = b.send(ctx, root, it.rel)
			return err
		})
		var apiErr *apiError
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusRequestEntityTooLarge && strings.Contains(apiErr.Message, "quota") {
			// A full bucket refuses every later file too, so this must end the run.
			return 0, &apiError{StatusCode: http.StatusInsufficientStorage, Message: apiErr.Message}
		}
		return size, err
	})
}

// send streams one local file and fails it when it changes underneath.
func (b *bucketDir) send(ctx context.Context, root *os.Root, rel string) (int64, error) {
	info, err := root.Lstat(rel)
	if err != nil {
		return 0, err
	}
	if !info.Mode().IsRegular() {
		return 0, newValidationError("no longer a regular file")
	}
	f, err := root.Open(rel)
	if err != nil {
		return 0, err
	}
	defer func() { _ = f.Close() }()
	// The limit reader also keeps the transport from closing f.
	_, err = b.client.UploadBucketObjectFrom(ctx, b.o.bucket, b.keyBase+rel, io.LimitReader(f, info.Size()), info.Size())
	if after, serr := f.Stat(); serr == nil && !(bucketSeen{size: info.Size(), at: info.ModTime()}).same(after.Size(), after.ModTime()) {
		return 0, newValidationError("the file changed while it was copied, run the command again")
	}
	return info.Size(), err
}

// downloadRel turns an untrusted object key into a path below the target folder.
func (b *bucketDir) downloadRel(key string) (string, bool) {
	rel, ok := strings.CutPrefix(key, b.keyBase)
	if !ok {
		return "", false
	}
	parts := strings.Split(rel, "/")
	if len(parts) > cpDirMaxDepth {
		return "", false
	}
	for _, part := range parts {
		if !validCpName(part) {
			return "", false
		}
	}
	return rel, true
}

func (b *bucketDir) planDownload(ctx context.Context) error {
	var root *os.Root
	st, err := os.Stat(b.local)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return fmt.Errorf("open %s: %w", b.local, err)
	case !st.IsDir():
		return newValidationError("%s is not a folder", b.local)
	default:
		if root, err = os.OpenRoot(b.local); err != nil {
			return fmt.Errorf("open %s: %w", b.local, err)
		}
		defer func() { _ = root.Close() }()
	}
	objects, err := b.objects(ctx)
	if err != nil {
		return err
	}
	if len(objects) == 0 {
		return newValidationError("no files under this prefix")
	}
	keys := make([]string, 0, len(objects))
	for key := range objects {
		keys = append(keys, key)
	}
	slices.Sort(keys)

	rels := make([]string, 0, len(keys))
	folders := map[string]bool{}
	spellings := map[string]map[string]bool{} // lower case path to every spelling of it
	for _, key := range keys {
		if marker, ok := strings.CutSuffix(key, "/"); ok && objects[key].size == 0 {
			if _, safe := b.downloadRel(marker); safe || marker+"/" == b.keyBase {
				b.skip(key, "folder marker")
				continue
			}
		}
		rel, ok := b.downloadRel(key)
		if !ok {
			b.refuse(key, "the key could leave the target folder")
			continue
		}
		if slices.Contains(strings.Split(strings.ToLower(rel), "/"), ".git") {
			b.skip(rel, ".git is left out")
			continue
		}
		rels = append(rels, rel)
		for p := rel; p != "."; p = path.Dir(p) {
			if p != rel {
				folders[p] = true
			}
			lower := strings.ToLower(p)
			if spellings[lower] == nil {
				spellings[lower] = map[string]bool{}
			}
			spellings[lower][p] = true
		}
	}
	for _, rel := range rels {
		collides := false
		for p := rel; p != "."; p = path.Dir(p) {
			collides = collides || len(spellings[strings.ToLower(p)]) > 1
		}
		switch {
		case collides:
			b.refuse(rel, "another key differs only in upper and lower case")
		case folders[rel]:
			b.refuse(rel, "the key is also a folder of other keys")
		default:
			info, problem := localState(root, rel)
			if problem != "" {
				b.refuse(rel, problem)
				continue
			}
			var other *bucketSeen
			if info != nil {
				other = &bucketSeen{size: info.Size(), at: info.ModTime()}
			}
			b.add(rel, objects[b.keyBase+rel].size, other)
		}
	}
	return nil
}

func (b *bucketDir) download(ctx context.Context) error {
	err := os.MkdirAll(b.local, 0o755) //nolint:gosec // the operator names the target folder
	var root *os.Root
	if err == nil {
		root, err = os.OpenRoot(b.local)
	}
	if err != nil {
		b.refuse(b.local, err.Error())
		return err
	}
	defer func() { _ = root.Close() }()
	return b.each(func(it cpDirItem) (int64, error) {
		return it.size, b.fetch(ctx, root, it)
	})
}

// unchanged refuses a local target that is not what the plan showed.
func (b *bucketDir) unchanged(root *os.Root, it cpDirItem) (fs.FileInfo, error) {
	prev, problem := localState(root, it.rel)
	switch {
	case problem != "":
		return nil, newValidationError("%s", problem)
	case prev != nil && (!it.replace || !b.old[it.rel].same(prev.Size(), prev.ModTime())):
		return nil, newValidationError("changed locally since the plan, not overwritten")
	}
	return prev, nil
}

// fetch writes through a temp file and a link, so the final name never holds part of a file.
func (b *bucketDir) fetch(ctx context.Context, root *os.Root, it cpDirItem) error {
	if _, err := b.unchanged(root, it); err != nil {
		return err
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
		n, err := b.client.DownloadBucketObjectTo(ctx, b.o.bucket, b.keyBase+it.rel, &cappedWriter{w: f, left: it.size})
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
	// Checked again because a large download leaves time for the target to change.
	prev, err := b.unchanged(root, it)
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
	if err := root.Link(tmp, it.rel); err != nil {
		if _, serr := root.Lstat(it.rel); !errors.Is(serr, fs.ErrNotExist) {
			return newValidationError("a file with this name already exists, not overwritten")
		}
		return root.Rename(tmp, it.rel)
	}
	return nil
}
