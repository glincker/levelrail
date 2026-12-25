package repopreview

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/repolayout"
)

func (c *HTTPClient) bitbucketCloud(ctx context.Context, api string, t Target, token string) (Meta, error) {
	// ref: 774507fc50fd
	base := api + "/repositories/" + escape(t.Owner+"/"+t.Repo)
	auth := repolayout.BitbucketCloudAuth(token)
	var r struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Private     bool   `json:"is_private"`
		Size        int    `json:"size"`
		Language    string `json:"language"`
		MainBranch  struct {
			Name string `json:"name"`
		} `json:"mainbranch"`
	}
	if err := c.get(ctx, base, auth, &r); err != nil {
		return Meta{}, err
	}
	sizeKB := r.Size / 1024
	m := Meta{Owner: t.Owner, Name: r.Name, Description: r.Description, DefaultBranch: r.MainBranch.Name, Private: r.Private, SizeKB: &sizeKB}
	if r.Language != "" {
		m.Languages = map[string]int64{r.Language: 1}
	}
	ref := t.Ref
	if ref == "" {
		ref = r.MainBranch.Name
	}
	var branches struct {
		Values []struct{ Name string } `json:"values"`
	}
	if c.get(ctx, base+"/refs/branches?pagelen="+fmt.Sprint(envInt(EnvMaxBranches, 50)), auth, &branches) == nil {
		for _, b := range branches.Values {
			m.Branches = append(m.Branches, b.Name)
		}
	}
	var commits struct {
		Values []struct {
			Hash    string    `json:"hash"`
			Message string    `json:"message"`
			Date    time.Time `json:"date"`
			Author  struct {
				Raw string `json:"raw"`
			} `json:"author"`
		} `json:"values"`
	}
	if c.get(ctx, base+"/commits?pagelen=1&include="+url.QueryEscape(ref), auth, &commits) == nil && len(commits.Values) > 0 {
		k := commits.Values[0]
		name, _, _ := strings.Cut(k.Author.Raw, " <")
		m.LastCommit = &Commit{SHA: k.Hash, Message: k.Message, Author: name, At: k.Date}
		var raw string
		_ = c.get(ctx, base+"/src/"+url.PathEscape(k.Hash)+"/README.md", auth, &raw)
		m.Readme = raw
	}
	return m, nil
}

func (c *HTTPClient) azure(ctx context.Context, t Target, token string) (Meta, error) {
	u, err := url.Parse(t.URL)
	if err != nil {
		return Meta{}, ErrNoMetadata
	}
	base, ok := repolayout.AzureRepoAPI(u)
	if !ok {
		return Meta{}, ErrNoMetadata
	}
	auth := repolayout.AzureAuth(token)
	const version = "api-version=7.1"
	var r struct {
		Name          string `json:"name"`
		DefaultBranch string `json:"defaultBranch"`
		Size          int    `json:"size"`
		Project       struct {
			Name        string `json:"name"`
			Description string `json:"description"`
			Visibility  string `json:"visibility"`
		} `json:"project"`
	}
	if err := c.get(ctx, base+"?"+version, auth, &r); err != nil {
		return Meta{}, err
	}
	sizeKB := r.Size / 1024
	m := Meta{Owner: r.Project.Name, Name: r.Name, Description: r.Project.Description,
		DefaultBranch: strings.TrimPrefix(r.DefaultBranch, "refs/heads/"),
		Private:       !strings.EqualFold(r.Project.Visibility, "public"), SizeKB: &sizeKB}
	ref := t.Ref
	if ref == "" {
		ref = m.DefaultBranch
	}
	var branches struct {
		Value []struct{ Name string } `json:"value"`
	}
	if c.get(ctx, base+"/refs?filter=heads/&$top="+fmt.Sprint(envInt(EnvMaxBranches, 50))+"&"+version, auth, &branches) == nil {
		for _, b := range branches.Value {
			m.Branches = append(m.Branches, strings.TrimPrefix(b.Name, "refs/heads/"))
		}
	}
	var commits struct {
		Value []struct {
			ID      string `json:"commitId"`
			Comment string `json:"comment"`
			Author  struct {
				Name string    `json:"name"`
				Date time.Time `json:"date"`
			} `json:"author"`
		} `json:"value"`
	}
	if c.get(ctx, base+"/commits?searchCriteria.$top=1&searchCriteria.itemVersion.version="+url.QueryEscape(ref)+"&"+version, auth, &commits) == nil && len(commits.Value) > 0 {
		k := commits.Value[0]
		m.LastCommit = &Commit{SHA: k.ID, Message: k.Comment, Author: k.Author.Name, At: k.Author.Date}
	}
	var raw string
	_ = c.get(ctx, base+"/items?path=%2FREADME.md&$format=octetStream&versionDescriptor.version="+url.QueryEscape(ref)+"&"+version, auth, &raw)
	m.Readme = raw
	return m, nil
}
