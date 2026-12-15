package build

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strconv"
	"strings"
)

// ErrPatchFailed marks a source patch that could not be applied.
var ErrPatchFailed = errors.New("source patch failed")

// SourcePatch is one named unified diff applied to a checkout.
type SourcePatch struct {
	Name string
	Diff string
}

// PatchReceipt names an applied patch and the hash of its text.
type PatchReceipt struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
}

// SourceReceipt records what changed the source: the Dockerfile override hash and the applied patches.
type SourceReceipt struct {
	OverrideSHA256 string         `json:"override_sha256,omitempty"`
	Patches        []PatchReceipt `json:"patches,omitempty"`
}

// Hash is one digest of the whole receipt, for the build settings hash.
func (r SourceReceipt) Hash() string {
	// ref: 508107d60fac
	var b strings.Builder
	b.WriteString(r.OverrideSHA256)
	for _, p := range r.Patches {
		b.WriteString("|" + p.Name + ":" + p.SHA256)
	}
	return b.String()
}

// TextSHA256 is the hex sha256 of s.
func TextSHA256(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// PrepareSource applies patches in order to srcDir and then replaces the
// Dockerfile at dockerfileRel (relative to srcDir) with override when set.
// Everything goes through os.Root so no path can leave srcDir.
func PrepareSource(srcDir, dockerfileRel, override string, patches []SourcePatch) (SourceReceipt, error) {
	var rec SourceReceipt
	if override == "" && len(patches) == 0 {
		return rec, nil
	}
	root, err := os.OpenRoot(srcDir)
	if err != nil {
		return rec, fmt.Errorf("open source tree: %w", err)
	}
	defer func() { _ = root.Close() }()
	for _, p := range patches {
		if err := applyPatch(root, p); err != nil {
			return rec, err
		}
		rec.Patches = append(rec.Patches, PatchReceipt{Name: p.Name, SHA256: TextSHA256(p.Diff)})
	}
	if override != "" {
		if err := replaceRootFile(root, path.Clean(dockerfileRel), override); err != nil {
			return rec, fmt.Errorf("dockerfile override: %w", err)
		}
		rec.OverrideSHA256 = TextSHA256(override)
	}
	return rec, nil
}

func replaceRootFile(root *os.Root, name, content string) error {
	if d := path.Dir(name); d != "." {
		if err := root.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	return root.WriteFile(name, []byte(content), 0o644)
}

type hunk struct {
	oldStart int
	lines    []string // each prefixed by ' ', '-' or '+'
}

type filePatch struct {
	oldName, newName string
	hunks            []hunk
}

func patchErr(name string, format string, a ...any) error {
	return fmt.Errorf("%w: patch %q: %s", ErrPatchFailed, name, fmt.Sprintf(format, a...))
}

func applyPatch(root *os.Root, p SourcePatch) error {
	files, err := parseUnifiedDiff(p.Diff)
	if err != nil {
		return patchErr(p.Name, "%v", err)
	}
	if len(files) == 0 {
		return patchErr(p.Name, "no file changes found")
	}
	for _, f := range files {
		if err := applyFilePatch(root, p.Name, f); err != nil {
			return err
		}
	}
	return nil
}

func stripPrefix(n string) string {
	if i := strings.IndexAny(n, "\t"); i >= 0 {
		n = n[:i]
	}
	if n == "/dev/null" {
		return ""
	}
	if i := strings.Index(n, "/"); i >= 0 && (strings.HasPrefix(n, "a/") || strings.HasPrefix(n, "b/")) {
		n = n[i+1:]
	}
	return n
}

func safePatchPath(n string) bool {
	return n != "" && !strings.HasPrefix(n, "/") && !strings.ContainsAny(n, "\\\x00") &&
		path.Clean(n) == n && n != ".." && !strings.HasPrefix(n, "../")
}

func parseUnifiedDiff(diff string) ([]filePatch, error) {
	lines := strings.Split(strings.ReplaceAll(diff, "\r\n", "\n"), "\n")
	var out []filePatch
	for i := 0; i < len(lines); {
		if !strings.HasPrefix(lines[i], "--- ") || i+1 >= len(lines) || !strings.HasPrefix(lines[i+1], "+++ ") {
			i++
			continue
		}
		var fp filePatch
		fp.oldName = stripPrefix(strings.TrimPrefix(lines[i], "--- "))
		fp.newName = stripPrefix(strings.TrimPrefix(lines[i+1], "+++ "))
		i += 2
		for i < len(lines) && strings.HasPrefix(lines[i], "@@") {
			h, next, err := parseHunk(lines, i)
			if err != nil {
				return nil, err
			}
			fp.hunks = append(fp.hunks, h)
			i = next
		}
		out = append(out, fp)
	}
	return out, nil
}

func parseHunk(lines []string, i int) (hunk, int, error) {
	var h hunk
	header := lines[i]
	fields := strings.Fields(header)
	if len(fields) < 3 || !strings.HasPrefix(fields[1], "-") {
		return h, i, fmt.Errorf("bad hunk header %q", header)
	}
	start, _, _ := strings.Cut(strings.TrimPrefix(fields[1], "-"), ",")
	n, err := strconv.Atoi(start)
	if err != nil {
		return h, i, fmt.Errorf("bad hunk header %q", header)
	}
	h.oldStart = n
	i++
	for ; i < len(lines); i++ {
		l := lines[i]
		if strings.HasPrefix(l, "@@") || strings.HasPrefix(l, "--- ") && i+1 < len(lines) && strings.HasPrefix(lines[i+1], "+++ ") {
			break
		}
		if l == "" || l[0] == '\\' {
			continue
		}
		switch l[0] {
		case ' ', '-', '+':
			h.lines = append(h.lines, l)
		default:
			return h, i, fmt.Errorf("unexpected line in hunk at %q", header)
		}
	}
	return h, i, nil
}

func applyFilePatch(root *os.Root, name string, f filePatch) error {
	target := f.newName
	if target == "" {
		target = f.oldName
	}
	if !safePatchPath(target) || (f.oldName != "" && !safePatchPath(f.oldName)) {
		return patchErr(name, "unsafe file path %q", target)
	}
	var src []string
	if f.oldName != "" {
		fh, err := root.Open(f.oldName)
		if err != nil {
			return patchErr(name, "file %q: %v", f.oldName, err)
		}
		b, rerr := io.ReadAll(fh)
		_ = fh.Close()
		if rerr != nil {
			return patchErr(name, "file %q: %v", f.oldName, rerr)
		}
		src = strings.Split(string(b), "\n")
	}
	for hi, h := range f.hunks {
		var err error
		if src, err = applyHunk(src, h); err != nil {
			return patchErr(name, "hunk %d of %q: %v", hi+1, target, err)
		}
	}
	if f.oldName == "" && len(src) > 0 {
		src = append(src, "")
	}
	if f.newName == "" {
		if err := root.Remove(f.oldName); err != nil {
			return patchErr(name, "remove %q: %v", f.oldName, err)
		}
		return nil
	}
	if err := replaceRootFile(root, f.newName, strings.Join(src, "\n")); err != nil {
		return patchErr(name, "write %q: %v", f.newName, err)
	}
	if f.oldName != "" && f.oldName != f.newName {
		_ = root.Remove(f.oldName)
	}
	return nil
}

func applyHunk(src []string, h hunk) ([]string, error) {
	var oldSide, newSide []string
	for _, l := range h.lines {
		switch l[0] {
		case ' ':
			oldSide, newSide = append(oldSide, l[1:]), append(newSide, l[1:])
		case '-':
			oldSide = append(oldSide, l[1:])
		case '+':
			newSide = append(newSide, l[1:])
		}
	}
	// A new file arrives as an empty source with a hunk of only additions.
	if len(src) == 0 && len(oldSide) == 0 {
		return newSide, nil
	}
	want := h.oldStart - 1
	if want < 0 {
		want = 0
	}
	at := findHunk(src, oldSide, want)
	if at < 0 {
		return nil, fmt.Errorf("context does not match near line %d", h.oldStart)
	}
	out := append([]string{}, src[:at]...)
	out = append(out, newSide...)
	return append(out, src[at+len(oldSide):]...), nil
}

// findHunk prefers the stated line and then the nearest match either side.
func findHunk(src, old []string, want int) int {
	match := func(at int) bool {
		if at < 0 || at+len(old) > len(src) {
			return false
		}
		for k, l := range old {
			if src[at+k] != l {
				return false
			}
		}
		return true
	}
	for d := 0; d <= len(src); d++ {
		if match(want + d) {
			return want + d
		}
		if d > 0 && match(want-d) {
			return want - d
		}
	}
	return -1
}
