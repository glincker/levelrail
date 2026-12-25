package api

import (
	"net/url"
	"path"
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
