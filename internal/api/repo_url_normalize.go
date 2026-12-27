package api

import (
	"net/url"
	"path"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/gitprovider/reporef"
	"github.com/glincker/levelrail/internal/repolayout"
)

// normalizePastedRepoURL turns what an operator pastes into a plain https
// repository URL plus a branch and directory when the URL pins them.
func normalizePastedRepoURL(raw string) (repoURL, ref, dir string) {
	s := strings.TrimSpace(raw)
	if r, err := reporef.Parse(s); err == nil && !r.IsHTTP() {
		s = r.CloneURL()
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return raw, "", ""
	}
	azure := repolayout.IsAzureCloudHost(u.Hostname()) || strings.Contains(u.Path, "/_git/")
	if azure {
		ref, dir = azureWebPin(u)
	}
	u.RawQuery, u.Fragment = "", ""
	p := strings.Trim(u.Path, "/")
	if parts := strings.SplitN(p, "/", 5); strings.EqualFold(u.Host, "bitbucket.org") && len(parts) >= 4 && parts[2] == "src" {
		ref, p = parts[3], parts[0]+"/"+parts[1]
		if len(parts) == 5 {
			dir = parts[4]
		}
	}
	p, pageRef := trimRepoPage(u.Host, p)
	if pageRef != "" {
		ref = pageRef
	}
	if parts := strings.SplitN(p, "/", 6); !strings.EqualFold(u.Host, "gitlab.com") && len(parts) >= 5 && parts[2] == "src" && parts[3] == "branch" {
		ref, p = parts[4], parts[0]+"/"+parts[1]
		// A dotted last segment is a file, which cannot be a base directory.
		if len(parts) == 6 && !strings.Contains(path.Base(parts[5]), ".") {
			dir = parts[5]
		}
	}
	if i := strings.Index(p, "/tree/"); i > 0 {
		rest := strings.SplitN(p[i+len("/tree/"):], "/", 2)
		ref = rest[0]
		if len(rest) == 2 {
			dir = rest[1]
		}
		p = p[:i]
	}
	u.Path = strings.TrimSuffix(p, ".git")
	if u.Path != "" {
		u.Path = "/" + u.Path
	}
	return u.String(), ref, dir
}

// trimRepoPage cuts GitLab "/-/" pages and GitHub file or pull request pages
// back to the repository. A GitLab tree page is left for the "/tree/" handling.
func trimRepoPage(host, p string) (repoPath, ref string) {
	if repo, page, ok := strings.Cut(p, "/-/"); ok {
		kind, rest, _ := strings.Cut(page, "/")
		switch kind {
		case "tree":
			return repo + "/tree/" + rest, ""
		case "blob":
			ref, _, _ = strings.Cut(rest, "/")
		}
		return repo, ref
	}
	parts := strings.Split(p, "/")
	if !strings.EqualFold(host, "github.com") || len(parts) < 4 {
		return p, ""
	}
	repo := parts[0] + "/" + parts[1]
	switch parts[2] {
	case "blob":
		return repo, parts[3]
	case "pull":
		if _, err := strconv.Atoi(parts[3]); err == nil {
			return repo, ""
		}
	}
	return p, ""
}

// azureWebPin reads the branch and folder of an Azure DevOps web address, and
// drops the organization name its clone button puts before the host.
func azureWebPin(u *url.URL) (ref, dir string) {
	if u.User != nil {
		if _, hasPassword := u.User.Password(); !hasPassword {
			u.User = nil
		}
	}
	q := u.Query()
	if v, ok := strings.CutPrefix(q.Get("version"), "GB"); ok {
		ref = v
	}
	// A dotted last segment is a file, which cannot be a base directory.
	if p := strings.Trim(q.Get("path"), "/"); p != "" && !strings.Contains(path.Base(p), ".") {
		dir = p
	}
	return ref, dir
}
