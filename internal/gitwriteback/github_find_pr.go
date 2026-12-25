package gitwriteback

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// BranchInspector is what reusing an existing branch needs from a provider.
type BranchInspector interface {
	// FindOpenPullRequest returns the open pull request from head in this repository into base.
	FindOpenPullRequest(ctx context.Context, token string, repo Repo, head, base string) (PullRequest, bool, error)
	// ChangedFiles lists every path head changes against base, both names of a rename.
	ChangedFiles(ctx context.Context, token string, repo Repo, base, head string) ([]string, error)
}

// FindOpenPullRequest implements BranchInspector.
func (g *GitHub) FindOpenPullRequest(ctx context.Context, token string, repo Repo, head, base string) (PullRequest, bool, error) {
	// ref: 920b336f257d
	type side struct {
		Ref  string `json:"ref"`
		Repo struct {
			FullName string `json:"full_name"`
		} `json:"repo"`
	}
	var out []struct {
		Number  int    `json:"number"`
		HTMLURL string `json:"html_url"`
		Head    side   `json:"head"`
		Base    side   `json:"base"`
	}
	full := repo.Owner + "/" + repo.Name
	q := url.Values{"state": {"open"}, "head": {repo.Owner + ":" + head}, "base": {base}}
	if err := g.do(ctx, token, http.MethodGet, repoPath(repo)+"/pulls?"+q.Encode(), nil, &out); err != nil {
		return PullRequest{}, false, fmt.Errorf("list pull requests: %w", err)
	}
	for _, pr := range out {
		if pr.Head.Ref == head && pr.Base.Ref == base && strings.EqualFold(pr.Head.Repo.FullName, full) {
			return PullRequest{Number: pr.Number, URL: pr.HTMLURL, Head: head, Base: base}, true, nil
		}
	}
	return PullRequest{}, false, nil
}

// ChangedFiles implements BranchInspector.
func (g *GitHub) ChangedFiles(ctx context.Context, token string, repo Repo, base, head string) ([]string, error) {
	var out struct {
		Files []struct {
			Filename         string `json:"filename"`
			PreviousFilename string `json:"previous_filename"`
		} `json:"files"`
	}
	span := url.PathEscape(base) + "..." + url.PathEscape(head)
	if err := g.do(ctx, token, http.MethodGet, repoPath(repo)+"/compare/"+span, nil, &out); err != nil {
		return nil, fmt.Errorf("compare branch: %w", err)
	}
	names := make([]string, 0, len(out.Files))
	for _, f := range out.Files {
		names = append(names, f.Filename)
		if f.PreviousFilename != "" {
			names = append(names, f.PreviousFilename)
		}
	}
	return names, nil
}
