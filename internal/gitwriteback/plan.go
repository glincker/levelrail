package gitwriteback

import (
	"fmt"
	"path"
	"strings"
	"unicode/utf8"
)

// Limits bound one write-back commit. They come from runtime settings.
type Limits struct {
	MaxFiles     int
	MaxFileBytes int
	BranchPrefix string
}

// Refusal is one reason a commit is not allowed. Code is stable for clients.
type Refusal struct {
	Code   string `json:"code"`
	Path   string `json:"path,omitempty"`
	Detail string `json:"detail"`
}

// Refusal codes.
const (
	RefuseNoChanges     = "no_changes"
	RefuseTooManyFiles  = "too_many_files"
	RefuseTooLarge      = "file_too_large"
	RefuseBadPath       = "bad_path"
	RefuseDuplicatePath = "duplicate_path"
	RefuseBinary        = "binary_content"
	RefuseBadBranch     = "bad_branch"
	RefuseDefaultBranch = "default_branch"
	RefuseNoMessage     = "no_message"
	RefuseSecret        = "secret_found"
)

// protectedBranches are never written to even when they are not the default.
var protectedBranches = map[string]bool{"main": true, "master": true, "trunk": true, "develop": true, "production": true, "prod": true, "release": true}

// Check is the built-in decider: it judges a commit request from its own
// content and the repository's default branch, with no I/O.
func Check(req CommitRequest, defaultBranch string, lim Limits) []Refusal {
	// ref: 5254fdc9f49a
	var out []Refusal
	if strings.TrimSpace(req.Message) == "" {
		out = append(out, Refusal{Code: RefuseNoMessage, Detail: "a commit message is required"})
	}
	if len(req.Changes) == 0 {
		out = append(out, Refusal{Code: RefuseNoChanges, Detail: "the commit changes no file"})
	}
	if lim.MaxFiles > 0 && len(req.Changes) > lim.MaxFiles {
		out = append(out, Refusal{Code: RefuseTooManyFiles, Detail: fmt.Sprintf("%d files is over the limit of %d", len(req.Changes), lim.MaxFiles)})
	}
	out = append(out, checkBranch(req.Branch, defaultBranch, lim.BranchPrefix)...)
	seen := map[string]bool{}
	for _, c := range req.Changes {
		if why := badPath(c.Path); why != "" {
			out = append(out, Refusal{Code: RefuseBadPath, Path: c.Path, Detail: why})
			continue
		}
		if seen[c.Path] {
			out = append(out, Refusal{Code: RefuseDuplicatePath, Path: c.Path, Detail: "the path appears twice in one commit"})
		}
		seen[c.Path] = true
		if c.Delete {
			continue
		}
		if lim.MaxFileBytes > 0 && len(c.Content) > lim.MaxFileBytes {
			out = append(out, Refusal{Code: RefuseTooLarge, Path: c.Path, Detail: fmt.Sprintf("%d bytes is over the limit of %d", len(c.Content), lim.MaxFileBytes)})
		}
		if strings.IndexByte(c.Content, 0) >= 0 || !utf8.ValidString(c.Content) {
			out = append(out, Refusal{Code: RefuseBinary, Path: c.Path, Detail: "only text files can be written"})
		}
	}
	return out
}

func checkBranch(branch, defaultBranch, prefix string) []Refusal {
	b := strings.TrimSpace(branch)
	switch {
	case b == "" || strings.HasPrefix(b, "/") || strings.HasSuffix(b, "/") || strings.HasSuffix(b, ".lock") ||
		strings.Contains(b, "..") || strings.ContainsAny(b, " ~^:?*[\\") || strings.HasPrefix(b, "-") || strings.Contains(b, "//"):
		return []Refusal{{Code: RefuseBadBranch, Detail: "the branch name is not a valid git branch name"}}
	case b == defaultBranch || protectedBranches[strings.ToLower(b)]:
		return []Refusal{{Code: RefuseDefaultBranch, Detail: fmt.Sprintf("writes go to a branch, never to %q: use another branch name and open a pull request", b)}}
	case prefix != "" && !strings.HasPrefix(b, prefix):
		return []Refusal{{Code: RefuseBadBranch, Detail: fmt.Sprintf("the branch must start with %q", prefix)}}
	}
	return nil
}

func badPath(p string) string {
	switch {
	case p == "":
		return "the path is empty"
	case strings.HasPrefix(p, "/") || strings.Contains(p, "\\"):
		return "the path must be relative with forward slashes"
	case path.Clean(p) != p || p == "." || strings.HasPrefix(p, "../"):
		return "the path must be clean and stay inside the repository"
	}
	for _, seg := range strings.Split(p, "/") {
		if strings.EqualFold(seg, ".git") {
			return "the path is inside .git"
		}
	}
	return ""
}
