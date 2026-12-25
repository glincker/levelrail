package repolayout

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
)

const (
	bitbucketCloudHost = "bitbucket.org"
	// BitbucketCloudAPI is the only origin a Bitbucket Cloud token is sent to.
	BitbucketCloudAPI = "https://api.bitbucket.org/2.0"
	// bitbucketCloudDepth bounds recursion; a deeper tree is reported as truncated.
	bitbucketCloudDepth = 10
)

// BitbucketCloudAuth builds the Authorization value: an "email:token" pair is
// an API token (Basic), anything else an access token (Bearer).
func BitbucketCloudAuth(token string) string {
	// ref: 98dc5dc54682
	switch {
	case token == "":
		return ""
	case strings.Contains(token, ":"):
		return "Basic " + base64.StdEncoding.EncodeToString([]byte(token))
	}
	return "Bearer " + token
}

type bitbucketCloudSource struct {
	c                *http.Client
	api, repo, ref   string
	token            string
	mu               sync.Mutex
	resolvedRevision string
}

func newBitbucketCloudSource(client *http.Client, u *url.URL, branch, token string) (Source, error) {
	parts := strings.Split(strings.Trim(strings.TrimSuffix(strings.Trim(u.Path, "/"), ".git"), "/"), "/")
	if len(parts) != 2 || !safeSegments(parts) {
		return nil, ErrUnsupportedHost
	}
	return &bitbucketCloudSource{c: client, api: BitbucketCloudAPI, repo: parts[0] + "/" + parts[1], ref: branch, token: token}, nil
}

func safeSegments(parts []string) bool {
	for _, p := range parts {
		if p == "" || p == "." || p == ".." {
			return false
		}
	}
	return true
}

func (s *bitbucketCloudSource) headers() map[string]string {
	if a := BitbucketCloudAuth(s.token); a != "" {
		return map[string]string{"Authorization": a}
	}
	return map[string]string{}
}

func (s *bitbucketCloudSource) repoURL() string {
	return s.api + "/repositories/" + escapePath(s.repo)
}

// DefaultBranch asks Bitbucket Cloud for the repository's main branch.
func (s *bitbucketCloudSource) DefaultBranch(ctx context.Context) (string, error) {
	var out struct {
		MainBranch struct {
			Name string `json:"name"`
		} `json:"mainbranch"`
	}
	if err := getJSON(ctx, s.c, s.repoURL(), s.headers(), &out); err != nil {
		return "", err
	}
	return out.MainBranch.Name, nil
}

// revision turns the ref into a commit hash, since a branch with a slash
// cannot be used in a source path.
func (s *bitbucketCloudSource) revision(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.resolvedRevision != "" {
		return s.resolvedRevision, nil
	}
	var branch struct {
		Target struct {
			Hash string `json:"hash"`
		} `json:"target"`
	}
	err := getJSON(ctx, s.c, s.repoURL()+"/refs/branches/"+escapePath(s.ref), s.headers(), &branch)
	hash := branch.Target.Hash
	var se *StatusError
	if errors.As(err, &se) && se.Status == http.StatusNotFound {
		var commit struct {
			Hash string `json:"hash"`
		}
		err = getJSON(ctx, s.c, s.repoURL()+"/commit/"+url.PathEscape(s.ref), s.headers(), &commit)
		hash = commit.Hash
	}
	if err != nil {
		return "", err
	}
	if hash == "" {
		return "", &StatusError{Status: http.StatusNotFound, Body: "ref has no commit"}
	}
	s.resolvedRevision = hash
	return hash, nil
}

func (s *bitbucketCloudSource) Paths(ctx context.Context) ([]string, bool, error) {
	rev, err := s.revision(ctx)
	if err != nil {
		return nil, false, err
	}
	var out []string
	truncated := false
	next := fmt.Sprintf("%s/src/%s/?max_depth=%d&pagelen=100", s.repoURL(), url.PathEscape(rev), bitbucketCloudDepth)
	for page := 0; page < maxListPages; page++ {
		var resp struct {
			Values []struct {
				Path string `json:"path"`
				Type string `json:"type"`
			} `json:"values"`
			Next string `json:"next"`
		}
		if err := getJSON(ctx, s.c, next, s.headers(), &resp); err != nil {
			return nil, false, err
		}
		for _, e := range resp.Values {
			switch {
			case e.Type == "commit_file":
				out = append(out, e.Path)
			case strings.Count(e.Path, "/")+1 >= bitbucketCloudDepth:
				truncated = true
			}
		}
		if resp.Next == "" {
			return out, truncated, nil
		}
		// The next link is response data: the token never follows it elsewhere.
		if !strings.HasPrefix(resp.Next, s.api+"/") {
			return nil, false, errors.New("repolayout: listing pointed outside the bitbucket api")
		}
		next = resp.Next
	}
	return out, true, nil
}

func (s *bitbucketCloudSource) Read(ctx context.Context, p string, limit int) ([]byte, error) {
	rev, err := s.revision(ctx)
	if err != nil {
		return nil, err
	}
	return readCapped(ctx, s.c, s.repoURL()+"/src/"+url.PathEscape(rev)+"/"+escapePath(p), s.headers(), limit)
}
